"""Collect paired CI cache-transfer evidence without changing setup or cache policy."""

import argparse
import base64
import hashlib
import json
import math
import os
import re
import shlex
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
from pathlib import Path

Record = dict[str, object]
SUITES = {
    "stdlib": ("strings",),
    "compiler": ("cmd/compile/internal/ssa",),
    "logos": ("cmd/go", "-run", "^TestScript$/^logos_constmap_switch$"),
    "nopath": ("strings",),
}
UNKNOWN = "insufficient_evidence"
TOOLS = ("compile", "link", "asm", "cgo", "pack")


def write_json(path: Path, record: Record) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", encoding="utf-8") as tmp:
        json.dump(record, tmp, indent=2, sort_keys=True, allow_nan=False)
        tmp.write("\n")
        tmp.flush()
        os.link(tmp.name, path)


def archive_stats(path: Path) -> Record:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
        size = handle.tell()
    if not size:
        raise ValueError(f"empty archive: {path}")
    return {"bytes": size, "sha256": digest.hexdigest()}


def pack_cache(home: Path, cache: Path, out: Path) -> Record | None:
    member = cache.resolve().relative_to(home.resolve())
    if not cache.exists():
        return None
    if not cache.is_dir() or member.name != "go-build" or out.resolve().is_relative_to(cache.resolve()):
        raise ValueError("expected a home-relative go-build cache outside the output directory")
    started = time.monotonic()
    subprocess.run(["tar", "-C", home, "-czf", out, "--", member], check=True, timeout=300)
    elapsed = time.monotonic() - started
    return dict(archive_stats(out), pack_s=elapsed, member_prefix=str(member))


def pack_tree(workspace: Path, out: Path) -> Record:
    started = time.monotonic()
    listing = subprocess.run(
        ["git", "ls-files", "-z", "-o", "-i", "--exclude-standard"],
        cwd=workspace, stdout=subprocess.PIPE, check=True, timeout=120,
    ).stdout
    if b"bin/go" not in listing.split(b"\0"):
        raise ValueError("build the toolchain before packing tree.tgz")
    subprocess.run(["tar", "--null", "-T", "-", "-czf", out], cwd=workspace,
                   input=listing, check=True, timeout=300)
    elapsed = time.monotonic() - started
    return dict(archive_stats(out), pack_s=elapsed)


def unpack_cache(archive: Path, home: Path) -> tuple[Path, Record]:
    home.mkdir(parents=True, exist_ok=False)
    size = files = 0
    prefix: Path | None = None
    with tarfile.open(archive, "r|gz") as packed:
        for member in packed:
            name = Path(member.name)
            if name.is_absolute() or ".." in name.parts or not (member.isdir() or member.isfile()):
                raise ValueError(f"unsafe cache member: {name}")
            if prefix is None:
                prefix = name
            if prefix.name != "go-build" or not name.is_relative_to(prefix):
                raise ValueError(f"unexpected cache member: {name}")
            files += int(member.isfile())
            size += member.size
    if prefix is None or not files:
        raise ValueError("cache archive has no files")
    started = time.monotonic()
    subprocess.run(["tar", "-xzf", archive, "-C", home], check=True, timeout=300)
    elapsed = time.monotonic() - started
    restored = home / prefix
    if not restored.is_dir():
        raise ValueError("cache root is not a directory")
    return restored, {"extract_s": elapsed, "files": files, "bytes": size}


def cache_actions(cache: Path) -> set[str]:
    """Index pre-probe disk-cache keys in cmd/internal/buildid.HashToString form."""
    return {
        base64.urlsafe_b64encode(bytes.fromhex(entry.name[:30])).decode("ascii")
        for entry in cache.glob("??/*-a")
        if re.fullmatch(r"[0-9a-f]{64}-a", entry.name) and entry.is_file()
    }


