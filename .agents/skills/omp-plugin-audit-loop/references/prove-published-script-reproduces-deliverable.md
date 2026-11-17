---
name: prove-published-script-reproduces-deliverable
description: 'Use when a script that produced a deliverable is published into the tracked tree after a run-local scratch copy did the actual work, or when a scratch and tracked copy of the same script may have diverged. Proves the tracked copy by byte-identical reproduction into a sibling directory. Not for verifying a test fix bites. Use prove-test-fix-not-just-green.'
---

# Prove a published script reproduces the deliverable

A run-local scratch copy does the work under the output directory. The cleaned-up copy
lands in the tracked tree. The tracked copy has never executed. Publishing it proves
nothing, and the two copies drift silently.

## When this fires

- A script under a run or output directory was copied into `scripts/`, `bin/`, or `tools/`.
- A commit body is about to claim the published script works.
- A field name, constant, or path shape changed in one copy.

## Why a help pass is not the proof

`--help` exercises argument parsing. It does not load the plan, derive targets, run the
assembly path, or write the report. A clean parse says nothing about the work.

## Procedure

1. Check the copies for drift first. Diff them, normalizing only the repo-root depth
   line if the copies sit at different depths:

   ```
   diff <(sed 's/parents\[3\]/parents[N]/' <scratch>) <(sed 's/parents\[1\]/parents[N]/' <tracked>)
   ```

   A nonempty diff means the deliverable was produced by code that is not what you shipped.

2. Run the tracked copy into a sibling output directory, never the delivery directory.
   Many such scripts clear their output root before the first write, so pointing them at a
   delivery destroys it, and a mid-run failure leaves no rollback.

3. Hash-compare every artifact against the delivered files. Equality proves the tracked
   copy performs the work and that assembly is deterministic.

4. Delete the sibling directory in the same step as the comparison. A second
   byte-identical artifact beside the deliverable is extra surface that exact-tree staging
   and publishers do not expect.

5. Only after equality holds, re-run in place if the run must be repeated (for example
   to regenerate a report). The proof is what makes the in-place run safe.

## What the run surfaces beyond the pass

The reproduction run produces the real side artifacts, so it finds defects a smoke test
cannot. Watch for a report that writes absolute output paths: the hashes stay correct
while the paths dangle after the report moves, and the report keeps looking sound.

Fix the emitter and regenerate. Never hand-edit a generated report: an edited report is no
longer the output of the script that claims to have produced it, so it stops being evidence.

## Reporting

State the artifact count and that both hashes matched, per artifact class. If the tracked
copy has not run, say the durability claim is unverified rather than implying it passed.
