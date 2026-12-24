#!/usr/bin/env python3
"""Measure cross-process cold archive coalescing and warm-hit overhead (issue #448).

Compares an uncoalesced cmd/go binary (built via -overlay with coalesceArchive
disabled) against the default coalesced cmd/go and logos binaries across 1, 2,
4, and 8 concurrent cold builds of a 24-package module graph, warm cache hits,
and declined-cache-write fallback (LOGOSCACHEBUDGET=1B).

Usage:
    python3 logos-doc/measurements/cold-coalesce/measure.py --goroot "$PWD"
"""

from __future__ import annotations

import argparse
import json
import math
import os
import platform
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent


def percentile(values: list[float], p: int) -> float:
    ordered = sorted(values)
    idx = max(0, math.ceil(p * len(ordered) / 100) - 1)
    return round(ordered[idx], 6)


def toolexec_mode(marker_dir: str, command: list[str]) -> None:
    tool = Path(command[0]).stem
    args = command[1:]
    if tool == "compile" and "-V=full" not in args:
        pkg = os.environ.get("TOOLEXEC_IMPORTPATH", "")
        if pkg.startswith("example.com/coalescebench/"):
            fd, path = tempfile.mkstemp(dir=marker_dir, prefix="compile-")
            os.close(fd)
            Path(path).write_text(pkg)
    os.execv(command[0], command)


def generate_workload(root: Path, pkg_count: int = 24) -> list[str]:
    root.mkdir(parents=True, exist_ok=True)
    (root / "go.mod").write_text("module example.com/coalescebench\n\ngo 1.27\n")
    pkgs: list[str] = []
    for idx in range(pkg_count):
        name = f"pkg{idx:02d}"
        pdir = root / name
        pdir.mkdir()
        imports: list[str] = []
        expr_terms = [f"seed + {idx}"]
        if idx >= 1:
            imports.append(f'"example.com/coalescebench/pkg{idx - 1:02d}"')
            expr_terms.append(f"pkg{idx - 1:02d}.Compute(seed)")
        if idx >= 3:
            imports.append(f'"example.com/coalescebench/pkg{idx - 3:02d}"')
            expr_terms.append(f"pkg{idx - 3:02d}.Compute(seed + 1)")
        import_block = ""
        if imports:
            import_block = "import (\n\t" + "\n\t".join(imports) + "\n)\n\n"
        funcs = []
        for fn in range(18):
            funcs.append(
                f"func step{fn:02d}(x uint64) uint64 {{\n"
                f"\tfor i := uint64(0); i < 16; i++ {{\n"
                f"\t\tx = (x ^ (x >> 13)) * 0x9e3779b97f4a7c15 + i + {fn + idx}\n"
                f"\t}}\n"
                f"\treturn x\n"
                f"}}\n"
            )
        chain = " + ".join(f"step{fn:02d}(v)" for fn in range(18))
        src = (
            f"package {name}\n\n"
            f"{import_block}"
            + "\n".join(funcs)
            + f"\nfunc Compute(seed uint64) uint64 {{\n"
            f"\tv := {' ^ '.join(expr_terms)}\n"
            f"\treturn {chain}\n"
            f"}}\n"
        )
        (pdir / f"{name}.go").write_text(src)
        pkgs.append(f"./{name}")
    return pkgs


def build_drivers(goroot: Path, work: Path, base_env: dict[str, str]) -> dict[str, Path]:
    disabled_src = work / "coalesce_disabled.go"
    disabled_src.write_text(
        "//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows\n\n"
        "package work\n"
    )
    empty_unix = work / "coalesce_unix_disabled.go"
    empty_unix.write_text(
        "//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd\n\n"
        "package work\n"
    )
    empty_win = work / "coalesce_win_disabled.go"
    empty_win.write_text("//go:build windows\n\npackage work\n")
    overlay = work / "uncoalesced_overlay.json"
    overlay.write_text(
        json.dumps(
            {
                "Replace": {
                    str(goroot / "src/cmd/go/internal/work/coalesce_logos.go"): str(disabled_src),
                    str(goroot / "src/cmd/go/internal/work/coalesce_unix_logos.go"): str(empty_unix),
                    str(goroot / "src/cmd/go/internal/work/coalesce_windows_logos.go"): str(empty_win),
                }
            }
        )
    )
    go_bin = goroot / "bin" / "go"
    uncoalesced = work / "go.uncoalesced"
    subprocess.run(
        [str(go_bin), "build", f"-overlay={overlay}", "-o", str(uncoalesced), "cmd/go"],
        cwd=goroot / "src",
        env=base_env,
        check=True,
    )
    return {
        "uncoalesced": uncoalesced,
        "coalesced_go": go_bin,
        "coalesced_logos": goroot / "bin" / "logos",
    }


