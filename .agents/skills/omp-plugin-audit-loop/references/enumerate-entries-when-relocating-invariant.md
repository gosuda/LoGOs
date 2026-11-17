---
name: enumerate-entries-when-relocating-invariant
description: 'Use when moving a guard, lock, flag, or invariant''s enforcement point out of a shared function to a call site, or reviewing such a move. Enumerate every entry that relied on the old site before calling the move safe.'
---

# Enumerate entries when relocating an invariant

Moving an invariant's enforcement point out of a shared function to a call site silently un-covers every other entry that relied on the old site. The move looks identical at the site you touched; the hole is at the sites you didn't.

## Procedure

1. Before committing the move, list every path that reaches the protected region without passing the new enforcement point: other fork sites, resume/replay entries, retry loops, test-only entries, callbacks.
2. For each, decide: does it need the invariant re-established locally, or is it legitimately exempt? Write the decision down per entry.
3. Pin the newly-covered entries with a test that exercises the entry directly; the old site's test cannot see the hole.

## Worked example (reed lane)

`busy <- true` moved out of `run_turn` to the ACP dispatch site. `start_resume` forks `run_turn` immediately on resume: a prompt arriving mid-resume passed the guard and forked a second turn. Fix: birth the resumed session `busy = true`; `session/load` (no turn forked) stays `busy = false`. Test: seed a journal at `Awaiting_model`, resume behind a never-replying listener, assert `-32000` on the concurrent prompt.

## Adjacent trap

When probing such a fix by neutering a flag with `s.replace`, anchor the pattern on surrounding context: a bare `busy = true` literal matched two sites (`session/load` and `start_resume`) and flipped both. Diff the result against HEAD before gating.
