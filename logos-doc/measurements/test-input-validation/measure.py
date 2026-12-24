#!/usr/bin/env python3
"""Measure serial vs parallel compacted test-input validation (issue #454).

Runs:
1. Microbenchmarks of computeTestInputsIDSerial, computeTestInputsIDParallel,
   and computeTestInputsID (auto) on compacted open+/stat+ testlogs across
   8, 16, 32, 64, 128, 256, 512, and 1024 input files.
2. End-to-end cached `go test` and `logos test` multi-package validation
   latency across 1, 4, and 8 packages reading 128 fixture files each.

Usage:
    python3 logos-doc/measurements/test-input-validation/measure.py --goroot "$PWD"
"""

from __future__ import annotations

import argparse
import json
import math
import os
import platform
import re
import shutil
import subprocess
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
BENCH_LINE = re.compile(
    r"^BenchmarkTestInputValidation/(serial|parallel|auto)/(\d+)-(\d+)\s+"
    r"(\d+)\s+([0-9.]+)\s+ns/op\s+(\d+)\s+B/op\s+(\d+)\s+allocs/op$"
)


def percentile(values: list[float], p: int) -> float:
    ordered = sorted(values)
    idx = max(0, math.ceil(p * len(ordered) / 100) - 1)
    return round(ordered[idx], 6)


def parse_bench_output(output: str) -> dict[str, dict[str, dict[str, float | int]]]:
    table: dict[str, dict[str, dict[str, float | int]]] = {}
    for raw in output.splitlines():
        m = BENCH_LINE.match(raw.strip())
        if not m:
            continue
        mode, count, procs, iters, ns_op, bytes_op, allocs_op = m.groups()
        table.setdefault(count, {})[mode] = {
            "gomaxprocs": int(procs),
            "iters": int(iters),
            "ns_per_op": float(ns_op),
            "bytes_per_op": int(bytes_op),
            "allocs_per_op": int(allocs_op),
        }
    for count, row in table.items():
        if "serial" in row and "auto" in row and "parallel" in row:
            s_ns = float(row["serial"]["ns_per_op"])
            row["delta_vs_serial_pct"] = {
                "parallel_pct": round((float(row["parallel"]["ns_per_op"]) - s_ns) / s_ns * 100.0, 2),
                "auto_pct": round((float(row["auto"]["ns_per_op"]) - s_ns) / s_ns * 100.0, 2),
            }
    return table


def generate_cached_test_module(root: Path, packages: int = 8, files_per_pkg: int = 128) -> None:
    root.mkdir(parents=True, exist_ok=True)
    (root / "go.mod").write_text("module example.com/testinputbench\n\ngo 1.27\n")
    old_ts = time.time() - 3600
    payload = ("fixture-line-for-compacted-testlog-validation\n" * 64).encode()
    for p in range(packages):
        pdir = root / f"pkg{p:02d}"
        tdir = pdir / "testdata"
        tdir.mkdir(parents=True)
        for f in range(files_per_pkg):
            fpath = tdir / f"fixture_{f:04d}.txt"
            fpath.write_bytes(payload)
            os.utime(fpath, (old_ts, old_ts))
        (pdir / f"pkg{p:02d}_test.go").write_text(
            f"package pkg{p:02d}\n\n"
            "import (\n"
            '\t"fmt"\n'
            '\t"os"\n'
            '\t"path/filepath"\n'
            '\t"testing"\n'
            ")\n\n"
            "func TestReadFixtures(t *testing.T) {\n"
            f"\tfor i := range {files_per_pkg} {{\n"
            '\t\tp := filepath.Join("testdata", fmt.Sprintf("fixture_%04d.txt", i))\n'
            "\t\tif _, err := os.Stat(p); err != nil {\n"
            "\t\t\tt.Fatal(err)\n"
            "\t\t}\n"
            "\t\tb, err := os.ReadFile(p)\n"
            "\t\tif err != nil || len(b) == 0 {\n"
            "\t\t\tt.Fatalf(\"read %s: %v\", p, err)\n"
            "\t\t}\n"
            "\t}\n"
            "}\n"
        )


