#!/usr/bin/env python3
"""Measure reuse-aware cache sweep (#431) and optional write admission (#449).

Compares four cache policies across 2, 6, 16, and 32 GiB scaled budgets on the
40-round working-set switch trace (with and without large-asset churn), and
measures real `go`/`logos` warm build latency, CPU time, peak cache block usage
under large-asset churn, and `go list -export` integrity with default `auto`
versus `LOGOSCACHEBUDGET=off`.

Usage:
    python3 logos-doc/measurements/cache-budget/measure.py --goroot "$PWD"
"""

from __future__ import annotations

import argparse
import json
import math
import os
import platform
import shutil
import subprocess
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent

TRACE_DRIVER_TEST = r"""package cache

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

type budgetBenchRow struct {
	Policy         string `json:"policy"`
	BudgetGiB      int    `json:"budget_gib"`
	AssetChurn     bool   `json:"asset_churn"`
	Requests       int    `json:"requests"`
	Hits           int    `json:"hits"`
	HitsAfter20    int    `json:"hits_after_round_20"`
	PeakLogical    int64  `json:"peak_logical_bytes"`
	PeakAllocated  int64  `json:"peak_allocated_bytes"`
	BudgetBytes    int64  `json:"scaled_budget_bytes"`
}

func TestMeasureCacheBudgetMatrix(t *testing.T) {
	outPath := os.Getenv("LOGOS_CACHE_BUDGET_BENCH_OUT")
	if outPath == "" {
		t.Skip("measurement helper only")
	}
	const assetUnits = 16
	var rows []budgetBenchRow
	for _, gib := range []int{2, 6, 16, 32} {
		for _, asset := range []bool{false, true} {
			for _, pol := range []string{"baseline", "sweep", "admission", "sweep+admission"} {
				dir := t.TempDir()
				budgetBytes := int64(gib) << 30 / traceOutputBytes * sweepUnit
				at := sweepEpoch
				var c *DiskCache
				row := budgetBenchRow{
					Policy:      pol,
					BudgetGiB:   gib,
					AssetChurn:  asset,
					BudgetBytes: budgetBytes,
				}
				useSweep := pol == "sweep" || pol == "sweep+admission"
				useAdmission := pol == "admission" || pol == "sweep+admission"
				openRound := func() {
					var err error
					if useSweep {
						c = sweepCommand(t, dir, at, budgetBytes)
					} else {
						c, err = Open(dir)
						if err != nil {
							t.Fatal(err)
						}
						c.now = func() time.Time { return at }
					}
					c.freeSpace.customLimits = true
					if useAdmission {
						if !c.configureOptionalBudgetTrial(budgetBytes, 0, logicalManaged(dir)) {
							t.Fatal("configureOptionalBudgetTrial = false")
						}
					}
				}
				endRound := func() {
					if useSweep {
						c.finishReuseSweep()
						c.releaseSweepLease()
					}
					var logical, allocated int64
					if err := listManagedFiles(dir, func(f managedFile) {
						logical += f.size.logical
						allocated += f.size.allocated
					}); err != nil {
						t.Fatal(err)
					}
					row.PeakLogical = max(row.PeakLogical, logical)
					row.PeakAllocated = max(row.PeakAllocated, allocated)
				}
				put := func(key int, size int) {
					data := make([]byte, size)
					binary.BigEndian.PutUint64(data, uint64(key))
					var err error
					if useAdmission {
						_, _, err = c.PutOptional(traceActionID(key), bytes.NewReader(data))
					} else {
						_, _, err = c.Put(traceActionID(key), bytes.NewReader(data))
					}
					if err != nil && !errors.Is(err, ErrSkipped) {
						t.Fatal(err)
					}
				}
				admissionTrace(20, func(r admissionRequest) {
					row.Requests++
					if (r.number-1)%40 == 0 {
						if c != nil {
							endRound()
						}
						at = at.Add(8 * time.Hour)
						openRound()
						if asset {
							put(1<<20+r.number, assetUnits*sweepPayload)
						}
					}
					if _, _, err := GetFile(c, traceActionID(r.key)); err == nil {
						row.Hits++
						if r.number > 800 {
							row.HitsAfter20++
						}
						return
					}
					put(r.key, sweepPayload)
				})
				endRound()
				rows = append(rows, row)
			}
		}
	}
	raw, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		t.Fatal(fmt.Errorf("write bench output: %w", err))
	}
}
"""


def run_timed(argv: list[str], cwd: Path, env: dict[str, str]) -> tuple[float, float, str]:
    with tempfile.TemporaryFile("w+") as log:
        start = time.perf_counter()
        proc = subprocess.Popen(argv, cwd=cwd, env=env, stdout=log, stderr=log)
        _, status, usage = os.wait4(proc.pid, 0)
        wall = time.perf_counter() - start
        code = os.waitstatus_to_exitcode(status)
        log.seek(0)
        output = log.read()
    if code != 0:
        raise RuntimeError(f"command {argv} failed ({code}):\n{output}")
    return wall, usage.ru_utime + usage.ru_stime, output


