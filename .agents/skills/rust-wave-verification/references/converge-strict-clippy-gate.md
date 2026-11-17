---
name: converge-strict-clippy-gate
description: "Converge a repo's strict clippy gate when each fix unmasks the next crate's lints; covers the exact-gate loop, sccache bypass, expect versus allow, and paired cfg-gated imports."
---

# Converge a strict clippy gate

Use when a `-D warnings` clippy gate fails inside a Rust workspace, or when a lint fix exposes new errors in another crate.

## Run the repo gate, not an ad-hoc set

The gate is usually a script that pins features and exclusions, for example:

```
./scripts/ci-pr.sh clippy
```

Read that script before running anything. It may enable a feature the workspace row needs, and exclude crates that the per-crate rows build separately. A hand-written `cargo clippy --workspace --all-targets -- -D warnings` can both miss real errors and report errors that CI never compiles.

If the workstation compiler cache is broken, bypass it:

```
RUSTC_WRAPPER= ./scripts/ci-pr.sh clippy > /tmp/clippy-gate.log 2>&1
```

Symptom of a broken cache: `sccache: caused by: error reading compile response from server`, with no Rust diagnostic anywhere.

## Expect unmasking, not one pass

Clippy stops a crate at its first failing diagnostic, and cargo skips every dependent crate. One fix therefore reveals the next crate's debt. Loop:

1. Run the gate, capture to a new log path each time.
2. Enumerate failures: `grep -nE '^error|^warning' /tmp/clippy-gate.log`.
3. Fix every finding in the log, not only the first.
4. Re-run the whole gate. Repeat until every profile prints `ok`.

Never claim green from a partial run. A profile that reports `Finished` without a following `ok:` line proves nothing.

## Pair imports with their cfg guard

A type used only inside a `#[cfg(...)]` function must carry the identical guard. When the function is gated `#[cfg(any(test, feature = "test-seam"))]`, an import gated `#[cfg(test)]` yields `E0433: cannot use of undeclared type` in the default build, while an ungated import yields an `unused_imports` warning in the production check.

Copy the guard from the call site, not from a neighbouring import.

## Choose expect, allow, or removal

- `#[expect(lint)]` fails the build when the lint does not fire, so use it only where the lint always fires in every profile that compiles that code.
- Use `#[allow(lint)]` when line counts, or the code path itself, vary by feature set.
- Delete the item when no target references it.
- Move an item under `#[cfg(test)]` when only tests call it. Preserve its tests; they are the contract.
- Prefer a narrow item attribute over a module attribute. A module attribute hides unrelated debt.

## Fix idioms without changing behavior

- Replace `% n == 0` with `n.is_multiple_of(m)` but keep statement order, because poll and increment ordering can change cancellation latency.
- Collapse `map(..).unwrap_or(a)` to `map_or(a, ..)`.
- Merge identical match arms only when their bodies are truly equal; keep arms that pass a different context value.
- Factor repeated nested result types into one alias at the module boundary instead of adding `#[allow(clippy::type_complexity)]`.
- Replace a silent `as` narrowing with `try_from` plus `unwrap_or` or a real error.
- Remove the redundant `Clone` only after confirming the value is not used later in the scope.

## Finish

Run the formatter check, then the gate, then the test lanes that CI runs. Record each lane's own log; do not chain them into one command whose failure point is ambiguous.
