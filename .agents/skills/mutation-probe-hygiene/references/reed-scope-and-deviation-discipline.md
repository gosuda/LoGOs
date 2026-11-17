---
name: reed-scope-and-deviation-discipline
description: 'Use when a plan''s premise proves false, a candidate doesn''t match its classification, or a finding falls outside the asked scope in reed. Record the empirical result, keep a test that catches its mutation even if the plan called it a duplicate, record out-of-scope findings separately, and never silently shrink or expand scope.'
---

# Reed scope and deviation discipline

Use when a plan's premise proves false, a candidate doesn't match its classification, or a finding falls outside the asked scope.

## The empirical result wins

- A plan's per-item verdict ("duplicate", "smoke-only", "catches nothing") is a hypothesis written before the experiment. The mutation/probe is the arbiter: a "duplicate" that catches its mutation is load-bearing; record the empirical result, not the plan's label.
- Deleting zero items when the plan expected six is the CORRECT outcome when all six catch, not a shortfall, not a failure to execute.

## Keep vs delete

- Mutation caught → keep the test (load-bearing), record it.
- Mutation survived → the test is smoke-only FOR THAT MUTATION; either delete it or strengthen its assertion to pin the real contract. Strengthening is usually better than deleting coverage.
- A vacuous assertion (`length > 0`, `for_all` on empty) is a defect to fix, not a reason to delete the test: pin the literal.

## Out-of-scope findings

- A real defect the plan didn't cover (a validation gap, a missing feature) → record it as a FINDING in the ledger/proof `notes`, don't silently expand scope to fix it.
- Never silently shrink scope either: an unverifiable proof is recorded UNVERIFIABLE with the reason, not dropped.

## Recording deviations

The ledger line and proof JSON name the deviation explicitly: "plan expected six deletions; all six caught their mutation; zero deleted; two vacuous assertions strengthened instead." Future readers trust the record because it says what actually happened.
