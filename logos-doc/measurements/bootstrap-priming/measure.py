#!/usr/bin/env python3
"""Measure tree.tgz + GOCACHE relocation cache transfer and Go 1.27+ bootstrap check (#460, #443)."""
from __future__ import annotations
import argparse, json, os, platform, shutil, subprocess, tarfile, tempfile, time
from pathlib import Path

HERE = Path(__file__).resolve().parent

def make_module(root: Path, n: int = 10) -> None:
    root.mkdir(parents=True, exist_ok=True)
    (root / "go.mod").write_text("module example.com/transferbench\n\ngo 1.27\n")
    for i in range(n):
        p = root / f"p{i:02d}"
        p.mkdir()
        imp = f'import "example.com/transferbench/p{i-1:02d}"\n' if i > 0 else ""
        prev = f"p{i-1:02d}.Compute(x)" if i > 0 else "x"
        (p / f"p{i:02d}.go").write_text(
            f"package p{i:02d}\n\n{imp}\nfunc Compute(x int) int {{ return ({prev}) + {i + 1} }}\n"
        )

def count_compiles_toolexec(marker_dir: str, argv: list[str]) -> None:
    if Path(argv[0]).stem == "compile" and "-V=full" not in argv[1:]:
        pkg = os.environ.get("TOOLEXEC_IMPORTPATH", "")
        if pkg.startswith("example.com/transferbench/"):
            fd, p = tempfile.mkstemp(dir=marker_dir, prefix="c-")
            os.close(fd)
            Path(p).write_text(pkg)
    os.execv(argv[0], argv)

def main() -> None:
    if len(os.sys.argv) > 2 and os.sys.argv[1] == "--toolexec":
        count_compiles_toolexec(os.sys.argv[2], os.sys.argv[3:])
        return
    ap = argparse.ArgumentParser()
    ap.add_argument("--goroot", type=Path, required=True)
    ap.add_argument("--bootstrap-goroot", type=Path, default=None)
    ap.add_argument("--seed-cache", type=Path, default=None)
    ap.add_argument("--output", type=Path, default=HERE / "results.json")
    opts = ap.parse_args()
    goroot = opts.goroot.resolve()
    go_bin = goroot / "bin" / "go"
    logos_bin = goroot / "bin" / "logos"
    work = Path(tempfile.mkdtemp(prefix="priming-transfer-"))
    try:
        cache_dir = work / "gocache"
        if opts.seed_cache and opts.seed_cache.exists():
            shutil.copytree(opts.seed_cache, cache_dir)
        else:
            cache_dir.mkdir()
        env = dict(os.environ, GOROOT=str(goroot), GOCACHE=str(cache_dir), GOENV="off", GOFLAGS="", GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local", CGO_ENABLED="0")
        producer = work / "producer_tree"
        make_module(producer, 10)
        m1, m2, m3 = work / "m1", work / "m2", work / "m3"
        m1.mkdir(); m2.mkdir(); m3.mkdir()
        tx1 = f'"{os.sys.executable}" "{Path(__file__).resolve()}" --toolexec "{m1}"'
        t0 = time.perf_counter()
        subprocess.run([str(go_bin), "build", "-trimpath", f"-toolexec={tx1}", "./..."], cwd=producer, env=env, check=True)
        cold_wall = time.perf_counter() - t0
        subprocess.run([str(logos_bin), "build", "-trimpath", "./..."], cwd=producer, env=env, check=True)
        cold_compiles = len(list(m1.glob("c-*")))

        tree_tgz = work / "tree.tgz"
        with tarfile.open(tree_tgz, "w:gz") as tf:
            for item in sorted(producer.rglob("*")):
                tf.add(item, arcname=item.relative_to(producer))
        consumer = work / "relocated_consumer_tree"
        consumer.mkdir()
        with tarfile.open(tree_tgz, "r:gz") as tf:
            for member in tf.getmembers():
                tf.extract(member, path=consumer)

        tx2 = f'"{os.sys.executable}" "{Path(__file__).resolve()}" --toolexec "{m2}"'
        t1 = time.perf_counter()
        subprocess.run([str(go_bin), "build", "-trimpath", f"-toolexec={tx2}", "./..."], cwd=consumer, env=env, check=True)
        reloc_go_wall = time.perf_counter() - t1
        reloc_go_compiles = len(list(m2.glob("c-*")))

        tx3 = f'"{os.sys.executable}" "{Path(__file__).resolve()}" --toolexec "{m3}"'
        t2 = time.perf_counter()
        subprocess.run([str(logos_bin), "build", "-trimpath", f"-toolexec={tx3}", "./..."], cwd=consumer, env=env, check=True)
        reloc_logos_wall = time.perf_counter() - t2
        reloc_logos_compiles = len(list(m3.glob("c-*")))

        if reloc_go_compiles != 0 or reloc_logos_compiles != 0:
            raise SystemExit(f"expected 0 relocated compiles, got go={reloc_go_compiles} logos={reloc_logos_compiles}")

        boot_ver = ""
        if opts.bootstrap_goroot and (opts.bootstrap_goroot / "bin/go").exists():
            boot_ver = subprocess.check_output([str(opts.bootstrap_goroot / "bin/go"), "env", "GOVERSION"], text=True).strip()

        cache_bytes = sum(f.stat().st_size for f in cache_dir.rglob("*") if f.is_file())
        payload = {
            "issues": ["#460", "#443"],
            "revision": subprocess.check_output(["git", "-C", str(goroot), "rev-parse", "HEAD"], text=True).strip(),
            "go_version": subprocess.check_output([str(go_bin), "version"], env=env, text=True).strip(),
            "bootstrap_goversion_verified": boot_ver,
            "host": {"platform": platform.platform(), "cpus": os.cpu_count()},
            "tree_tgz_bytes": tree_tgz.stat().st_size,
            "primed_gocache_bytes": cache_bytes,
            "producer_cold_build": {"wall_s": round(cold_wall, 6), "module_compiles": cold_compiles},
            "relocated_consumer_go_build": {"wall_s": round(reloc_go_wall, 6), "module_compiles": reloc_go_compiles},
            "relocated_consumer_logos_build": {"wall_s": round(reloc_logos_wall, 6), "module_compiles": reloc_logos_compiles},
        }
        opts.output.write_text(json.dumps(payload, indent=2) + "\n")
    finally:
        shutil.rmtree(work, ignore_errors=True)

if __name__ == "__main__":
    main()
