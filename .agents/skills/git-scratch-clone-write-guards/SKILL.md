---
name: git-scratch-clone-write-guards
description: "Use when subagents run git writes (am, cherry-pick, reset, commit) in scratch clones or worktrees nested inside a main repo, or save WIP patches before aborting a pick."
---

# Git write guards for scratch clones and worktrees

Failures seen in practice, and the guard for each.

## 1. A killed `git worktree add` leaves a plain directory

If `git worktree add <path>` is killed (timeout) after it created the directory but before it registered the worktree, `<path>` has no `.git`. A later `git -C <path> am ...` walks up to the parent repo and commits onto the MAIN checkout.

Guard before every git write in a scratch tree:

```bash
test "$(git -C "$dir" rev-parse --show-toplevel)" = "$dir" || exit 1
```

Prefer `git clone --no-checkout <src> <dst>` and `git -C <dst> checkout --detach <sha>` over `git worktree add` for long-lived scratch trees. A clone cannot fall through to the parent.

## 2. `diff.external` (difftastic) breaks saved patches

With a global `diff.external=difft`, `git diff > wip.patch` writes difftastic output that `git apply` cannot read. Always save WIP with:

```bash
git diff --no-ext-diff --binary > wip.patch     # unstaged
git diff --no-ext-diff --binary --cached > wip-staged.patch
```

Do this BEFORE `git reset --merge`, `git cherry-pick --abort` or `git rebase --abort`. The resolutions are lost otherwise.

## 3. `rebase --update-refs` moves other branches

Rebasing with update-refs on moves every branch that points into the rebased range. Note the branch heads first (`git branch -v`) and restore them with `git branch -f` if they should not move.

## 4. One writer per tree

Two agents in one worktree undo each other's picks and capture each other's edits into commits. Give each tree exactly one owning agent, stop the old owner before handing over, and have the new owner check `git status` and that no `CHERRY_PICK_HEAD` or rebase is in progress before continuing.

## 5. Shared machine resources

- Never `pkill -f cargo`; it kills every agent's builds. Stop only your own PIDs.
- Give each tree its own `CARGO_TARGET_DIR`. A shared one runs stale test binaries across trees.
- Tests that write scratch data can hit a user quota on a shared tmpfs `/tmp`; set `TMPDIR=/dev/shm` or another dir with room.
- Do not keep a worktree in `/dev/shm`; a reboot wipes it.

## 6. Prove a patch series lands as gated

After `git am -3` onto the landing base, compare `git rev-parse HEAD^{tree}` with the tree that passed the gates. Equal trees mean the gate result applies.
