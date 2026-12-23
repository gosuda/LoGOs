#!/usr/bin/env python3
"""Compare cmd/compile with and without scoped xposmap clearing (issue #427).

The baseline compiler is the current tree with xposmap.go overlaid by its
version before the change. Each compile command that cmd/go issues for a
workload is recorded once and replayed with both compilers, so paths, build IDs
and inputs are identical and the objects can be compared byte for byte.

Run on an idle host with a toolchain built from the revision under test:

    python3 logos-doc/measurements/xposmap-clear/measure.py --goroot "$PWD"
"""

import argparse
import hashlib
import json
import math
import os
import platform
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
from dataclasses import dataclass
from pathlib import Path
from typing import TypedDict

HERE = Path(__file__).resolve().parent
SOURCE = "src/cmd/compile/internal/ssa/xposmap.go"
BASELINE = "50c90755c2^"
PARSER = "github.com/msuozzo/bonsai/bonsai-markdown-inline"
PARSER_VERSION = "v0.5.0"
LABELS = ("baseline", "candidate")
PASSES = ("nilcheckelim", "late_nilcheck")
PASS_TIME = re.compile(r"\t(nilcheckelim|late_nilcheck)\tTIME\(ns\)\t(\d+)\t")
MEMORY_STAT = re.compile(r"^# (TotalAlloc|Mallocs) = (\d+)$", re.MULTILINE)
PERCENTILES = (50, 95, 99, 100)

type Totals = dict[str, float]


class CompileCommand(TypedDict):
    package: str
    cwd: str
    args: list[str]


@dataclass(frozen=True)
class Toolchain:
    go: Path
    env: dict[str, str]
    out: Path


@dataclass(frozen=True)
class Replay:
    wall_s: float
    cpu_s: float
    output: str
    object_digest: str


def expand_response_file(arg: str) -> list[str]:
    if not arg.startswith("@"):
        return [arg]
    return shlex.split(Path(arg[1:]).read_text())


def record(directory: str, command: list[str]) -> None:
    tool, args = command[0], command[1:]
    if Path(tool).stem == "compile" and "-V=full" not in args:
        expanded = [part for arg in args for part in expand_response_file(arg)]
        recorded = CompileCommand(
            package=expanded[expanded.index("-p") + 1],
            cwd=os.getcwd(),
            args=expanded,
        )
        fd, _ = tempfile.mkstemp(dir=directory, suffix=".json")
        with os.fdopen(fd, "w") as f:
            json.dump(recorded, f)
    os.execv(tool, command)


def capture(
    toolchain: Toolchain, name: str, cwd: Path, packages: list[str]
) -> list[CompileCommand]:
    directory = toolchain.out / name
    directory.mkdir()
    toolexec = f'"{sys.executable}" "{Path(__file__).resolve()}" --record "{directory}"'
    subprocess.run(
        [toolchain.go, "build", "-a", "-work", f"-toolexec={toolexec}", *packages],
        cwd=cwd,
        env=toolchain.env,
        check=True,
    )
    commands: list[CompileCommand] = [
        json.loads(p.read_text()) for p in directory.glob("*.json")
    ]
    return sorted(commands, key=lambda c: c["package"])


def replay(
    toolchain: Toolchain, label: str, command: CompileCommand, extra: list[str]
) -> Replay:
    obj = toolchain.out / "obj.a"
    args = list(command["args"])
    args[args.index("-o") + 1] = str(obj)
    package_flag = args.index("-p")
    args[package_flag:package_flag] = extra
    obj.unlink(missing_ok=True)
    with tempfile.TemporaryFile("w+") as log:
        start = time.perf_counter()
        process = subprocess.Popen(
            [toolchain.out / f"compile.{label}", *args],
            cwd=command["cwd"],
            env=toolchain.env,
            stdout=log,
            stderr=log,
        )
        _, status, usage = os.wait4(process.pid, 0)
        wall = time.perf_counter() - start
        process.returncode = os.waitstatus_to_exitcode(status)
        log.seek(0)
        output = log.read()
    if process.returncode:
        raise SystemExit(f"{label} {command['package']} failed:\n{output}")
    return Replay(
        wall_s=wall,
        cpu_s=usage.ru_utime + usage.ru_stime,
        output=output,
        object_digest=hashlib.sha256(obj.read_bytes()).hexdigest(),
    )


def add_package(
    toolchain: Toolchain, label: str, command: CompileCommand, totals: Totals
) -> set[str]:
    profile = toolchain.out / "mem.prof"
    debug = "-d=" + ",".join(f"ssa/{name}/time" for name in PASSES)
    timed = replay(toolchain, label, command, [])
    passes = replay(toolchain, label, command, [debug])
    profiled = replay(toolchain, label, command, [f"-memprofile={profile}"])
    memory = dict(MEMORY_STAT.findall(profile.read_text()))
    totals["wall_s"] += timed.wall_s
    totals["cpu_s"] += timed.cpu_s
    for name, ns in PASS_TIME.findall(passes.output):
        totals[f"{name}_ns"] += int(ns)
    totals["mallocs"] += int(memory["Mallocs"])
    totals["total_alloc_bytes"] += int(memory["TotalAlloc"])
    return {timed.object_digest, passes.object_digest, profiled.object_digest}


