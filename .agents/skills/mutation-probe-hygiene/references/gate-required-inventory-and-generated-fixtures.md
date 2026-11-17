---
name: gate-required-inventory-and-generated-fixtures
description: 'Use when building a checker over a corpus, fixture set, or manifest-driven suite, or when a green gate coexists with missing deliverables. Asserts the required inventory rather than manifest self-consistency, and generates expected files by execution instead of authoring them.'
---

# Required-inventory gates and generated fixtures

Two defects recur in checkers over a corpus, fixture set, or manifest-driven suite. Both produce a green gate over an incomplete or fictional deliverable.

## Defect 1: the manifest is treated as the contract

A checker that compares the manifest against the tree proves only that the two agree. A manifest listing 20 of 39 required programs passes, and the run reads as a covered subset.

Encode the settled inventory as a constant in the checker:

```python
REQUIRED_PROGRAMS: dict[str, int] = {"core": 21, "lazy": 4, "amb": 4}
REQUIRED_NAMES: frozenset[str] = frozenset({"core/metacircular.scm"})
```

Report each shortfall by name, so the gate states the remaining work:

```
core: 20 of 21 programs present
lazy: 0 of 4 programs present
core/metacircular.scm: required program absent
```

Rules:
- NEVER add a flag that disables the inventory check. A gate with an off switch is the same defect wearing a new name, and CI will use the switch.
- Tests that need a smaller fixture monkeypatch the inventory constants; production stays strict.
- Pin the contract with a test asserting the totals and any required names, so a later edit cannot quietly shrink it.

## Defect 2: expected files were authored, not executed

An expected file nobody ran states nothing about the system. Hand-written fixtures encode what the author believed the output would be.

- Generate every expected file by executing the program and capturing real output.
- When the host tool's own output does not match the specified format, write a **runner** that implements the spec and generate through it. Do not hand-edit the difference; the mismatch is the thing being specified.
- Probe the runner against the hardest shapes before generating at scale: closures and mutation, deep recursion, escaping, error paths that stop execution, and any value that prints nothing.
- Give the generation command to anyone authoring fixtures, and forbid editing output beyond fixed header lines. A disagreement between the run and the reference is a finding to report, not a file to edit.

## Prove the gate bites

A passing gate is not evidence. Mutate, and confirm each mutation is caught:

| Mutation | Must produce |
|---|---|
| alter one expected file | `output differs from <file>` |
| add a file absent from the manifest | `on disk but not in the manifest` |
| list a row with no file | `in the manifest but not on disk` |
| shorten the manifest | the per-capability shortfall lines |

Restore afterwards and confirm the gate returns to green with the same counts.

## Wire it into the aggregate gate

Put the check inside `check`/`test`, not beside it. A gate nobody runs is not a gate. When the deliverable is incomplete, the aggregate gate SHOULD fail and name the cause; a missing component that is skipped rather than failed makes an incomplete repository read as passing.