def action_counts(graph: Path, restored: set[str]) -> dict[str, int]:
    counts = {name: 0 for name in TOOLS}
    counts.update(restored_hits=0, other_reuse=0)
    actions = json.loads(graph.read_bytes())
    if not isinstance(actions, list) or not actions:
        raise ValueError("missing Go action graph")
    for action in actions:
        commands = action.get("Cmd") or []
        for command in commands:
            tool = Path(shlex.split(command)[0]).name
            if tool in TOOLS:
                counts[tool] += 1
        if action["Mode"] != "build" or commands or not action.get("BuildID"):
            continue
        key = action.get("ActionID")
        if key in restored and action["BuildID"].startswith(key + "/") and not action.get("Target"):
            counts["restored_hits"] += 1
        else:
            counts["other_reuse"] += 1
    return counts


def probe_env(workspace: Path, home: Path, cache: Path, suite: str) -> dict[str, str]:
    entries = [p for p in os.environ["PATH"].split(os.pathsep) if p and
               Path(p).resolve() not in (workspace / "bin", workspace / "lib/wasm")]
    env = {"HOME": str(home), "GOCACHE": str(cache), "GOTOOLCHAIN": "local",
           "GOPROXY": "off", "GOSUMDB": "off", "GOENV": "off", "GOWORK": "off",
           "GOTELEMETRY": "off", "LANG": "C.UTF-8"}
    if suite != "nopath":
        entries[:0] = [str(workspace / "bin"), str(workspace / "lib/wasm")]
        env["GOROOT"] = str(workspace)
    env["PATH"] = os.pathsep.join(entries)
    for key in ("GOAMD64", "GOARCH", "GOOS", "GOMAXPROCS", "CGO_ENABLED", "CC", "USER"):
        if key in os.environ:
            env[key] = os.environ[key]
    return env


def output(command: list[str], cwd: Path, env: dict[str, str] | None = None) -> str:
    return subprocess.run(command, cwd=cwd, env=env, stdout=subprocess.PIPE, check=True,
                          timeout=60, text=True).stdout.strip()


def identity(workspace: Path, runner_class: str) -> Record:
    return {
        "revision": output(["git", "rev-parse", "HEAD"], workspace),
        "runner_class": runner_class,
        "go_version": output([str(workspace / "bin/go"), "version"], workspace,
                             dict(os.environ, GOTOOLCHAIN="local", GOROOT=str(workspace))),
    }


def test_outcomes(events: Path) -> tuple[int, str]:
    outcomes = []
    with events.open("rb") as stream:
        for line in stream:
            event = json.loads(line)
            if event.get("Test") and event["Action"] in ("pass", "skip", "fail"):
                outcomes.append((event["Package"], event["Test"], event["Action"]))
    digest = hashlib.sha256(json.dumps(sorted(outcomes)).encode()).hexdigest()
    passed = sum(status == "pass" for _, _, status in outcomes)
    if not passed:
        raise ValueError(f"no passing tests in {events}")
    return passed, digest


def run_probe(args: argparse.Namespace, home: Path, cache: Path, logs: Path) -> Record:
    workspace, suite = args.workspace, args.suite
    logs.mkdir()
    home.mkdir(parents=True, exist_ok=True)
    env = probe_env(workspace, home, cache, suite)
    go = shutil.which("go", path=env["PATH"]) if suite == "nopath" else str(workspace / "bin/go")
    if not go or (suite == "nopath" and Path(go).resolve().is_relative_to(workspace)):
        raise ValueError("nopath needs a stock Go installation outside the checkout")
    cwd = home if suite == "nopath" else workspace / "src"
    before = cache_actions(cache)
    version = output([go, "version"], cwd, env)
    graph = logs / "actions.json"
    events = logs / "tests.jsonl"
    command = [go, "test", "-json", "-count=1", f"-debug-actiongraph={graph}", *SUITES[suite]]
    with events.open("xb") as stdout, (logs / "stderr").open("xb") as stderr:
        started = time.monotonic()
        result = subprocess.run(command, cwd=cwd, env=env, stdout=stdout, stderr=stderr, timeout=1800)
        elapsed = time.monotonic() - started
    record: Record = {"wall_s": elapsed, "exit_code": result.returncode, "tool_version": version}
    if result.returncode:
        return record
    passed, digest = test_outcomes(events)
    return dict(record, tests=passed, evidence_sha256=digest, **action_counts(graph, before))


