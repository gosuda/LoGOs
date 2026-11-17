---
name: reed-worktree-lifecycle
description: 'Use when managing reed''s .outline/worktree/* checkouts: identify stale merged branches vs live work, harvest a dead worker''s staged diff, and clean up worktrees whose commits are already in main. Covers the merge-base check and the false-deletion trap.'
---

# Reed worktree lifecycle

Use when working in or cleaning up reed's `.outline/worktree/<name>` checkouts.

## Identify live vs stale

```sh
git worktree list
cd <worktree> && git merge-base HEAD main | xargs git log --oneline -1
git log --oneline main..HEAD   # commits this branch has that main lacks
git status --short             # staged (M /A ) vs unstaged ( M) vs untracked
```

- `main..HEAD` empty AND clean tree → fully merged, stale; safe to remove.
- `main..HEAD` non-empty but every commit's subject already in `git log main` → the worker committed to its branch and the parent cherry-picked/merged; the branch is redundant but the SHAs differ. Confirm by `git show <sha> --stat` matching a main commit's content.
- Staged changes with no commit → uncommitted work product; harvest before removing (reed-delegated-work-harvest).

## The stale-base trap

A worktree branched before recent commits will show files as "deleted" in `git diff main` that were only ADDED to main after the base (e.g. test_terminal.ml). That's base drift, not the worker's deletion: exclude those files when harvesting, and never merge the worktree branch wholesale.

## Cleanup

```sh
git worktree remove <path>        # clean, merged
git worktree remove --force <path> # has uncommitted work you already harvested
git branch -D <branch>            # the redundant branch ref
```

Only `--force` after confirming the staged work is harvested or genuinely abandoned; `git status` is the evidence.

## Naming

Workers get `.outline/worktree/<task-name>`; the parent repo stays on `main`. Never let two writers commit to the same checkout's index.
