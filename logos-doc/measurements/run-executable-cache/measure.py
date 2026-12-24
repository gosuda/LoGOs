#!/usr/bin/env python3
"""Measure optional caching of large `go run` / `logos run` executables (#441).

Evaluates three live workloads against a >4 MiB linked executable (`net/http` +
embedded asset table):
  1. 100 distinct edits: compares cached executable bytes under mandatory
     (`LOGOSCACHEBUDGET=off`) versus default `auto` optional executable caching.
  2. 100 identical launches: records 1st launch, 2nd launch, and launches 3..100
     latency percentiles alongside total linker invocations (target: <= 2 links).
  3. 20 alternating A/B revision launches: verifies both revisions earn cache
     residency on second sight and hit without relinking thereafter.

Usage:
    python3 logos-doc/measurements/run-executable-cache/measure.py --goroot "$PWD"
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
HEX64_D = re.compile(r"^[0-9a-f]{64}-d$")


def run_cmd(argv: list[str], cwd: Path, env: dict[str, str]) -> tuple[float, str, str]:
    start = time.perf_counter()
    res = subprocess.run(argv, cwd=cwd, env=env, capture_output=True, text=True, check=True)
    return time.perf_counter() - start, res.stdout, res.stderr


def cached_executable_stats(cache_dir: Path) -> tuple[int, int]:
    count = 0
    total_bytes = 0
    if not cache_dir.exists():
        return 0, 0
    for shard in cache_dir.iterdir():
        if not shard.is_dir() or len(shard.name) != 2:
            continue
        for entry in shard.iterdir():
            if entry.is_dir() and HEX64_D.match(entry.name):
                for exe in entry.iterdir():
                    if exe.is_file():
                        count += 1
                        total_bytes += exe.stat().st_size
    return count, total_bytes


def percentile(values: list[float], p: int) -> float:
    ordered = sorted(values)
    idx = max(0, math.ceil(p * len(ordered) / 100) - 1)
    return ordered[idx]


def make_large_main(revision_tag: str) -> str:
    # Include net/http + crypto/tls + a 1.5 MiB string literal so the linked
    # executable reliably exceeds the 4 MiB smallOptionalPayload threshold (~9 MiB)
    # while main.go itself compiles in ~35 ms.
    block = ("0123456789abcdef" * 64 + revision_tag) * 1400
    return f"""package main

import (
	"crypto/tls"
	"fmt"
	"net/http"
)

var payload = "{block}"

