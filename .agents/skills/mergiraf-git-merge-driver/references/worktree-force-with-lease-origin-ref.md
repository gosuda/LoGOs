---
name: worktree-force-with-lease-origin-ref
description: 'Use when `git push --force-with-lease` from a git worktree is rejected as stale info because `origin/<branch>` was never fetched in that worktree: fetch the fork tip into the worktree and lease against that ref. Not for an actual out-of-date remote that a plain fetch-and-rebase should resolve.'
---

# Force-with-lease from a worktree

A worktree often has no `origin/<branch>` ref. Bare `--force-with-lease` then compares against nothing and Git reports `stale info` even when the remote tip is exactly the old local tip.

## Procedure

1. Detect the rejection:
   ```
   ! [rejected] HEAD -> <branch> (stale info)
   ```
   `git rev-parse origin/<branch>` fails or the ref is missing in that worktree.
2. Fetch the fork tip into the worktree, then lease against that ref and push by URL:
   ```bash
   git fetch <fork-url> refs/heads/<branch>:refs/remotes/origin/<branch>
   git rev-parse HEAD origin/<branch>
   git push --force-with-lease=<branch>:origin/<branch> \
     <fork-url> HEAD:refs/heads/<branch>
   git ls-remote --heads <fork-url> <branch>
   ```
3. Push the fetched lease. The lease object must be the fetched `origin/<branch>` SHA, not an assumed local name.

## Rules

- Do not drop `--force-with-lease` for `--force`.
- Do not push protected `main`.

## Traps

- `stale info` on an up-to-date remote: the worktree lacks `origin/<branch>`, so fetch the ref into the worktree first.
- Leasing against an assumed name: the lease needs the fetched ref, or the push rejects again.

## Verify

`git rev-parse origin/<branch>` resolves in the worktree and equals the remote tip from `git ls-remote --heads <fork-url> <branch>` after the push.

## Related

- Changelog bullets nested under a newly released section after a clean rebase: `rebase-branches-onto-released-upstream`. Verify with `git show HEAD:<changelog>`, not the worktree file.
