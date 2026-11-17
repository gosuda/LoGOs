---
name: restore-parked-wip-after-rebase
description: 'Use when unstaged WIP was stashed to rebase or force-push a published PR branch and must be restored afterward: verify the changelog hunk landed correctly, move WIP off the published head branch, and prove the rebase with merge-tree plus ancestry checks. Not for changelog nesting introduced by the rebase itself. Use rebase-branches-onto-released-upstream.'
---

# Restore parked WIP after rebasing a published branch

Parking WIP with `git stash` to rebase a published PR branch is routine, and restoring it is where the damage happens. Three failure modes are silent: a stash apply that misnames hunks after the rebase moved anchors, and WIP sitting on the published head branch. A `cd` in a loop body also silently does nothing.

## Procedure

1. Verify after the restore, not only after the rebase. A stash diff carries the pre-rebase line offsets. After the rebase inserts a released section at the top of a CHANGELOG, git fuzzy-matches the stashed hunk to the old anchor. It drops the bullets inside the released block and duplicates any bullet the rebased commit already contains. `git stash apply` reports `Auto-merging <changelog>` and exits 0 with no conflict, no marker, and no unmerged path:
   ```python
   import subprocess
   ours = open(f"{cwd}/<pkg>/CHANGELOG.md").read().splitlines()
   up = subprocess.check_output(["git","show","upstream/main:<pkg>/CHANGELOG.md"], cwd=cwd).decode().splitlines()
   def blk(ls, a, b):
       i = next(k for k,l in enumerate(ls) if l.startswith(a))
       j = next(k for k,l in enumerate(ls) if l.startswith(b))
       return [x for x in ls[i:j] if x.strip()]
   print("released block identical:", blk(ours,"## [<new>]","## [<prev>]") == blk(up,"## [<new>]","## [<prev>]"))
   print("headers:", *[sum(l.startswith(h) for l in ours) for h in ("## [Unreleased]","## [<new>]","## [<prev>]")])
   ```
   Expect the block comparison `True` and each header count 1. On failure, `git checkout HEAD -- <changelog>` and hand-place only the genuinely new bullets under `[Unreleased]`, then confirm the worktree-vs-HEAD diff is exactly those lines.
2. Use `apply`, never `pop`, so the entry survives a bad restore and the restore can be redone. Do not `git stash drop` on reflex, because it is not git-revertible. Keep the entry and state plainly that its changelog hunk is known-bad, so a future re-apply takes code only. Drop only when the user asks.
3. Move restored WIP off the published head branch. A worktree checked out at the PR branch is the branch GitHub publishes the PR from. Unstaged WIP restored there is one `git commit -a` or `git add -A` away from landing unpublished work in the PR:
   ```bash
   git -C <worktree> switch -c wip/<slug>
   ```
   That carries the uncommitted changes while the PR branch tip does not move. Confirm both:
   ```bash
   git -C <worktree> rev-parse HEAD wip/<slug> <published-branch>
   git ls-remote --heads <fork-url> <published-branch>
   ```
4. Always `git -C <path>`, never `cd` in a loop. In this harness, `cd` in a `for` body fails with `error: command not found: __zsh_like_cd`, the loop never leaves the starting directory, and every iteration reports the same checkout. The tell is two branches printing one identical HEAD, or a rebased branch reading `behind > 0`.
5. Prove the rebase with evidence, not a weak count. Counting conflict markers out of the three-argument `git merge-tree` is weak, so use the exit code and the ancestry assertion:
   ```bash
   git -C <repo> merge-tree --write-tree --name-only upstream/main <tip>   # exit 0 + empty conflict section
   git -C <repo> merge-base --is-ancestor upstream/main <tip>              # rebased onto CURRENT upstream
   ```
   The ancestor check matters independently, because a rebase onto a stale upstream still leaves the released-section trap.

## Traps

- `git stash apply` exits 0 on a damaged restore: the hunk drifted to the released section, so verify the block content and header counts afterward.
- WIP restored on the published head branch: one careless commit lands unpublished work in the PR, so `git switch -c wip/<slug>` first.
- Loop body `cd` silently fails: use `git -C <path>` for every per-path git call.

## Verify

The changelog block comparison prints `True` with header counts 1 1 1, and `git ls-remote --heads <fork-url> <published-branch>` still shows the pre-WIP tip. `git merge-tree --write-tree` exits 0 with an empty conflict section, and `git merge-base --is-ancestor upstream/main <tip>` succeeds.