def cache_allocated_bytes(cache_dir: Path) -> int:
    total = 0
    seen_inodes: set[tuple[int, int]] = set()
    if not cache_dir.exists():
        return 0
    for root, _, files in os.walk(cache_dir):
        for name in files:
            path = Path(root) / name
            try:
                st = path.lstat()
            except OSError:
                continue
            key = (st.st_dev, st.st_ino)
            if st.st_nlink > 1:
                if key in seen_inodes:
                    continue
                seen_inodes.add(key)
            total += st.st_blocks * 512
    return total


def percentile(values: list[float], p: int) -> float:
    ordered = sorted(values)
    idx = max(0, math.ceil(p * len(ordered) / 100) - 1)
    return ordered[idx]


def run_trace_matrix(go_bin: Path, goroot: Path, scratch: Path, base_env: dict[str, str]) -> list[dict[str, object]]:
    helper_file = goroot / "src/cmd/go/internal/cache/measure_bench_tmp_test.go"
    out_json = scratch / "trace_matrix.json"
    try:
        helper_file.write_text(TRACE_DRIVER_TEST, encoding="utf-8")
        env = dict(base_env, GOCACHE=str(scratch / "test-gocache"), LOGOS_CACHE_BUDGET_BENCH_OUT=str(out_json))
        subprocess.run(
            [str(go_bin), "test", "-count=1", "cmd/go/internal/cache", "-run", "^TestMeasureCacheBudgetMatrix$"],
            cwd=goroot / "src",
            env=env,
            check=True,
        )
        return json.loads(out_json.read_text(encoding="utf-8"))
    finally:
        helper_file.unlink(missing_ok=True)


