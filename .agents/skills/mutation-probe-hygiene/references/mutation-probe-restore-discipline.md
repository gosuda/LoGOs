---
name: mutation-probe-restore-discipline
description: 'Use when running mutation probes (neuter-verify-restore) on files that carry uncommitted work: git checkout -- reverts to HEAD, not to the pre-probe state, so it silently destroys uncommitted changes. Record md5 before probing and restore by re-applying to the recorded md5, or commit first and probe second.'
---

# Mutation-probe restore discipline

## The trap

`git checkout -- <file>` restores HEAD, not the pre-probe state. When the target file carries uncommitted work (a just-applied seam, a fix not yet committed), the "restore" step silently deletes that work. Symptom: gate goes EXIT:1 with 0 tests because a test file still references the reverted symbol.

## Rule

`git checkout --` is a valid probe-restore **only when the pre-probe state is HEAD**. Otherwise:

1. Record `md5sum <file>` BEFORE applying the probe neuter.
2. Probe, observe RED, then restore by re-applying the pre-probe content (saved copy or edit script) and verify `md5sum` matches the recorded value exactly.
3. Safer still: commit the work first, probe second; then `git checkout --` is correct.

Note: `ocamlformat --inplace` after re-applying may legitimately change the md5; in that case verify by `git diff` emptiness against the intended state or by gate result, not by md5 alone.

## Companion rule: green proves nothing about shape

For correctness fixes where the defect cannot manifest on the test scheduler (e.g., a TOCTOU on a cooperative fiber scheduler), a green gate verifies nothing. Eyeball the final shape before committing: the fix must execute on the right thread, bound to the right value, at the right point, then commit fix and caveat together.
