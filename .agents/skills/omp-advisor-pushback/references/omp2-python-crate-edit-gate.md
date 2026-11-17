---
name: omp2-python-crate-edit-gate
description: 'Use when editing or reviewing `crates/py/python/omp/*.py` in the omp2 repo on the Linux host: the embedded CPython cannot run there, so dataclass and constructor edits need an AST-based machine check before commit. Not for Rust-side pyo3 code that macOS CI exercises.'
---

# omp2 Python crate edit gate (Linux host)

omp2's `crates/py` statically links CPython 3.14t whose bundle is `aarch64-apple-darwin`-only. On the Linux workstation no test can execute the embedded interpreter. The Rust pyo3 projection tests that would exercise `_registry.py` run only on macOS CI. A delegated fix once deleted `kind: str` from the `WorkerToolDefinition` dataclass while both constructors still passed `kind=`. The result was a P1 TypeError that no local gate caught and an external reviewer had to report.

## Rules

- Any edit to `crates/py/python/omp/*.py` on this host must pass a machine check before commit. Runtime proof is impossible here, and visual consistency is not evidence.

## Procedure

1. Run an AST check script with system `python3`, which can parse these files even though the embedded interpreter cannot run them. For dataclass and constructor edits, use this shape:

```python
import ast
tree = ast.parse(open(PATH).read())
# 1. Collect the dataclass's AnnAssign fields (name, has_default) in order.
# 2. Assert no default-less field follows a defaulted one (slots/frozen dataclasses hard-fail otherwise).
# 3. For every ast.Call whose func Name matches the class, assert:
#    kwargs ⊆ declared fields  AND  required fields ⊆ kwargs.
```

2. `grep` for attribute reads (`\.fieldname`) when removing or renaming a field, because `_registry.py`-style metadata paths read fields the constructors do not mention.

## Traps

- Rust side derives its own values (e.g. worker.rs derives `kind` locally from `getattr("legacy")`), so absence of a `getattr("field")` in Rust does NOT mean the field is dead on the Python side.
- Treating the AST gate as sufficient by itself: it is additive to normal review and never substitutes for the macOS CI run. State in the commit message and PR reply that the Python path is covered by macOS CI, and name the AST check performed locally.

## Verify

The AST check script reports every constructor call's kwargs within the declared fields and every required field present. The commit message names the AST check plus the macOS CI dependency.