func main() {{
	_ = http.DefaultClient
	_ = &tls.Config{{}}
	fmt.Println("{revision_tag}", len(payload))
}}
"""


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--distinct-edits", type=int, default=100)
    parser.add_argument("--identical-launches", type=int, default=100)
    parser.add_argument("--output", type=Path, default=HERE / "results.json")
    args = parser.parse_args()

    goroot = args.goroot.resolve()
    go_bin = goroot / "bin/go"
    logos_bin = goroot / "bin/logos"
    scratch = Path(tempfile.mkdtemp(prefix=".run-exe-bench-", dir=goroot.parent))
    try:
        (scratch / "tmp").mkdir()
        base_env = dict(
            os.environ,
            GOROOT=str(goroot),
            GOENV="off",
            GOWORK="off",
            GOPROXY="off",
            GOTOOLCHAIN="local",
            GOTMPDIR=str(scratch / "tmp"),
        )
        for k in ("GOCACHEPROG", "GOFLAGS", "LOGOS_RUN_CACHE_TRIAL_BYTES", "LOGOSCACHEBUDGET"):
            base_env.pop(k, None)

        # Pre-seed stdlib archives once into a template cache so we isolate `go run`
        # compile+link behavior rather than repeating cold stdlib builds.
        seed_cache = scratch / "seed-cache"
        mod_dir = scratch / "app"
        mod_dir.mkdir()
        (mod_dir / "go.mod").write_text("module example.com/runlarge\n\ngo 1.27\n", encoding="utf-8")
        (mod_dir / "main.go").write_text(make_large_main("seed"), encoding="utf-8")
        run_cmd([str(go_bin), "build", "-o", str(scratch / "seed.bin"), "."], mod_dir, dict(base_env, GOCACHE=str(seed_cache)))
        linked_binary_bytes = (scratch / "seed.bin").stat().st_size

        # 1. 100 distinct edits: mandatory (LOGOSCACHEBUDGET=off) vs default auto optional
        distinct_results: dict[str, object] = {}
        for mode_label, extra_env in (("mandatory_off", {"LOGOSCACHEBUDGET": "off"}), ("default_auto", {})):
            cdir = scratch / f"cache-distinct-{mode_label}"
            shutil.copytree(seed_cache, cdir)
            env = dict(base_env, GOCACHE=str(cdir), **extra_env)
            walls: list[float] = []
            for edit in range(args.distinct_edits):
                tag = f"edit-{edit:04d}"
                (mod_dir / "main.go").write_text(make_large_main(tag), encoding="utf-8")
                w, out, _ = run_cmd([str(go_bin), "run", "."], mod_dir, env)
                if not out.startswith(tag + " "):
                    raise RuntimeError(f"unexpected output: {out}")
                walls.append(w)
            exe_count, exe_bytes = cached_executable_stats(cdir)
            distinct_results[mode_label] = {
                "edits": args.distinct_edits,
                "cached_executables": exe_count,
                "cached_executable_bytes": exe_bytes,
                "total_wall_s": sum(walls),
                "p50_wall_s": percentile(walls, 50),
                "p95_wall_s": percentile(walls, 95),
            }

        off_bytes = int(distinct_results["mandatory_off"]["cached_executable_bytes"])  # type: ignore[index]
        auto_bytes = int(distinct_results["default_auto"]["cached_executable_bytes"])  # type: ignore[index]
        distinct_results["executable_cache_bytes_reduction_pct"] = (
            (1.0 - auto_bytes / off_bytes) * 100.0 if off_bytes > 0 else 0.0
        )

        # 2. 100 identical launches under default auto with `logos run` (pure .lgo module)
        lgo_dir = scratch / "lgo_app"
        lgo_dir.mkdir()
        (lgo_dir / "go.mod").write_text("module example.com/runlargelgo\n\ngo 1.27\n", encoding="utf-8")
        (lgo_dir / "main.lgo").write_text(make_large_main("identical-lgo"), encoding="utf-8")
        ident_cache = scratch / "cache-identical"
        shutil.copytree(seed_cache, ident_cache)
        ident_env = dict(base_env, GOCACHE=str(ident_cache))

        launch_walls: list[float] = []
        link_invocations = 0
        link_re = re.compile(r"(^|\s)(/|\\)?[^\s]*link(\.exe)?(\s|$)", re.MULTILINE)
        for i in range(args.identical_launches):
            w, out, err = run_cmd([str(logos_bin), "run", "-x", "."], lgo_dir, ident_env)
            if not out.startswith("identical-lgo "):
                raise RuntimeError(f"unexpected logos run output on launch {i}: {out}")
            if link_re.search(err):
                link_invocations += 1
            launch_walls.append(w)
        ident_exe_count, ident_exe_bytes = cached_executable_stats(ident_cache)
        identical_summary = {
            "launches": args.identical_launches,
            "link_invocations": link_invocations,
            "first_launch_wall_s": launch_walls[0],
            "second_launch_wall_s": launch_walls[1],
            "launches_3_to_100_p50_wall_s": percentile(launch_walls[2:], 50),
            "launches_3_to_100_p95_wall_s": percentile(launch_walls[2:], 95),
            "cached_executables": ident_exe_count,
            "cached_executable_bytes": ident_exe_bytes,
        }

        # 3. 20 alternating A/B revision launches under default auto
        alt_cache = scratch / "cache-alternating"
        shutil.copytree(seed_cache, alt_cache)
        alt_env = dict(base_env, GOCACHE=str(alt_cache))
        src_a = make_large_main("rev-A")
        src_b = make_large_main("rev-B")
        alt_links = 0
        alt_walls: list[float] = []
        for step in range(20):
            (mod_dir / "main.go").write_text(src_a if step % 2 == 0 else src_b, encoding="utf-8")
            w, _, err = run_cmd([str(go_bin), "run", "-x", "."], mod_dir, alt_env)
            if link_re.search(err):
                alt_links += 1
            alt_walls.append(w)
        alt_exe_count, alt_exe_bytes = cached_executable_stats(alt_cache)
        alternating_summary = {
            "launches": 20,
            "distinct_revisions": 2,
            "link_invocations": alt_links,
            "cached_executables": alt_exe_count,
            "cached_executable_bytes": alt_exe_bytes,
            "first_four_walls_s": alt_walls[:4],
            "launches_5_to_20_p50_wall_s": percentile(alt_walls[4:], 50),
            "launches_5_to_20_p95_wall_s": percentile(alt_walls[4:], 95),
        }

        results = {
            "revision": subprocess.check_output(["git", "-C", goroot, "rev-parse", "HEAD"], text=True).strip(),
            "go_version": subprocess.check_output([str(go_bin), "version"], env=base_env, text=True).strip(),
            "host": {"platform": platform.platform(), "cpus": os.cpu_count()},
            "linked_executable_size_bytes": linked_binary_bytes,
            "policy": "PutExecutableOptional by default when cache budget is active; executable sub-cap min(B/8, 1 GiB); >4 MiB admitted on 2nd sight",
            "distinct_100_edits": distinct_results,
            "identical_100_launches": identical_summary,
            "alternating_20_launches": alternating_summary,
        }
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
        print(f"Wrote {args.output}")
    finally:
        shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    main()
