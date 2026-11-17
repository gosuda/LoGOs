---
name: reed-verification-honesty
description: 'Use when reporting verification honestly in reed: record the mechanism not just the outcome, mark unverifiable proofs explicitly, never claim all-green from a scoped run, and record plan-premise failures as findings rather than forcing the expected result.'
---

# Reed verification honesty

Use when recording or reporting verification results in reed: ledger lines, proof JSONs, commit messages, or a done claim.

## Record the mechanism, not just the outcome

- "All six caught their mutation" is a claim; the evidence is WHICH assertion killed WHICH mutation. Record per-candidate: the mutation applied, the failing assertion, the verdict.
- A test that "passes" can pass vacuously: name the assertion that actually pins the behavior (`frame > 0`, not `escape_free`; `contains "rd login"`, not `error > 0`).

## Unverifiable is a verdict, not a failure

- A proof needing a real API key, a real terminal feature, or a live service the host lacks → record `UNVERIFIABLE` with the reason. Never fake it, never silently drop it, never substitute an easier check and call it the same thing.
- Example: the approval-dialog PTY proof needs a real OPENAI_API_KEY; when absent it is unverifiable, and that is stated.

## Never claim all-green from a scoped run

- `./_build/default/test/test_rd.exe test <suite>` is a scoped check for iteration. The gate is the full `dune runtest --root . --force`. A done claim needs the full run's count (e.g. "319 tests, 0 failures").

## Plan-premise failures are findings

- When the plan's premise proves false ("these tests catch nothing" but all catch their mutation), record the empirical result. Deleting zero tests when the plan expected six is the correct outcome, not a shortfall.
- Separate discoveries (a validation gap, a feature gap) are recorded as findings, not folded into the task's verdict, not silently fixed out of scope.

## The ledger line names the evidence

```json
{"id": "W5", "description": "...mutation-proven purge: all six caught, zero deletions; vacuous assertions pinned to literals (sha). NO_COLOR wired upstream, not a gap. Gate 319 green.", "phase": "Wire"}
```

Commit SHAs, gate result, honest deviations go in the description, every time.
