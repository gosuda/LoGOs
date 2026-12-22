"""Exercise both campaign readers with zero-exit, file-backed JSON streams."""

import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import replay_ffi as ffi
from run import Source, tree_hash

PUREGO = "github.com/ebitengine/purego"


def case_records(
    package: str, names: tuple[str, ...], fault: str
) -> list[dict[str, str]]:
    events: list[dict[str, str]] = []
    for name in names:
        run = {"Package": package, "Action": "run", "Test": name}
        passed = {**run, "Action": "pass"}
        if name == names[0]:
            events.extend(
                {
                    "missing run": [passed],
                    "duplicate pass": [run, passed, passed],
                    "duplicate pair": [run, passed, run, passed],
                    "reversed": [passed, run],
                }.get(fault, [run, passed])
            )
        else:
            child = {**run, "Test": name + "/child"}
            events.extend(
                [
                    run,
                    child,
                    {**child, "Action": "output", "Output": "ok\n"},
                    {**child, "Action": "pass"},
                    passed,
                ]
            )
    return events


def stream(package: str, names: tuple[str, ...], fault: str = "") -> str:
    if fault == "wrong package":
        package += "/other"
    events = [{"Package": package, "Action": "start"}]
    events.extend(case_records(package, names, fault))
    if fault != "no terminal":
        events.append({"Package": package, "Action": "pass"})
    if fault in ("fail", "skip"):
        events.append({"Package": package, "Action": fault})
    if fault == "build-fail":
        events.append({"ImportPath": package, "Action": fault})
    return "".join(json.dumps(event) + "\n" for event in events) + (
        '{"Action":' if fault == "truncated" else ""
    )


FAULTS = (
    "wrong package",
    "missing run",
    "duplicate pass",
    "duplicate pair",
    "reversed",
    "no terminal",
    "fail",
    "skip",
    "build-fail",
    "truncated",
)


