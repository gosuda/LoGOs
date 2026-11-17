---
name: git-submodule-worktree-local-fetch
description: 'Use when a git worktree submodule update fails with `did not contain <sha>` or `not our ref` because the needed commit exists only locally in `.git/modules`: fetch the branch from the shared modules dir or plain-clone it. Not for upstream submodule URL configuration.'
---

# Satisfy a linked worktree submodule update from local modules

Inside a linked worktree, `git submodule update --init` clones or fetches from the submodule remote URL, not from the superproject's `.git/modules` store. Local-only commits, such as an in-progress integration branch in `.git/modules/<name>`, fail with `Fetched in submodule path 'X', but it did not contain <sha>` or `not our ref` when a direct SHA fetch is refused by uploadpack.

## Procedure

1. If `submodule update --init` created the checkout at the wrong or old commit, fetch the branch, not the SHA, from the shared modules dir, then detach:
   ```
   cd <worktree>/<submodule>
   git fetch /path/to/superproject/.git/modules/<name> <branch>
   git checkout --detach <sha>
   ```
2. If `submodule update --init` refuses entirely with `Failed to clone ... a second time`, bypass it with a plain clone:
   ```
   cd <worktree>
   rm -rf <submodule>
   git clone -q --no-checkout /path/to/superproject/.git/modules/<name> <submodule>
   git -C <submodule> checkout --detach <sha>
   ```
   The superproject compares the gitlink against the checkout HEAD, so builds and `git status` behave correctly either way.

## Rules

- Setting `git config submodule.<name>.url <modules-dir>` alone is not enough. Fetching a bare SHA still hits `not our ref`, so always fetch a branch ref.
- Workers in such worktrees must not `git add <submodule>` unless the gitlink bump is intended, because plain-clone checkouts can show as `?? <submodule>/` and invite accidental commits.
- Remove these worktrees with `git worktree remove --force`, since plain clones are not registered submodule checkouts.

## Verify

`git -C <worktree>/<submodule> rev-parse HEAD` equals the pinned `<sha>`, and the superproject's `git status` shows a clean tree with the expected gitlink.
