#!/usr/bin/env python3
# pyright: strict
"""Record eight explicit purego FFI tests without replacing its full suite."""

from __future__ import annotations

import argparse
import tempfile
from dataclasses import asdict, replace
from pathlib import Path

from replay_backends import Replay, RuntimeResult, assess_runtime, read_cases
from run import (
    copy_source,
    environment,
    execute,
    file_hash,
    git,
    save_report,
    toolchain_identity,
    verify_source,
)

ROOT = Path(__file__).resolve().parent
TESTS = (
    "TestSimpleDlsym",
    "TestNestedDlopenCall",
    "TestSyscallN",
    "TestCallGoFromSharedLib",
    "TestNewCallbackFloat64AndIntMix",
    "TestNewCallbackInt64ResultWithStackArgs",
    "TestRegisterFunc_StackCallback",
    "TestRegisterFunc_StackAlignment",
)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    for name in (
        "go-oracle",
        "go-candidate",
        "logos",
        "source-root",
        "module-cache",
        "cache-root",
        "tmpdir",
        "out",
    ):
        parser.add_argument(f"--{name}", type=Path, required=True)
    args = parser.parse_args()
    out: Path = args.out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    target = out / "report.json"
    if target.exists():
        raise ValueError("report already exists; use a fresh output directory")
    manifest = ROOT / "corpus.json"
    selected = read_cases(manifest).get("purego-ffi")
    if selected is None:
        raise ValueError("manifest must contain exactly one purego-ffi case")
    case = replace(selected, id="purego-ffi-focused", patterns=(".",))
    source = verify_source(
        case, args.source_root.resolve(), args.module_cache.resolve(), ROOT
    )
    tools: dict[str, Path] = {
        "oracle": args.go_oracle.resolve(),
        "go": args.go_candidate.resolve(),
        "logos": args.logos.resolve(),
    }
    rows: list[dict[str, object]] = []
    report: dict[str, object] = {
        "complete": False,
        "scope": "eight selected upstream FFI tests; full suite remains separate",
        "case": asdict(case),
        "source_case_id": selected.id,
        "source_digest": source.digest,
        "expected_top_level_tests": TESTS,
        "manifest_sha256": file_hash(manifest),
        "runner_sha256": file_hash(ROOT / "run.py"),
        "replay_sha256": file_hash(Path(__file__)),
        "source_revision": git(ROOT.parents[1], "rev-parse", "HEAD"),
        "rows": rows,
    }
    save_report(target, report)
    profile = Replay(case, top_level=tuple((case.module, test) for test in TESTS))
    baseline: RuntimeResult | None = None
    for name, binary in tools.items():
        env = environment(
            case,
            binary,
            args.module_cache.resolve(),
            args.cache_root.resolve() / case.id / name,
            1,
        )
        env.update(
            GOMEMLIMIT="384MiB",
            TMPDIR=str(args.tmpdir.resolve()),
            CC="/usr/bin/cc",
            CXX="/usr/bin/c++",
            PUREGO_TEST_PREBUILT_LIBDIR="",
        )
        identity = toolchain_identity(binary, env, ROOT, out / "tools" / name)
        with tempfile.TemporaryDirectory(dir=out) as temporary:
            work = Path(temporary) / "work"
            copy_source(source, work)
            run = execute(
                (
                    str(binary),
                    "test",
                    "-json",
                    "-count=1",
                    "-short",
                    "-timeout=120s",
                    "-run",
                    "^(" + "|".join(TESTS) + ")$",
                    ".",
                ),
                work,
                env,
                out / name,
                600,
            )
        result = assess_runtime(run, name, profile, baseline)
        if name == "oracle":
            baseline = result
        events = result.events
        started = [] if events is None else [
            test for _, test in events.started if "/" not in test
        ]
        passed = [] if events is None else [
            test for _, test in events.passed if "/" not in test
        ]
        incomplete = [] if events is None else [
            {"Package": package, "Test": test, "Action": action}
            for action, pairs in (("fail", events.failures), ("skip", events.skips))
            for package, test in pairs
        ]
        row: dict[str, object] = {
            "stage": name,
            "tool_sha256": file_hash(binary),
            "tool_identity": identity,
            "run": asdict(run),
            "assessment": asdict(result.assessment),
            "event_error": result.event_error,
            "started": started,
            "passed": passed,
            "failed_or_skipped": incomplete,
            "exact_execution": events is not None and not incomplete,
            "status": "pass" if result.accepted else "failed",
        }
        rows.append(row)
        save_report(target, report)
        print(f"{name}: {row['status']}", flush=True)
    report["complete"] = True
    save_report(target, report)
    return int(any(row["status"] != "pass" for row in rows))


if __name__ == "__main__":
    raise SystemExit(main())