def produce(workspace: Path, tc: Path, runner_class: str) -> Record:
    tc.mkdir()
    producer = identity(workspace, runner_class)
    cache = output([str(workspace / "bin/go"), "env", "GOCACHE"], workspace,
                   dict(os.environ, GOTOOLCHAIN="local", GOROOT=str(workspace)))
    if not Path(cache).is_absolute():
        raise ValueError("go env GOCACHE did not identify an absolute cache path")
    return dict(producer, role="producer", tree_tgz=pack_tree(workspace, tc / "tree.tgz"),
                cache_tgz=pack_cache(Path.home(), Path(cache), tc / "cache.tgz"))


def consume(args: argparse.Namespace, tc: Path) -> Record:
    record: Record = dict(identity(args.workspace, args.runner_class), role="consumer", suite=args.suite,
                          tree_tgz=archive_stats(tc / "tree.tgz"), cold_first=args.cold_first,
                          cache_tgz=None, extract=None, warm=None)
    archive = tc / "cache.tgz"
    with tempfile.TemporaryDirectory(prefix="logos-transfer-") as scratch:
        for arm in (("cold", "warm") if args.cold_first else ("warm", "cold")):
            home = Path(scratch) / arm
            cache = home / ".cache/go-build"
            if arm == "warm":
                if not archive.exists():
                    continue
                record["cache_tgz"] = archive_stats(archive)
                cache, record["extract"] = unpack_cache(archive, home)
            record[arm] = run_probe(args, home, cache, args.out / arm)
    return record


def measurements(row: object) -> Record:
    if not isinstance(row, dict):
        raise ValueError("expected a measurement object")
    return row


def count(row: Record, key: str) -> int:
    value = row.get(key)
    if type(value) is not int or value < 0:
        raise ValueError(f"missing or invalid {key}")
    return value


def duration(row: Record, key: str) -> float:
    value = row.get(key)
    if not isinstance(value, (int, float)) or isinstance(value, bool) or not math.isfinite(value) or value < 0:
        raise ValueError(f"missing or invalid {key}")
    if value == 0 and key != "uncertainty_s":
        raise ValueError(f"zero {key}")
    return float(value)


def same(key: str, *rows: Record, pattern: str = r"\S.*") -> str:
    value = rows[0].get(key)
    if not isinstance(value, str) or not re.fullmatch(pattern, value) or any(row.get(key) != value for row in rows[1:]):
        raise ValueError(f"missing or unmatched {key}")
    return value


def match_archives(producer: Record, consumer: Record) -> None:
    for artifact in ("tree_tgz", "cache_tgz"):
        source = measurements(producer[artifact])
        restored = measurements(consumer[artifact])
        same("sha256", source, restored, pattern="[0-9a-f]{64}")
        size = count(source, "bytes")
        if not size or count(restored, "bytes") != size:
            raise ValueError(f"mismatched {artifact} size")