def run_once(
    toolchain: Toolchain, commands: list[CompileCommand], order: tuple[str, ...]
) -> dict[str, Totals]:
    keys = ("wall_s", "cpu_s", "mallocs", "total_alloc_bytes")
    keys += tuple(f"{name}_ns" for name in PASSES)
    totals = {label: dict.fromkeys(keys, 0) for label in order}
    for command in commands:
        digests: set[str] = set()
        for label in order:
            digests |= add_package(toolchain, label, command, totals[label])
        if len(digests) != 1:
            raise SystemExit(f"{command['package']}: compiler objects differ")
    for label in order:
        if not all(totals[label][f"{name}_ns"] for name in PASSES):
            raise SystemExit(f"{label}: no nil-check pass timings were reported")
    return totals


def percentiles(samples: list[Totals]) -> dict[str, Totals]:
    ranked = {key: sorted(s[key] for s in samples) for key in samples[0]}
    return {
        f"p{p}" if p < 100 else "max": {
            key: values[math.ceil(p * len(values) / 100) - 1]
            for key, values in ranked.items()
        }
        for p in PERCENTILES
    }


def measure(
    toolchain: Toolchain, commands: list[CompileCommand], runs: int
) -> dict[str, object]:
    samples: dict[str, list[Totals]] = {label: [] for label in LABELS}
    for run in range(runs):
        order = LABELS[::-1] if run % 2 else LABELS
        for label, totals in run_once(toolchain, commands, order).items():
            samples[label].append(totals)
        print(f"run {run + 1}/{runs} done", flush=True)
    return {
        "packages": len(commands),
        "identical_objects": True,
        "percentiles": {label: percentiles(rows) for label, rows in samples.items()},
        "samples": samples,
    }


def build_compilers(toolchain: Toolchain, goroot: Path) -> None:
    source = HERE / "xposmap_baseline.txt"
    overlay = toolchain.out / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(goroot / SOURCE): str(source)}}))
    for label in LABELS:
        flags = [f"-overlay={overlay}"] if label == "baseline" else []
        compiler = toolchain.out / f"compile.{label}"
        subprocess.run(
            [toolchain.go, "build", *flags, "-o", compiler, "cmd/compile"],
            cwd=goroot / "src",
            env=toolchain.env,
            check=True,
        )


def capture_workloads(
    toolchain: Toolchain, goroot: Path
) -> dict[str, list[CompileCommand]]:
    module = toolchain.out / "parser"
    module.mkdir()
    for args in (
        ["mod", "init", "xposmapmeasure"],
        ["get", f"{PARSER}@{PARSER_VERSION}"],
    ):
        subprocess.run([toolchain.go, *args], cwd=module, env=toolchain.env, check=True)
    parser = capture(toolchain, "record-parser", module, [PARSER])
    workloads = {
        "generated_parser": [c for c in parser if c["package"] == PARSER],
        "std_cmd": capture(toolchain, "record-std", goroot / "src", ["std", "cmd"]),
    }
    for name, commands in workloads.items():
        if not commands:
            raise SystemExit(f"{name}: no compile commands were recorded")
    return workloads


def isolated_toolchain(goroot: Path) -> Toolchain:
    out = Path(tempfile.mkdtemp(prefix="xposmap-"))
    (out / "tmp").mkdir()
    env = dict(
        os.environ,
        GOROOT=str(goroot),
        GOENV="off",
        GOFLAGS="",
        GOWORK="off",
        GOTOOLCHAIN="local",
        GOCACHE=str(out / "cache"),
        GOTMPDIR=str(out / "tmp"),
    )
    for key in ("GOOS", "GOARCH", "GOEXPERIMENT", "GOCACHEPROG"):
        env.pop(key, None)
    return Toolchain(go=goroot / "bin" / "go", env=env, out=out)


def main() -> None:
    if len(sys.argv) > 2 and sys.argv[1] == "--record":
        record(sys.argv[2], sys.argv[3:])
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--goroot", type=Path, required=True)
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--output", type=Path, default=HERE / "results.json")
    options = parser.parse_args()
    if not hasattr(os, "wait4"):
        raise SystemExit("xposmap-clear measurements require a POSIX host (os.wait4)")
    goroot = options.goroot.resolve()
    toolchain = isolated_toolchain(goroot)
    try:
        build_compilers(toolchain, goroot)
        workloads = capture_workloads(toolchain, goroot)

        results = {
            "revision": subprocess.check_output(
                ["git", "-C", goroot, "rev-parse", "HEAD"], text=True
            ).strip(),
            "baseline_source": f"xposmap_baseline.txt ({BASELINE}:{SOURCE})",
            "parser": f"{PARSER}@{PARSER_VERSION}",
            "go_version": subprocess.check_output(
                [toolchain.go, "version"], env=toolchain.env, text=True
            ).strip(),
            "host": {"platform": platform.platform(), "cpus": os.cpu_count()},
            "runs": options.runs,
            "workloads": {},
        }
        for name, commands in workloads.items():
            print(f"{name}: {len(commands)} packages", flush=True)
            results["workloads"][name] = measure(toolchain, commands, options.runs)
        options.output.write_text(json.dumps(results, indent=2) + "\n")
    finally:
        shutil.rmtree(toolchain.out, ignore_errors=True)
    print(options.output)


if __name__ == "__main__":
    main()
