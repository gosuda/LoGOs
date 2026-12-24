#!/usr/bin/env python3
"""Compare #425 export-ID split (goexportoverlap=0) vs #426 early-export overlap (goexportoverlap=1)."""
from __future__ import annotations
import argparse, json, os, platform, shutil, subprocess, tempfile, time
from pathlib import Path

HERE = Path(__file__).resolve().parent

def make_chain(root: Path, n: int = 10) -> None:
    root.mkdir(parents=True, exist_ok=True)
    (root / "go.mod").write_text("module example.com/expchain\n\ngo 1.27\n")
    for i in range(n):
        p = root / f"c{i:02d}"
        p.mkdir()
        imp = f'import "example.com/expchain/c{i-1:02d}"\n' if i > 0 else ""
        base = f"c{i-1:02d}.Exported({i})" if i > 0 else "uint64(1)"
        helpers = "\n".join(
            f"func internal{k:02d}(v uint64) uint64 {{ for j := uint64(0); j < 24; j++ {{ v = (v ^ (v >> 7)) * 0x9e3779b97f4a7c15 + j + {k} }}; return v }}"
            for k in range(20)
        )
        chain_sum = " + ".join(f"internal{k:02d}(x)" for k in range(20))
        (p / f"c{i:02d}.go").write_text(
            f"package c{i:02d}\n\n{imp}\n{helpers}\n"
            f"func Exported(seed uint64) uint64 {{ x := seed ^ {base}; return {chain_sum} }}\n"
        )

def make_wide_dag(root: Path, n: int = 12) -> None:
    root.mkdir(parents=True, exist_ok=True)
    (root / "go.mod").write_text("module example.com/expwide\n\ngo 1.27\n")
    for i in range(n):
        p = root / f"w{i:02d}"
        p.mkdir()
        imps, refs = [], ["seed"]
        if i >= 2:
            imps.append(f'"example.com/expwide/w{i-2:02d}"')
            refs.append(f"w{i-2:02d}.Val(seed)")
        if i >= 3:
            imps.append(f'"example.com/expwide/w{i-3:02d}"')
            refs.append(f"w{i-3:02d}.Val(seed+1)")
        imp_blk = ("import (\n\t" + "\n\t".join(imps) + "\n)\n") if imps else ""
        helpers = "\n".join(
            f"func work{k:02d}(v uint64) uint64 {{ for j := uint64(0); j < 20; j++ {{ v = v*1099511628211 ^ (j + {k}) }}; return v }}"
            for k in range(16)
        )
        s = " ^ ".join(f"work{k:02d}(x)" for k in range(16))
        (p / f"w{i:02d}.go").write_text(
            f"package w{i:02d}\n\n{imp_blk}\n{helpers}\n"
            f"func Val(seed uint64) uint64 {{ x := {' + '.join(refs)}; return {s} }}\n"
        )

def run_build(go_bin: Path, mod: Path, seed: Path | None, base_env: dict[str, str], overlap: int) -> dict[str, float | int]:
    cache_dir = Path(tempfile.mkdtemp(prefix=f"expov-{overlap}-"))
    try:
        if seed and seed.exists():
            shutil.rmtree(cache_dir)
            shutil.copytree(seed, cache_dir)
        env = dict(base_env, GOCACHE=str(cache_dir), GODEBUG=f"goexportoverlap={overlap}")
        t0 = time.perf_counter()
        p = subprocess.Popen([str(go_bin), "build", "-p=2", "./..."], cwd=mod, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        _, st, ru = os.wait4(p.pid, 0)
        wall = time.perf_counter() - t0
        if os.waitstatus_to_exitcode(st) != 0:
            raise SystemExit(p.stderr.read().decode())
        return {
            "wall_s": round(wall, 6),
            "cpu_s": round(ru.ru_utime + ru.ru_stime, 6),
            "max_rss_kb": int(ru.ru_maxrss),
        }
    finally:
        shutil.rmtree(cache_dir, ignore_errors=True)

def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--goroot", type=Path, required=True)
    ap.add_argument("--seed-cache", type=Path, default=None)
    ap.add_argument("--runs", type=int, default=2)
    ap.add_argument("--output", type=Path, default=HERE / "results.json")
    opts = ap.parse_args()
    goroot = opts.goroot.resolve()
    go_bin = goroot / "bin" / "go"
    work = Path(tempfile.mkdtemp(prefix="early-exp-"))
    try:
        base_env = dict(os.environ, GOROOT=str(goroot), GOENV="off", GOFLAGS="", GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local", CGO_ENABLED="0")
        chain_dir, wide_dir = work / "chain", work / "wide"
        make_chain(chain_dir, 10)
        make_wide_dag(wide_dir, 12)
        workloads = {}
        for name, wdir in (("deep_chain_10", chain_dir), ("wide_dag_12", wide_dir)):
            s0, s1 = [], []
            for r in range(opts.runs):
                if r % 2 == 0:
                    s0.append(run_build(go_bin, wdir, opts.seed_cache, base_env, 0))
                    s1.append(run_build(go_bin, wdir, opts.seed_cache, base_env, 1))
                else:
                    s1.append(run_build(go_bin, wdir, opts.seed_cache, base_env, 1))
                    s0.append(run_build(go_bin, wdir, opts.seed_cache, base_env, 0))
            med = lambda rows, k: sorted(float(x[k]) for x in rows)[len(rows)//2]
            w0, w1 = med(s0, "wall_s"), med(s1, "wall_s")
            c0, c1 = med(s0, "cpu_s"), med(s1, "cpu_s")
            r0, r1 = int(med(s0, "max_rss_kb")), int(med(s1, "max_rss_kb"))
            workloads[name] = {
                "export_id_split_overlap_0": {"wall_p50_s": w0, "cpu_p50_s": c0, "max_rss_kb": r0, "samples": s0},
                "early_export_overlap_1": {"wall_p50_s": w1, "cpu_p50_s": c1, "max_rss_kb": r1, "samples": s1},
                "delta_pct": {
                    "wall_pct": round((w1 - w0) / w0 * 100.0, 2),
                    "cpu_pct": round((c1 - c0) / c0 * 100.0, 2),
                    "rss_pct": round((r1 - r0) / r0 * 100.0, 2) if r0 else 0.0,
                },
            }
        payload = {
            "issue": "#426",
            "revision": subprocess.check_output(["git", "-C", str(goroot), "rev-parse", "HEAD"], text=True).strip(),
            "go_version": subprocess.check_output([str(go_bin), "version"], env=base_env, text=True).strip(),
            "host": {"platform": platform.platform(), "cpus": os.cpu_count()},
            "default_godebug_goexportoverlap": 0,
            "rollout_decision": "keep GODEBUG=goexportoverlap=1 opt-in on 2-core hosts until >=8-core builders show consistent wall-time reduction without RSS growth",
            "workloads": workloads,
        }
        opts.output.write_text(json.dumps(payload, indent=2) + "\n")
    finally:
        shutil.rmtree(work, ignore_errors=True)

if __name__ == "__main__":
    main()