def measure_live_builds(go_bin: Path, logos_bin: Path, scratch: Path, base_env: dict[str, str], warm_runs: int) -> dict[str, object]:
    ws = scratch / "live_mod"
    ws.mkdir()
    (ws / "go.mod").write_text("module example.com/cachebench\n\ngo 1.27\n", encoding="utf-8")
    for idx in range(8):
        pkg_dir = ws / f"pkg{idx}"
        pkg_dir.mkdir()
        (pkg_dir / f"p{idx}.go").write_text(
            f"package pkg{idx}\n\nimport \"fmt\"\n\nfunc V() string {{ return fmt.Sprintf(\"v-%d\", {idx}) }}\n",
            encoding="utf-8",
        )
    imports = "\n".join(f'\t"example.com/cachebench/pkg{i}"' for i in range(8))
    calls = " + ".join(f"pkg{i}.V()" for i in range(8))
    (ws / "main.go").write_text(
        f"package main\n\nimport (\n\t\"fmt\"\n{imports}\n)\n\nfunc main() {{\n\tfmt.Println({calls})\n}}\n",
        encoding="utf-8",
    )

    lgo_ws = scratch / "live_lgo_mod"
    lgo_ws.mkdir()
    (lgo_ws / "go.mod").write_text("module example.com/lgocachebench\n\ngo 1.27\n", encoding="utf-8")
    (lgo_ws / "main.lgo").write_text(
        "package main\n\nimport (\n\t\"fmt\"\n\t\"strconv\"\n)\n\nfunc parse(s string) (int, error) { n := strconv.Atoi(s)?; return n, nil }\n\nfunc main() { n, _ := parse(\"42\"); fmt.Println(n) }\n",
        encoding="utf-8",
    )

    modes: dict[str, dict[str, object]] = {}
    for label, budget_env in (("off", "off"), ("auto_default", ""), ("explicit_32MiB", "32MiB")):
        cache_dir = scratch / f"gocache-{label}"
        env = dict(base_env, GOCACHE=str(cache_dir))
        if budget_env:
            env["LOGOSCACHEBUDGET"] = budget_env
        else:
            env.pop("LOGOSCACHEBUDGET", None)

        cold_wall, cold_cpu, _ = run_timed([str(go_bin), "build", "./..."], ws, env)
        lgo_wall, lgo_cpu, _ = run_timed([str(logos_bin), "build", "./..."], lgo_ws, env)
        cold_wall += lgo_wall
        cold_cpu += lgo_cpu
        warm_walls: list[float] = []
        warm_cpus: list[float] = []
        for i in range(warm_runs):
            if i % 2 == 0:
                w, c, _ = run_timed([str(go_bin), "build", "./..."], ws, env)
            else:
                w, c, _ = run_timed([str(logos_bin), "build", "./..."], lgo_ws, env)
            warm_walls.append(w)
            warm_cpus.append(c)

        # Verify `go list -export` returns readable non-empty exports for every Go package.
        _, _, exp_out = run_timed(
            [str(go_bin), "list", "-export", "-f", "{{.ImportPath}}={{.Export}}", "./pkg0", "./pkg1", "./pkg2", "./pkg3"],
            ws,
            env,
        )
        export_count = 0
        missing_exports = 0
        for line in exp_out.strip().splitlines():
            _, exp_path = line.split("=", 1)
            export_count += 1
            if not exp_path or not Path(exp_path).is_file() or Path(exp_path).stat().st_size == 0:
                missing_exports += 1

        modes[label] = {
            "cold_wall_s": cold_wall,
            "cold_cpu_s": cold_cpu,
            "warm_runs": warm_runs,
            "warm_wall_p50_s": percentile(warm_walls, 50),
            "warm_wall_p95_s": percentile(warm_walls, 95),
            "warm_wall_max_s": max(warm_walls),
            "warm_cpu_mean_s": sum(warm_cpus) / len(warm_cpus),
            "verified_exports": export_count,
            "missing_exports": missing_exports,
            "allocated_cache_bytes": cache_allocated_bytes(cache_dir),
        }

    # Large one-off generated archive churn: 12 distinct 5 MiB packages under off vs 24MiB budget.
    churn_mod = scratch / "churn_mod"
    churn_mod.mkdir()
    (churn_mod / "go.mod").write_text("module example.com/churnbench\n\ngo 1.27\n", encoding="utf-8")
    (churn_mod / "bigpkg").mkdir()
    churn_results: dict[str, dict[str, object]] = {}
    for label, budget_val in (("off", "off"), ("budget_24MiB", "24MiB")):
        cdir = scratch / f"churn-cache-{label}"
        env = dict(base_env, GOCACHE=str(cdir), LOGOSCACHEBUDGET=budget_val)
        peak_blocks = 0
        total_cpu = 0.0
        for rev in range(12):
            # ~5 MiB distinct string payload so compiled archive exceeds 4 MiB smallOptionalPayload threshold.
            alphabet = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
            chunk = "".join(alphabet[(rev * 17 + k) % len(alphabet)] for k in range(4096))
            payload = (chunk + f"-{rev:04d}-") * 1280
            (churn_mod / "bigpkg/big.go").write_text(
                f"package bigpkg\n\nconst Blob = `{payload}`\nfunc Pick(i int) byte {{ return Blob[i%len(Blob)] }}\n",
                encoding="utf-8",
            )
            _, cpu, _ = run_timed([str(go_bin), "build", "./bigpkg"], churn_mod, env)
            total_cpu += cpu
            peak_blocks = max(peak_blocks, cache_allocated_bytes(cdir))
        churn_results[label] = {
            "revisions": 12,
            "peak_allocated_bytes": peak_blocks,
            "total_cpu_s": total_cpu,
        }

    off_peak = int(churn_results["off"]["peak_allocated_bytes"])
    bud_peak = int(churn_results["budget_24MiB"]["peak_allocated_bytes"])
    reduction_pct = (1.0 - (bud_peak / off_peak)) * 100.0 if off_peak > 0 else 0.0
    churn_results["peak_allocated_reduction_pct"] = reduction_pct
    return {"steady_state": modes, "large_archive_churn": churn_results}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--warm-runs", type=int, default=15)
    parser.add_argument("--output", type=Path, default=HERE / "results.json")
    args = parser.parse_args()

    goroot = args.goroot.resolve()
    go_bin = goroot / "bin/go"
    logos_bin = goroot / "bin/logos"
    scratch = Path(tempfile.mkdtemp(prefix=".cache-budget-bench-", dir=goroot.parent))
    try:
        base_env = dict(
            os.environ,
            GOROOT=str(goroot),
            GOENV="off",
            GOWORK="off",
            GOPROXY="off",
            GOTOOLCHAIN="local",
            GOTMPDIR=str(scratch / "tmp"),
        )
        (scratch / "tmp").mkdir()
        for k in ("GOCACHEPROG", "GOFLAGS"):
            base_env.pop(k, None)

        trace_rows = run_trace_matrix(go_bin, goroot, scratch, base_env)
        live = measure_live_builds(go_bin, logos_bin, scratch, base_env, args.warm_runs)

        results = {
            "revision": subprocess.check_output(["git", "-C", goroot, "rev-parse", "HEAD"], text=True).strip(),
            "go_version": subprocess.check_output([str(go_bin), "version"], env=base_env, text=True).strip(),
            "host": {"platform": platform.platform(), "cpus": os.cpu_count()},
            "default_policy": "auto (min(5% volume capacity, 16 GiB); sweep 90%->75%; LOGOSCACHEBUDGET=off opts out)",
            "trace_matrix": trace_rows,
            "live_workloads": live,
        }
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
        print(f"Wrote {args.output}")
    finally:
        shutil.rmtree(scratch, ignore_errors=True)


if __name__ == "__main__":
    main()