class ReplaySequences(unittest.TestCase):
    def setUp(self) -> None:
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))

    def campaign(self, fault: str, stage: str = "go") -> None:
        directory = self.root / fault
        directory.mkdir()
        argv = ["replay_ffi.py"]
        streams = {}
        for name, option in (
            ("oracle", "go-oracle"),
            ("go", "go-candidate"),
            ("logos", "logos"),
        ):
            tool = directory / name
            tool.write_text('#!/bin/sh\nexec cat "$0.jsonl"\n', encoding="utf-8")
            tool.chmod(0o700)
            streams[name] = stream(PUREGO, ffi.TESTS, fault if stage == name else "")
            tool.with_suffix(".jsonl").write_text(streams[name], encoding="utf-8")
            argv.extend(["--" + option, str(tool)])
        for option in ("source-root", "module-cache", "cache-root", "tmpdir"):
            argv.extend(["--" + option, str(directory)])
        out = directory / "out"
        argv.extend(["--out", str(out)])
        (directory / "go.mod").write_text(f"module {PUREGO}\n", encoding="utf-8")
        files = ("go.mod",)
        source = Source(directory, files, tree_hash(directory, files))
        with (
            patch.object(sys, "argv", argv),
            patch.object(ffi, "verify_source", return_value=source),
            patch.object(ffi, "copy_source", wraps=ffi.copy_source) as copies,
            patch.object(ffi, "toolchain_identity", return_value={}),
            patch.object(ffi, "git", return_value="local"),
        ):
            try:
                status = ffi.main()
            finally:
                self.assertFalse(
                    (out / "work").exists(), "campaign leaked its work tree"
                )
                for call in copies.call_args_list:
                    work = call.args[1]
                    self.assertFalse(work.exists(), f"leaked work tree: {work}")
                    self.assertFalse(
                        work.parent.exists(),
                        f"leaked temporary directory: {work.parent}",
                    )
                self.assertEqual(list(out.glob("tmp*")), [])
        self.assertEqual(copies.call_count, len(streams))
        report = json.loads((out / "report.json").read_text(encoding="utf-8"))
        self.assertTrue(report["complete"])
        rows = report["rows"]
        self.assertEqual([row["stage"] for row in rows], ["oracle", "go", "logos"])
        self.assertEqual(status, 1)
        expected = ["failed"] * 3 if stage == "oracle" else ["pass", "failed", "pass"]
        self.assertEqual([row["status"] for row in rows], expected)
        bad = rows[0 if stage == "oracle" else 1]
        self.assertEqual(
            Path(bad["run"]["stdout"]).read_bytes(), streams[stage].encode("utf-8")
        )
        if fault == "truncated":
            line = streams[stage].count("\n") + 1
            self.assertEqual(bad["assessment"]["status"], "invalid-report")
            self.assertRegex(
                bad["event_error"], rf"^invalid test event at line {line}: .+"
            )

    def test_ffi_candidate_sequences(self) -> None:
        for fault in FAULTS:
            with self.subTest(fault=fault):
                self.campaign(fault)

    def test_broken_reference_cannot_certify_candidates(self) -> None:
        for fault in FAULTS:
            with self.subTest(fault=fault):
                self.campaign(fault, "oracle")

    def language_fixture(self, names: tuple[str, ...]) -> Path:
        scripts = self.root / "misc/logos-dogfood"
        scripts.mkdir(parents=True)
        check = scripts / "check-language.sh"
        check.symlink_to(ffi.ROOT / check.name)
        for script in ffi.ROOT.glob("*.py"):
            (scripts / script.name).symlink_to(script)
        tool = self.root / "bin/logos"
        tool.parent.mkdir()
        tool.write_text(
            '#!/bin/sh\ncase "$1" in\n test) exec cat events.jsonl;;\n'
            " version|lint|build) exit 0;;\n *) exit 2;;\nesac\n",
            encoding="utf-8",
        )
        tool.chmod(0o700)
        for cohort in (
            "inventory",
            "language",
            "parcel",
            "readings",
            "records",
            "tariffs",
        ):
            module = scripts / "fixtures" / cohort
            (module / "sub").mkdir(parents=True)
            package = "example.org/" + cohort
            (module / "go.mod").write_text(f"module {package}\n", encoding="utf-8")
            for folder in (module, module / "sub"):
                (folder / "case_test.lgo").write_text(
                    'package sample\nimport "testing"\n'
                    + "".join(f"func {name}(t *testing.T) {{}}\n" for name in names),
                    encoding="utf-8",
                )
            (module / "events.jsonl").write_text(
                stream(package, names) + stream(package + "/sub", names),
                encoding="utf-8",
            )
        return check

    def test_language_package_sequences(self) -> None:
        names = ("TestShared", "TestOther")
        check = self.language_fixture(names)
        target = check.parent / "fixtures/inventory/events.jsonl"
        for fault in ("", "missing shared", *FAULTS):
            with self.subTest(fault=fault):
                selected = names[1:] if fault == "missing shared" else names
                target.write_text(
                    stream("example.org/inventory", names)
                    + stream("example.org/inventory/sub", selected, fault),
                    encoding="utf-8",
                )
                result = subprocess.run(
                    ["bash", str(check)],
                    check=False,
                    capture_output=True,
                    text=True,
                    env={**os.environ, "TMPDIR": str(self.root)},
                    timeout=10,
                )
                self.assert_language_result(result, fault, target.parent)

    def test_language_check_without_tomllib(self) -> None:
        names = ("TestShared", "TestOther")
        check = self.language_fixture(names)
        blocker = self.root / "blocker"
        blocker.mkdir()
        (blocker / "tomllib.py").write_text(
            'raise ImportError("tomllib unavailable")\n', encoding="utf-8"
        )
        result = subprocess.run(
            ["bash", str(check)],
            check=False,
            capture_output=True,
            text=True,
            env={**os.environ, "PYTHONPATH": str(blocker), "TMPDIR": str(self.root)},
            timeout=10,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("6 module(s) passed", result.stdout)

    def assert_language_result(
        self, result: subprocess.CompletedProcess[str], fault: str, module: Path
    ) -> None:
        self.assertEqual(
            result.returncode, int(bool(fault)), result.stdout + result.stderr
        )
        if fault:
            reason = {
                "missing shared": "missing run/pass for",
                "no terminal": "missing package pass for",
                "fail": "failed or skipped events:",
                "skip": "failed or skipped events:",
                "build-fail": "failed or skipped events:",
            }.get(fault, "invalid test event at line ")
            self.assertTrue(result.stderr.startswith(reason), result.stderr)
            self.assertEqual(
                result.stderr.splitlines()[-1],
                f"check-language: invalid package or test sequence in {module}",
            )
        else:
            self.assertIn("6 module(s) passed", result.stdout)
        self.assertFalse(list(self.root.glob("check-language.*")))