def measure_cached_cli(
    driver: Path,
    module_dir: Path,
    env: dict[str, str],
    targets: list[str],
    runs: int,
) -> dict[str, float]:
    walls: list[float] = []
    cpus: list[float] = []
    for _ in range(runs):
        start = time.perf_counter()
        proc = subprocess.Popen(
            [str(driver), "test", *targets],
            cwd=module_dir,
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
        _, status, usage = os.wait4(proc.pid, 0)
        wall = time.perf_counter() - start
        code = os.waitstatus_to_exitcode(status)
        out = proc.stdout.read().decode() if proc.stdout else ""
        err = proc.stderr.read().decode() if proc.stderr else ""
        if proc.stdout:
            proc.stdout.close()
        if proc.stderr:
            proc.stderr.close()
        if code != 0 or "(cached)" not in out:
            raise SystemExit(f"expected cached test pass for {driver} {targets}:\n{out}\n{err}")
        walls.append(wall)
        cpus.append(usage.ru_utime + usage.ru_stime)
    return {
        "wall_p50_s": percentile(walls, 50),
        "wall_p95_s": percentile(walls, 95),
        "cpu_p50_s": percentile(cpus, 50),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--benchtime", default="250ms")
    parser.add_argument("--cli-runs", type=int, default=12)
    parser.add_argument("--output", type=Path, default=HERE / "results.json")
    opts = parser.parse_args()

    goroot = opts.goroot.resolve()
    work = Path(tempfile.mkdtemp(prefix="test-input-bench-"))
    try:
        (work / "tmp").mkdir()
        env = dict(
            os.environ,
            GOROOT=str(goroot),
            GOENV="off",
            GOFLAGS="",
            GOWORK="off",
            GOPROXY="off",
            GOTOOLCHAIN="local",
            GOTMPDIR=str(work / "tmp"),
            GOCACHE=str(work / "cache"),
        )
        for key in ("GOOS", "GOARCH", "GOEXPERIMENT", "GOCACHEPROG"):
            env.pop(key, None)

        go_bin = goroot / "bin" / "go"
        logos_bin = goroot / "bin" / "logos"

        bench_proc = subprocess.run(
            [
                str(go_bin),
                "test",
                "-run=^$",
                "-bench=^BenchmarkTestInputValidation$",
                f"-benchtime={opts.benchtime}",
                "cmd/go/internal/test",
            ],
            cwd=goroot / "src",
            env=env,
            text=True,
            capture_output=True,
            check=True,
        )
        micro = parse_bench_output(bench_proc.stdout)

        module_dir = work / "mod"
        generate_cached_test_module(module_dir, packages=8, files_per_pkg=128)
        # Prime test cache once for both go and logos drivers.
        for drv in (go_bin, logos_bin):
            subprocess.run(
                [str(drv), "test", "./..."],
                cwd=module_dir,
                env=env,
                check=True,
                stdout=subprocess.DEVNULL,
            )

        cli_cached: dict[str, object] = {}
        for pkg_n in (1, 4, 8):
            targets = [f"./pkg{i:02d}" for i in range(pkg_n)]
            cli_cached[f"packages_{pkg_n}"] = {
                "go": measure_cached_cli(go_bin, module_dir, env, targets, opts.cli_runs),
                "logos": measure_cached_cli(logos_bin, module_dir, env, targets, opts.cli_runs),
            }

        payload = {
            "issue": "#454",
            "revision": subprocess.check_output(
                ["git", "-C", str(goroot), "rev-parse", "HEAD"], text=True
            ).strip(),
            "go_version": subprocess.check_output(
                [str(go_bin), "version"], env=env, text=True
            ).strip(),
            "host": {
                "platform": platform.platform(),
                "cpus": os.cpu_count(),
            },
            "calibrated_window_files": 64,
            "chunk_files": 8,
            "max_batch_files": 256,
            "microbenchmark": micro,
            "cached_cli_128_files_per_pkg": cli_cached,
        }
        opts.output.parent.mkdir(parents=True, exist_ok=True)
        opts.output.write_text(json.dumps(payload, indent=2) + "\n")
        print(opts.output)
    finally:
        shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    main()
