---
name: shared-index-worker-commit-race
description: 'Use when delegating implementation steps to subagents that commit to the same git index or branch as the parent: serialize commits to one writer, watch for a worker amend racing the parent landing, and recover staged work from the polluted commit after a soft reset. Covers the reed hub coordination and dead-worker harvest mode.'
---

# Shared-index worker commit race

## The failure shape
A worker delegated "commit each step atomically" shares the parent's index and branch. Two writers racing produce:
- `git commit --amend` meant for the worker's own commit landing on the parent's newer tip → one polluted commit mixing both concerns (observed: parent's doc commit + worker's staged test files + a stray format fix became a single `f4195dc`).
- The worker's pre-commit stash/pop three-way-merging stale file versions into the worktree, duplicating doc comments on disk while HEAD stays clean.
- A `reset --hard` by either side wiping the other's staged-but-uncommitted work.

## Prevention
- One writer commits at a time. Either the parent commits everything after workers return file edits, or exactly one worker owns the index, never both.
- Tell the worker explicitly: stage by explicit pathspec, never `git add -A` / `commit -a`; never `--amend` (the tip may have moved); never `reset --hard`.
- Keep your own uncommitted files out of the worker's blast radius: name them in the assignment ("lib/texts.ml is mine, do not stage it").

## Detection
- `git log --oneline` shows your commit subject under a new SHA, or a commit whose `--stat` lists files from two concerns.
- `git reflog` shows `commit (amend)` you didn't run.
- `git status` suddenly clean after you staged work = someone reset.

## Recovery (proven)
1. `git show <polluted-sha> --stat` to confirm the mix; the work is safe in that commit's tree.
2. `git reset --soft <last-good-sha>` keeps the index and worktree.
3. If staged work vanished: `git checkout <polluted-sha> -- <paths>` restores it into the index.
4. Recommit in atomic pieces with explicit pathspecs: `git commit -m "..." -- <paths>`.
5. Verify each commit's `--stat` is single-concern before moving on.

## Mode: reed hub coordination

- Coordinate the worker through `hub jobs` / `hub send` / `hub cancel`: tell the worker via `hub send` which of its staged files are yours, so it never sweeps them.
- Harvest a dead worker's staged worktree diff with `git diff HEAD --no-ext-diff > patch` then `git apply --3way patch` in the parent: the repo's difft external-diff config produces non-unified output that `git apply` rejects. `--3way` still applies a patch generated against a stale base.
- The prek pre-commit hook's stash/pop three-way-merge trap: when the stash recorded stale file versions and HEAD moved, the pop merges them into the worktree — duplicated doc comments that exist ONLY in the worktree, not the commit. Verify with `git show HEAD:file | grep -c "doc phrase"` before believing a "duplicated comment" report.

## Related
- Stalled/zombie worker holding the index: `hub jobs`, check for real output (`git status`, file mtimes), then `hub cancel`: a worker with zero writes after 15+ min is dead weight, not a writer to coordinate with.
