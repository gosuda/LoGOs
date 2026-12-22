#!/usr/bin/env python3
# pyright: strict
"""Package-qualified test event sequences for the dogfood readers."""

from __future__ import annotations

import json
import re
from dataclasses import dataclass
from pathlib import Path
from typing import cast

Pair = tuple[str, str]


def _object(value: object) -> dict[str, object]:
    if not isinstance(value, dict) or not all(
        isinstance(k, str) for k in cast(dict[object, object], value)
    ):
        raise TypeError("expected a JSON object with string keys")
    return cast(dict[str, object], value)


def _string(value: object) -> str:
    if not isinstance(value, str):
        raise TypeError("expected a string")
    return value


@dataclass(frozen=True)
class Events:
    started: tuple[Pair, ...]
    passed: tuple[Pair, ...]
    failures: tuple[Pair, ...]
    skips: tuple[Pair, ...]


def parse_events(text: str, top_level: tuple[Pair, ...] = ()) -> Events:
    required = set(top_level)
    packages = {package for package, _ in required}
    finished: set[str] = set()
    running: set[Pair] = set()
    completed: set[Pair] = set()
    started: list[Pair] = []
    passed: list[Pair] = []
    failures: list[Pair] = []
    skips: list[Pair] = []
    actions = {"run", "pause", "cont", "pass", "bench", "fail", "output", "skip"}
    for line_number, line in enumerate(text.split("\n"), 1):
        if not line.strip():
            continue
        try:
            event = _object(cast(object, json.loads(line)))
            action = _string(event.get("Action"))
            if action in ("build-output", "build-fail"):
                package = _string(event.get("ImportPath"))
                if "Test" in event:
                    raise ValueError("build events must not carry a test name")
                if action == "build-fail":
                    failures.append((package, ""))
                else:
                    _string(event.get("Output"))
                continue
            package = _string(event.get("Package"))
            if not package:
                raise ValueError("test events require a nonempty package")
            if required:
                if package not in packages:
                    raise ValueError(f"unexpected package {package}")
                if package in finished and action not in ("output", "fail", "skip"):
                    raise ValueError(f"{action} after package pass for {package}")
            if "Test" not in event:
                if action not in {"start", "output", "pass", "fail", "skip"}:
                    raise ValueError("unknown action or missing test name")
                if action == "fail":
                    failures.append((package, ""))
                elif required and action == "skip":
                    skips.append((package, ""))
                elif required and action == "pass":
                    finished.add(package)
                continue
            name = _string(event["Test"])
            if not name or action not in actions:
                raise ValueError(
                    "test events require package, test name and a known action"
                )
            pair = (package, name)
            if required and action in ("run", "pass"):
                parent = (package, name.partition("/")[0])
                if parent not in required or (parent != pair and parent not in running):
                    raise ValueError(f"unexpected test {pair}")
                if action == "run":
                    if pair in running or pair in completed:
                        raise ValueError(f"duplicate run for {pair}")
                    running.add(pair)
                else:
                    if pair not in running:
                        raise ValueError(f"pass without an active run for {pair}")
                    running.remove(pair)
                    completed.add(pair)
            if action == "run":
                started.append(pair)
            elif action == "pass":
                passed.append(pair)
            elif action == "fail":
                failures.append(pair)
            elif action == "skip":
                skips.append(pair)
        except (TypeError, ValueError) as exc:
            raise ValueError(
                f"invalid test event at line {line_number}: {exc}"
            ) from exc
    if required and not failures and not skips:
        if running or required - completed:
            raise ValueError(
                f"missing run/pass for {sorted(running | (required - completed))}"
            )
        if packages != finished:
            raise ValueError(f"missing package pass for {sorted(packages - finished)}")
    return Events(
        tuple(sorted(started)),
        tuple(sorted(passed)),
        tuple(sorted(failures)),
        tuple(sorted(skips)),
    )


def check_language(module: Path, output: Path, sources: list[Path]) -> None:
    directive = re.search(
        r"(?m)^module[ \t]+(\S+)", (module / "go.mod").read_text(encoding="utf-8")
    )
    if directive is None:
        raise ValueError(f"missing module directive in {module}")
    prefix = directive.group(1).strip('"`')
    declaration = re.compile(
        r"^func (Test[A-Za-z0-9_]+)\([A-Za-z_][A-Za-z0-9_]*[ \t]+\*testing\.T[ \t]*\)",
        re.MULTILINE,
    )
    tests: list[Pair] = []
    for source in sources:
        package = "/".join((prefix, *source.parent.relative_to(module).parts))
        for name in declaration.findall(source.read_text(encoding="utf-8")):
            tests.append((package, name))
    if not tests or len(set(tests)) != len(tests):
        raise ValueError(f"missing or duplicate standard test declarations in {module}")
    events = parse_events(output.read_text(encoding="utf-8"), tuple(tests))
    if events.failures or events.skips:
        raise ValueError(f"failed or skipped events: {events.failures}, {events.skips}")