def run_parallel_builds(
    driver: Path,
    module_dir: Path,
    cache_dir: Path,
    base_env: dict[str, str],
    concurrency: int,
    extra_env: dict[str, str] | None = None,
    count_compiles: bool = True,
) -> dict[str, float | int]:
    marker_dir = Path(tempfile.mkdtemp(prefix="coalesce-markers-"))
    try:
        env = dict(base_env, GOCACHE=str(cache_dir))
        if extra_env:
            env.update(extra_env)
        args = ["build", "-buildvcs=false"]
        if count_compiles:
            toolexec = f'"{sys.executable}" "{Path(__file__).resolve()}" --toolexec "{marker_dir}"'
            args.append(f"-toolexec={toolexec}")
        args.append("./...")

        procs: list[subprocess.Popen[bytes]] = []
        start = time.perf_counter()
        for _ in range(concurrency):
            procs.append(
                subprocess.Popen(
                    [str(driver), *args],
                    cwd=module_dir,
                    env=env,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                )
            )
        cpu_total = 0.0
        for p in procs:
            _, status, usage = os.wait4(p.pid, 0)
            code = os.waitstatus_to_exitcode(status)
            out_b = p.stdout.read() if p.stdout else b""
            err_b = p.stderr.read() if p.stderr else b""
            if p.stdout:
                p.stdout.close()
            if p.stderr:
                p.stderr.close()
            p.returncode = code
            if code != 0:
                raise SystemExit(
                    f"{driver} failed (code={code}):\n{out_b.decode()}\n{err_b.decode()}"
                )
            cpu_total += usage.ru_utime + usage.ru_stime
        wall = time.perf_counter() - start
        compiles = len(list(marker_dir.glob("compile-*")))
        leftover_claims = len(list(cache_dir.glob("??/build-*-a")))
        return {
            "wall_s": round(wall, 6),
            "cpu_s": round(cpu_total, 6),
            "compiles": compiles,
            "leftover_claims": leftover_claims,
        }
    finally:
        shutil.rmtree(marker_dir, ignore_errors=True)


