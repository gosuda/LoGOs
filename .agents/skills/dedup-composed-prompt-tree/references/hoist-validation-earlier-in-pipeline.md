---
name: hoist-validation-earlier-in-pipeline
description: 'Use when hoisting a validation from a later pipeline stage such as a renderer, publisher, or writer into an earlier generation or ingestion stage. The hoist mirrors the late stage guard conditions, not only its checks.'
---

# Hoist a validation earlier in the pipeline

A later stage rarely runs its checks unconditionally. An early validator built from the late stage's own functions still drifts when it copies the checks and not the guard conditions. The wrong gate rejects legal artifacts, and the symptom is a wave of unrelated test failures whose fixtures were legal all along.

## Procedure

1. Read the call site, not just the function. Find where the late stage invokes each check and write down the guard above it. Typical shapes: `if not dry_run and full_render:`, `if brief is not None:`, `if mode == "strict":`. These guards are part of the contract.
2. Write the condition table before any code.

   | check | late-stage condition | reachable at the early stage? |
   |---|---|---|

   A row with no answer yet is a check that cannot be hoisted yet. `dry_run` and whether the run is partial are usually known early. Which units the renderer selected usually is not.
3. Preserve check order. If the late stage reports a structural violation before a quality violation, callers and tests key on the structural message. Reordering changes which error a user sees for the same input.
4. Re-raise, never restate. On exhaustion or failure, raise the original exception object. Wrapping it in a summary string breaks every `assert str(exc) == ...` and hides which gate refused. Attach retry history with `exc.add_note(...)` on Python 3.11 and later, which leaves `str(exc)` untouched.
5. Run the full suite before believing the hoist works. Existing tests encode the old layering. Classify each failure:
   - Fixture was always illegal and passed only because the check ran later: the fixture is the bug.
   - Fixture is legal under the late stage's conditions and the new gate is stricter: the gate is the bug.

   Getting this backwards means weakening real tests to accommodate a wrong gate.

## When to cut instead

- Cut the hoist when mirroring the conditions requires plumbing state the early stage does not have: selection sets, output paths, render mode. That change has its own review, so cut the hoist, say so, and leave the late-stage gate alone.
- A half-mirrored safety gate is worse than no gate: it fails on valid input, so it gets disabled, and then nothing checks.

## Verify

- Every hoisted check's guard condition is reproduced, or the check was left behind.
- Check order matches the late stage.
- The original exception is re-raised, not rewrapped.
- The full suite ran, and each failure is classified as bad fixture or bad gate, none silently relaxed.