def probe_pair(producer: Record, consumer: Record) -> Record:
    if producer.get("role") != "producer" or consumer.get("role") != "consumer":
        raise ValueError("wrong producer or consumer role")
    revision = same("revision", producer, consumer, pattern="[0-9a-f]{40}")
    producer_runner = same("runner_class", producer)
    runner = same("runner_class", consumer)
    version = same("go_version", producer, consumer)
    suite = same("suite", consumer)
    if suite not in SUITES or type(consumer["cold_first"]) is not bool:
        raise ValueError("invalid suite or probe order")
    match_archives(producer, consumer)
    warm, cold = measurements(consumer["warm"]), measurements(consumer["cold"])
    tool = same("tool_version", warm, cold)
    if suite != "nopath" and tool != version:
        raise ValueError("unexpected Go toolchain")
    evidence = same("evidence_sha256", warm, cold, pattern="[0-9a-f]{64}")
    for arm in (warm, cold):
        if count(arm, "exit_code") or not count(arm, "tests") or arm["tests"] != warm["tests"]:
            raise ValueError("failed or unmatched tests")
        count(arm, "compile")
    if count(cold, "restored_hits"):
        raise ValueError("cold probe used restored entries")
    extract = measurements(consumer["extract"])
    if not count(extract, "bytes"):
        raise ValueError("empty cache")
    cache = measurements(producer["cache_tgz"])
    tree = measurements(consumer["tree_tgz"])
    return dict(revision=revision, runner_class=runner, suite=suite, go_version=version,
                producer_runner_class=producer_runner, tree_sha256=tree["sha256"],
                tool_version=tool, probe_evidence=evidence, cold_first=consumer["cold_first"],
                saved_probe_s=duration(cold, "wall_s") - duration(warm, "wall_s"),
                producer_pack_s=duration(cache, "pack_s"), consumer_extract_s=duration(extract, "extract_s"),
                cache_sha256=cache["sha256"], cache_bytes=cache["bytes"], extracted_bytes=extract["bytes"],
                probe_restored_hits=count(warm, "restored_hits"), warm_compile=warm["compile"], cold_compile=cold["compile"])


def verdict(net: float, uncertainty: float, savings: tuple[float, float], hits: int) -> str:
    if net < -uncertainty and max(savings) <= 0 and min(savings) < -uncertainty:
        return "drop_cache_transfer"
    if net > uncertainty and hits and min(savings) >= 0 and max(savings) > uncertainty:
        return "keep_cache_transfer"
    return UNKNOWN


def run_pair(probe: Record, metrics: Record) -> Record:
    same("suite", probe, metrics)
    same("cache_sha256", probe, metrics)
    baseline, candidate = measurements(metrics["warm"]), measurements(metrics["cold"])
    for key in ("revision", "runner_class", "tool_version"):
        same(key, probe, baseline, candidate)
    same("tree_sha256", probe, baseline, candidate, pattern="[0-9a-f]{64}")
    evidence = same("evidence_sha256", baseline, candidate, pattern="[0-9a-f]{64}")
    ids = [same("id", baseline), same("id", candidate)]
    if count(baseline, "exit_code") or count(candidate, "exit_code"):
        raise ValueError("failed CI suite")
    if ids[0] == ids[1] or count(baseline, "cache_bytes") != probe["cache_bytes"]:
        raise ValueError("unmatched run IDs or cache bytes")
    hits = count(baseline, "restored_hits")
    if count(candidate, "cache_bytes") or count(candidate, "restored_hits"):
        raise ValueError("tree-only job reports cache transfer or restored hits")
    fanout = count(metrics, "fanout")
    if not fanout:
        raise ValueError("missing active consumers")
    upload, download = duration(metrics, "upload_s"), duration(metrics, "download_s")
    uncertainty = duration(metrics, "uncertainty_s")
    cost = duration(probe, "consumer_extract_s") + download + (duration(probe, "producer_pack_s") + upload) / fanout
    saved = probe["saved_probe_s"]
    if not isinstance(saved, float):
        raise ValueError("missing probe delta")
    net = saved - cost
    minutes = duration(candidate, "runner_minutes") - duration(baseline, "runner_minutes")
    critical = duration(candidate, "critical_path_s") - duration(baseline, "critical_path_s")
    if not all(math.isfinite(value) for value in (net, minutes * 60, critical)):
        raise ValueError("unrepresentable time delta")
    return dict(run_ids=ids, suite_evidence=evidence, fanout=fanout, required_transfer_s=cost,
                net_s=net, upload_s=upload, download_s=download, restored_hits=hits,
                runner_minutes_saved=minutes, critical_path_saved_s=critical, uncertainty_s=uncertainty,
                verdict=verdict(net, uncertainty, (minutes * 60, critical), hits))