def main() -> None:
    if len(sys.argv) > 2 and sys.argv[1] == "--toolexec":
        toolexec_mode(sys.argv[2], sys.argv[3:])
        return

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--cold-runs", type=int, default=3)
    parser.add_argument("--warm-runs", type=int, default=15)
    parser.add_argument("--packages", type=int, default=24)
    parser.add_argument("--output", type=Path, default=HERE / "results.json")
    opts = parser.parse_args()

    goroot = opts.goroot.resolve()
    work = Path(tempfile.mkdtemp(prefix="cold-coalesce-bench-"))
    try:
        (work / "tmp").mkdir()
        base_env = dict(
            os.environ,
            GOROOT=str(goroot),
            GOENV="off",
            GOFLAGS="",
            GOWORK="off",
            GOPROXY="off",
            GOTOOLCHAIN="local",
            CGO_ENABLED="0",
            GOTMPDIR=str(work / "tmp"),
            GOCACHE=str(work / "bootstrap-cache"),
        )
        for key in ("GOOS", "GOARCH", "GOEXPERIMENT", "GOCACHEPROG", "LOGOSCACHEBUDGET"):
            base_env.pop(key, None)

        drivers = build_drivers(goroot, work, base_env)
        module_dir = work / "workload"
        generate_workload(module_dir, opts.packages)

        # Build a clean std-only seed cache so each cold iteration starts with
        # runtime/std pre-populated and all 24 module packages cold.
        seed_cache = work / "seed-cache"
        subprocess.run(
            [str(drivers["coalesced_go"]), "build", "runtime"],
            cwd=module_dir,
            env=dict(base_env, GOCACHE=str(seed_cache)),
            check=True,
        )

        cold_results: dict[str, dict[str, object]] = {}
        for n in (1, 2, 4, 8):
            key = f"procs_{n}"
            samples: dict[str, list[dict[str, float | int]]] = {
                "uncoalesced": [],
                "coalesced_go": [],
                "coalesced_logos": [],
            }
            for run_idx in range(opts.cold_runs):
                order = list(samples.keys())
                if run_idx % 2 == 1:
                    order.reverse()
                for label in order:
                    iter_cache = work / f"cold-{label}-{n}-{run_idx}"
                    shutil.copytree(seed_cache, iter_cache)
                    res = run_parallel_builds(
                        drivers[label],
                        module_dir,
                        iter_cache,
                        base_env,
                        concurrency=n,
                        count_compiles=True,
                    )
                    if res["leftover_claims"] != 0:
                        raise SystemExit(f"leftover claims in {label} n={n}: {res}")
                    samples[label].append(res)
                    shutil.rmtree(iter_cache, ignore_errors=True)
            summary: dict[str, object] = {}
            for label, rows in samples.items():
                summary[label] = {
                    "wall_p50_s": percentile([float(r["wall_s"]) for r in rows], 50),
                    "wall_p95_s": percentile([float(r["wall_s"]) for r in rows], 95),
                    "cpu_p50_s": percentile([float(r["cpu_s"]) for r in rows], 50),
                    "compiles_p50": int(percentile([float(r["compiles"]) for r in rows], 50)),
                    "max_leftover_claims": max(int(r["leftover_claims"]) for r in rows),
                    "samples": rows,
                }
            un_cpu = summary["uncoalesced"]["cpu_p50_s"]
            co_cpu = summary["coalesced_go"]["cpu_p50_s"]
            un_wall = summary["uncoalesced"]["wall_p50_s"]
            co_wall = summary["coalesced_go"]["wall_p50_s"]
            summary["delta_coalesced_vs_uncoalesced"] = {
                "wall_pct": round((co_wall - un_wall) / un_wall * 100.0, 2),
                "cpu_pct": round((co_cpu - un_cpu) / un_cpu * 100.0, 2),
                "compile_reduction_pct": round(
                    (
                        summary["coalesced_go"]["compiles_p50"]
                        - summary["uncoalesced"]["compiles_p50"]
                    )
                    / summary["uncoalesced"]["compiles_p50"]
                    * 100.0,
                    2,
                ),
            }
            cold_results[key] = summary
            print(f"cold n={n} done", flush=True)

        # Warm cache overhead check (without -toolexec overhead).
        warm_cache = work / "warm-cache"
        shutil.copytree(seed_cache, warm_cache)
        run_parallel_builds(
            drivers["coalesced_go"],
            module_dir,
            warm_cache,
            base_env,
            concurrency=1,
            count_compiles=False,
        )
        warm_samples: dict[str, list[dict[str, float | int]]] = {
            "uncoalesced": [],
            "coalesced_go": [],
            "coalesced_logos": [],
        }
        for run_idx in range(opts.warm_runs):
            order = list(warm_samples.keys())
            if run_idx % 2 == 1:
                order.reverse()
            for label in order:
                res = run_parallel_builds(
                    drivers[label],
                    module_dir,
                    warm_cache,
                    base_env,
                    concurrency=1,
                    count_compiles=False,
                )
                warm_samples[label].append(res)
        warm_summary: dict[str, object] = {}
        for label, rows in warm_samples.items():
            warm_summary[label] = {
                "wall_p50_s": percentile([float(r["wall_s"]) for r in rows], 50),
                "wall_p95_s": percentile([float(r["wall_s"]) for r in rows], 95),
                "cpu_p50_s": percentile([float(r["cpu_s"]) for r in rows], 50),
                "max_leftover_claims": max(int(r["leftover_claims"]) for r in rows),
            }

        # Budget-declined cache write fallback under 4-way contention.
        decline_cache = work / "decline-cache"
        shutil.copytree(seed_cache, decline_cache)
        declined = run_parallel_builds(
            drivers["coalesced_go"],
            module_dir,
            decline_cache,
            base_env,
            concurrency=4,
            extra_env={"LOGOSCACHEBUDGET": "1B"},
            count_compiles=True,
        )

        payload = {
            "issue": "#448",
            "revision": subprocess.check_output(
                ["git", "-C", str(goroot), "rev-parse", "HEAD"], text=True
            ).strip(),
            "go_version": subprocess.check_output(
                [str(drivers["coalesced_go"]), "version"], env=base_env, text=True
            ).strip(),
            "host": {
                "platform": platform.platform(),
                "cpus": os.cpu_count(),
            },
            "workload_packages": opts.packages,
            "cold_runs": opts.cold_runs,
            "warm_runs": opts.warm_runs,
            "cold_contention": cold_results,
            "warm_single_proc": warm_summary,
            "budget_declined_4proc": declined,
        }
        opts.output.parent.mkdir(parents=True, exist_ok=True)
        opts.output.write_text(json.dumps(payload, indent=2) + "\n")
        print(opts.output)
    finally:
        shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    main()
