#!/usr/bin/env python3
"""Measure imported generic shape deduplication (-d=genericsdedup=0 vs 1, issue #418)."""
from __future__ import annotations
import argparse, json, os, platform, shutil, subprocess, tempfile, time
from pathlib import Path

HERE = Path(__file__).resolve().parent

def parse_ar_sizes(ar_path: Path) -> tuple[int, int]:
    data = ar_path.read_bytes()
    if not data.startswith(b"!<arch>\n"):
        return (len(data), 0)
    pos, pkgdef_b, obj_b = 8, 0, 0
    while pos + 60 <= len(data):
        hdr = data[pos:pos + 60]
        name = hdr[:16].decode("latin1").strip()
        size = int(hdr[48:58].decode("latin1").strip() or "0")
        pos += 60
        if name.startswith("__.PKGDEF"):
            pkgdef_b += size
        elif name.startswith("_go_"):
            obj_b += size
        pos += size + (size % 2)
    return (pkgdef_b, obj_b)

def make_generic_dag(root: Path, importers: int = 12) -> list[str]:
    root.mkdir(parents=True, exist_ok=True)
    (root / "go.mod").write_text("module example.com/gendag\n\ngo 1.27\n")
    core = root / "core"
    core.mkdir()
    methods = "\n".join(
        f"//go:noinline\nfunc (c Container[T]) Helper{m:02d}() T {{ v := c.Val; return v }}\n"
        for m in range(10)
    )
    (core / "core.go").write_text(
        "package core\n\n"
        "type Container[T any] struct { Val T; Tag int }\n"
        "func NewInt(v int) Container[int] { return Container[int]{Val: v, Tag: 1} }\n"
        "func NewStr(v string) Container[string] { return Container[string]{Val: v, Tag: 2} }\n"
        "func (c Container[T]) Used() T { return c.Val }\n"
        + methods
    )
    pkgs = ["./core"]
    for i in range(importers):
        p = root / f"imp{i:02d}"
        p.mkdir()
        (p / f"imp{i:02d}.go").write_text(
            f"package imp{i:02d}\n\nimport \"example.com/gendag/core\"\n\n"
            f"func Run{i:02d}(x int) (int, string) {{\n"
            f"\ta := core.NewInt(x + {i}).Used()\n"
            f"\tb := core.NewStr(\"k\").Used()\n"
            f"\treturn a, b\n}}\n"
        )
        pkgs.append(f"./imp{i:02d}")
    return pkgs

def measure_mode(go_bin: Path, mod: Path, seed: Path | None, base_env: dict[str, str], dedup: int) -> dict[str, int | float]:
    cache_dir = Path(tempfile.mkdtemp(prefix=f"gendedup-{dedup}-"))
    try:
        if seed and seed.exists():
            shutil.rmtree(cache_dir)
            shutil.copytree(seed, cache_dir)
        env = dict(base_env, GOCACHE=str(cache_dir))
        gcflag = f"-gcflags=example.com/gendag/...=-d=genericsdedup={dedup}"
        t0 = time.perf_counter()
        p = subprocess.Popen([str(go_bin), "build", gcflag, "./..."], cwd=mod, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        _, st, ru = os.wait4(p.pid, 0)
        wall = time.perf_counter() - t0
        if os.waitstatus_to_exitcode(st) != 0:
            raise SystemExit(p.stderr.read().decode())
        out = subprocess.check_output(
            [str(go_bin), "list", "-export", gcflag, "-f", "{{.ImportPath}}\t{{.Export}}", "./..."],
            cwd=mod, env=env, text=True,
        )
        ar_bytes = pkgdef_bytes = obj_bytes = text_syms = 0
        for line in out.strip().splitlines():
            _, exp = line.split("\t")
            ep = Path(exp)
            ar_bytes += ep.stat().st_size
            pd, ob = parse_ar_sizes(ep)
            pkgdef_bytes += pd
            obj_bytes += ob
            nm = subprocess.check_output([str(go_bin), "tool", "nm", str(ep)], env=env, text=True)
            text_syms += sum(1 for r in nm.splitlines() if " T " in r or " t " in r)
        cache_blocks = sum(f.stat().st_blocks * 512 for f in cache_dir.rglob("*") if f.is_file())
        return {
            "wall_s": round(wall, 6),
            "cpu_s": round(ru.ru_utime + ru.ru_stime, 6),
            "text_symbols": text_syms,
            "archive_bytes": ar_bytes,
            "pkgdef_bytes": pkgdef_bytes,
            "go_obj_bytes": obj_bytes,
            "gocache_allocated_bytes": cache_blocks,
        }
    finally:
        shutil.rmtree(cache_dir, ignore_errors=True)

def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--goroot", type=Path, required=True)
    ap.add_argument("--seed-cache", type=Path, default=None)
    ap.add_argument("--importers", type=int, default=12)
    ap.add_argument("--output", type=Path, default=HERE / "results.json")
    opts = ap.parse_args()
    goroot = opts.goroot.resolve()
    go_bin = goroot / "bin" / "go"
    work = Path(tempfile.mkdtemp(prefix="gendag-work-"))
    try:
        base_env = dict(os.environ, GOROOT=str(goroot), GOENV="off", GOFLAGS="", GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local", CGO_ENABLED="0")
        mod = work / "mod"
        make_generic_dag(mod, opts.importers)
        off = measure_mode(go_bin, mod, opts.seed_cache, base_env, 0)
        on = measure_mode(go_bin, mod, opts.seed_cache, base_env, 1)
        delta = {
            k: round((float(on[k]) - float(off[k])) / float(off[k]) * 100.0, 2)
            for k in ("text_symbols", "archive_bytes", "pkgdef_bytes", "go_obj_bytes", "cpu_s", "wall_s")
            if float(off[k]) > 0
        }
        res = {
            "issue": "#418",
            "revision": subprocess.check_output(["git", "-C", str(goroot), "rev-parse", "HEAD"], text=True).strip(),
            "go_version": subprocess.check_output([str(go_bin), "version"], env=base_env, text=True).strip(),
            "host": {"platform": platform.platform(), "cpus": os.cpu_count()},
            "default_genericsdedup": 1,
            "importers": opts.importers,
            "genericsdedup_0": off,
            "genericsdedup_1": on,
            "delta_pct": delta,
        }
        opts.output.write_text(json.dumps(res, indent=2) + "\n")
    finally:
        shutil.rmtree(work, ignore_errors=True)

if __name__ == "__main__":
    main()