def break_even(producer: Record, consumer: Record, metrics: Record | None) -> Record:
    result: Record = {"verdict": UNKNOWN, "net_s": None, "required_transfer_s": None}
    try:
        result.update(probe_pair(measurements(producer), measurements(consumer)))
        if metrics is None:
            raise ValueError("matched runner measurements not supplied")
        result.update(run_pair(result, measurements(metrics)))
        if result["verdict"] == UNKNOWN:
            result["reason"] = "uncertain net, conflicting runner outcomes or no attributed benefit"
    except (KeyError, ValueError, OverflowError) as error:
        result["reason"] = f"incomplete or inconsistent measurements: {error}"
    return result


def summarize(pairs: list[Record]) -> str:
    if not pairs or any(pair["verdict"] == UNKNOWN for pair in pairs):
        return UNKNOWN
    if {pair["cold_first"] for pair in pairs} != {True, False}:
        return UNKNOWN
    run_ids = [pair["run_ids"] for pair in pairs]
    if len({run for ids in run_ids if isinstance(ids, list) for run in ids}) != 2 * len(pairs):
        return UNKNOWN
    for key in ("verdict", "revision", "runner_class", "producer_runner_class", "suite", "go_version", "tool_version",
                "probe_evidence", "suite_evidence", "fanout"):
        if any(pair[key] != pairs[0][key] for pair in pairs):
            return UNKNOWN
    return str(pairs[0]["verdict"])


def report(args: argparse.Namespace) -> None:
    if len(args.producer) != len(args.consumer) or (args.metrics and len(args.metrics) != len(args.consumer)):
        raise ValueError("supply one producer, consumer and optional metrics file per pair")
    pairs = []
    for index, path in enumerate(args.producer):
        producer = json.loads(path.read_bytes())
        consumer = json.loads(args.consumer[index].read_bytes())
        metrics = json.loads(args.metrics[index].read_bytes()) if args.metrics else None
        pairs.append(break_even(producer, consumer, metrics))
    write_json(args.json, {"pairs": pairs, "verdict": summarize(pairs)})


def arguments() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    for command in ("producer", "consumer", "snapshot"):
        p = sub.add_parser(command)
        p.add_argument("--workspace", type=Path, default=Path.cwd())
        p.add_argument("--out", type=Path, required=True)
        p.add_argument("--runner-class", required=True)
        if command != "snapshot":
            p.add_argument("--json", type=Path)
        if command != "producer":
            p.add_argument("--suite", choices=SUITES, required=True)
            p.add_argument("--cold-first", action="store_true")
        if command == "consumer":
            p.add_argument("--tc", type=Path, default=Path.home() / "tc")
    p = sub.add_parser("report")
    for key in ("producer", "consumer", "metrics"):
        p.add_argument(f"--{key}", type=Path, action="append", required=key != "metrics")
    p.add_argument("--json", type=Path, required=True)
    return parser.parse_args()


def main() -> int:
    args = arguments()
    try:
        if args.command == "report":
            report(args)
            return 0
        args.workspace, args.out = args.workspace.resolve(), args.out.resolve()
        if args.out.is_relative_to(args.workspace):
            raise ValueError("put the output directory outside the checkout")
        args.out.mkdir(parents=True, exist_ok=False)
        tc = args.tc.resolve() if args.command == "consumer" else args.out / "tc"
        if args.command != "consumer":
            producer = produce(args.workspace, tc, args.runner_class)
            write_json(getattr(args, "json", None) or args.out / "producer.json", producer)
        if args.command == "producer":
            return 0
        consumer = consume(args, tc)
        write_json(getattr(args, "json", None) or args.out / "consumer.json", consumer)
        if args.command == "snapshot":
            write_json(args.out / "report.json", {"pairs": [break_even(producer, consumer, None)], "verdict": UNKNOWN})
        return int(any(isinstance(arm, dict) and arm["exit_code"] for arm in (consumer["warm"], consumer["cold"])))
    except (OSError, ValueError, subprocess.SubprocessError, tarfile.TarError, EOFError) as error:
        print(f"cache-transfer: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
