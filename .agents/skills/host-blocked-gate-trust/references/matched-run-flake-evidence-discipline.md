---
name: matched-run-flake-evidence-discipline
description: "Use when a test fails in one run and flake-vs-interaction attribution gates a push (restack/reconcile lanes, review-fix landings): the matched-pair verdict matrix, the interim-capture and invalid-setup traps, per-leg cache isolation, and the claim-wording bounds."
---

# Matched-run flake evidence discipline

When one full-suite run fails a test and the attribution (pre-existing flake vs diff-introduced interaction) gates a push, the evidence must satisfy this protocol. Partial programs produce interim captures that lie.

## Procedure

1. Reproduce standalone on BOTH trees with a raised slow-timeout first. Record tree SHAs, not branch names.
2. Pre-build every test prerequisite into the leg's own target dir before the test command (e.g. e2e suites need `cargo build --locked -p bitcoin-rs --bin bitcoin-rs` first: e2e/src/node.rs documents there is no Cargo edge to the binary; a missing binary produces instant mass failures that are an invalid setup attempt, NOT a scored leg). Log such attempts `NOT SCORED` with the cause.
3. Run matched pairs STRICTLY SEQUENTIAL: base leg, settle, head leg, settle; then a second pair. One CARGO_TARGET_DIR/TMPDIR pair per leg, never shared between concurrent runs (shared caches corrupt artifacts and skew timing evidence). Record host load average at each leg start; concurrent sibling builds are a named confound for any timeout-shaped failure.
4. Score ONLY final job output — the completion notice's terminal summary with exit code and full counts. A streamed/partial capture ("output through N/M") is interim and is logged as interim even if it looks complete; when final and interim disagree, final wins and the interim record notes the correction. Repeated self-reports have contradicted each other on exactly this seam.
5. Bind each run to its tree: print/verify the tree SHA immediately before the run and re-verify after; drift makes the leg non-final-tree evidence and it reruns.

## Verdict cells (apply to the matched pair; earlier runs are context)

- (A) red on both trees across matched runs: pre-existing intermittent; push may proceed documented.
- (B) head red + base green: interaction suspected; push BLOCKED; isolate the polluter.
- (C) base red + head green: shapes differ across the program (e.g. head assertion vs base timeout); intermittent on both; push may proceed documented with the shape note.
- (D) both green: push may proceed only with the exact statement "no deterministic defect reproduced; one non-reproduced head assertion (run 1) and one load-confounded base timeout pair (pair-1) across the full run program; attribution unestablished" — adapted to the actual program, never "pre-existing", never "flake, not ours".
- Budget/host prevents the pair: HOLD the push; it waits for the next session rather than shipping an unverifiable attribution.

## Claim-wording bounds

- "local merge-tree clean at the tested base/head SHAs (RC=0, zero conflict entries)" is one measurement. Never "the branch is mergeable-clean". Report GitHub's mergeable flag and the local measurement as separate facts; stale flags are common and recompute-trigger commits may not clear them.
- A failure that does not reproduce is "non-reproduced", not "pre-existing". Pre-existing requires the same failure on the base tree.
- Different failure shapes (assertion vs timeout) never pool into one class.

## Related traps

- Interleaved pushes from a concurrent writer can rebuild the branch mid-program: a lease check at push time is the backstop; on divergence, reconcile (classify-first, runtime-equivalence before any lane drop) and re-run affected legs on the assembled tree.
- A test adjacent to the diff (e.g. storage-footprint beside an allocator change) keeps the interaction suspicion alive even when the mechanism probe says the change is allocation-only; the matrix, not the probe, closes it.
