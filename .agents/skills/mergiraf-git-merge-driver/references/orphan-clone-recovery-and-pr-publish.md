---
name: orphan-clone-recovery-and-pr-publish
description: 'Use when recovering commits stranded on a detached HEAD in a sibling clone whose remote is the real GitHub, and publishing a divergent lane as a PR: salvage docs-only commits by cherry-pick, single files from a squash by git show, gate ungated picks, and merge divergent histories with -s ours on a feature branch.'
---

# Orphan-clone recovery and PR publish

## When
A sibling clone (not a worktree, so `git worktree list` won't show it) sits detached with commits absent from the lane, and the lane must reach GitHub as a PR.

## Procedure
1. Map before touching: `git -C <clone> remote -v`, `status --porcelain`, `branch --show-current`, `stash list`. The clone's `origin` may be real GitHub while the lane's `origin` is the clone itself: pushes to the clone move its refs but never reach GitHub.
2. Fetch the orphan tip into the lane: `git fetch origin <sha>` works because the lane's origin IS the clone. `git rev-list --oneline atomic-lane..<sha>` names the stranded range.
3. Classify each stranded commit: `git show --stat`. Docs-only commits cherry-pick cleanly. A campaign-scale squash (hundreds of files duplicating lane work) does NOT pick, because it conflicts on every shared file. Salvage its unique files individually: `git show <sha>:<path> > <path>` then commit normally (hooks fire).
4. Gate the picks: hooks do NOT run on cherry-pick. Run the full lane gate once on the final tree before pushing, or the picks ride unverified.
5. Publish divergent histories: when GitHub `main` carries the squash and the lane carries the atomic history, a normal merge conflicts everywhere. Create `feat/<name>` at the lane tip, `git merge --no-commit -s ours origin/main && git commit`, which keeps the lane's tree, preserves both histories, and makes the PR mergeable. Verify with `git merge-tree --write-tree --name-only origin/main feat/<name>` (clean tree, no CONFLICTS lines).
6. PR: same-repo when `gh repo view --json parent` is null; `gh pr create --base main --head feat/<name>`.

## Traps
- `receive.denyCurrentBranch` only guards checked-out branches; pushing to a clone whose HEAD is detached succeeds silently and moves its `main` ref out from under dirty work, so flag the footgun and never `checkout`/`reset` there yourself.
- Cherry-picking a file-modifying commit before the commit that created the file conflicts on a missing file; pick oldest-first (`<base>..<tip>` range form).
- A clean `status` in the clone can change between looks, so re-check before reporting stranded work.
