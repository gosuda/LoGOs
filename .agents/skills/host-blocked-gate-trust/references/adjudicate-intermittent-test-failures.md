---
name: adjudicate-intermittent-test-failures
description: "Use when a test fails in one full-suite run but passes in reruns or standalone and a push/verdict depends on the attribution: run the shape-matched matrix, bind every run to its tree, classify invalid-setup attempts as NOT SCORED, and assemble an honest verdict under concurrent host load. Not for deterministic reproducers: use classify-flaky-suite-failure first."
---

# Adjudicate intermittent test failures under concurrent load

A failure that does not reproduce blocks a push. The decision needs an attribution
you can defend: the diff, the load, the setup, or unestablished. Refine the four-cell
verdict (standalone + full run, base + head) with shape matching, run attribution,
and evidence hygiene.

## Binding rules

1. Shape matching. Pool failures only when their SHAPES match. An assertion
   failure and a timeout are different shapes. "Red on both trees" holds only if
   comparable shapes appear on both. If head shows assertions and base shows
   timeouts, the verdict is UNATTRIBUTED, not pre-existing.
2. Matched pairs. Compare base and head runs made under comparable conditions:
   same crate set, same feature profiles, same runner config, sequential (no
   overlap). An overlapped or load-poisoned pair cannot supply symmetric evidence;
   it is recorded and a clean pair follows before any verdict.
3. Run-to-tree attribution. Every run's ledger entry binds to a verified tree:
   record HEAD (git rev-parse) immediately before AND after the invocation, plus
   an in-command start marker and a clean porcelain check. If HEAD drifted during
   the run, the result is not final-tree evidence; the leg reruns.
4. Invalid-setup classification. A run that fails because the setup is wrong
   (missing prebuilt binary, missing fixture, wrong feature) is logged NOT SCORED
   with the cause, never counted as a leg. Check build-order prerequisites of the
   test suite (some test packages have no Cargo edge to binaries they spawn) and
   prebuild into the SAME target dir the leg will use.
5. Interim vs final. Streamed captures are interim. The leg's verdict uses the
   job's final exit code and complete summary. If they differ, the final output
   wins and the capture is recorded as interim.
6. Load confound. Record host load (load average, concurrent cargo/nextest
   processes) at each leg's start. Timeouts under high load are load-shaped;
   they cannot carry an attribution. Never share CARGO_TARGET_DIR or TMPDIR
   between concurrent runs; a contaminated run is NOT SCORED.
7. Fresh caches per leg. Sequential legs on one worktree still get fresh
   target/TMPDIR pairs unless reuse is proven safe; stale artifacts fake results.

## Verdict assembly (after the matrix completes)

- Red shapes on both trees (matched conditions) -> pre-existing intermittent.
  The push may proceed documented.
- Red on head only, base clean -> UNATTRIBUTED, likely interaction. Push stays
  blocked; isolate the polluter (order/neighbor bisect) before proceeding.
- Red on base only -> base instability documented; combined with a head red of
  another shape the verdict stays UNATTRIBUTED unless shapes match.
- All matched legs green -> proceed only with the exact statement that no
  deterministic defect reproduced, that earlier reds remain unattributed, and
  that attribution is unestablished. Never write "pre-existing" or "flake, not
  ours" from clean reruns alone.
- Budget or host prevents the decisive leg -> hold the action that depends on
  the verdict. A held push is cheaper than a false claim in a permanent record.

## Reporting

Every leg's record: command, target/TMPDIR, HEAD before/after with timestamps,
start marker, host load, exit code, full summary counts, and the scored status
(scored | NOT SCORED with cause). The verdict paragraph states shapes, counts
per tree, load conditions, and the attribution in one of the four forms above.
