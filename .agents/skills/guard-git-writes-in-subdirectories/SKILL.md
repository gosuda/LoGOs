---
name: guard-git-writes-in-subdirectories
description: "Use before any git write (am, commit, reset, checkout, rebase) run with git -C dir on a scratch dir, worktree or clone nested inside another repo, especially after a killed or timed-out git worktree add."
---

# Guard git writes in nested directories

## The trap

`git -C <dir> <cmd>` searches upward for a repository. If `<dir>` holds no `.git`, git uses the nearest parent repository instead, and does not fail.

A `git worktree add` that is killed or times out can leave a plain directory with no `.git` and no worktree registration. A later `git -C <that dir> am ...` then commits onto the PARENT repository's HEAD.

Observed case: a benchmark agent's `git worktree add` under `.outline/worktree/` was killed at its 300 s tool timeout. Its next `git am` committed three patches onto main. Main was restored with `git reset --keep <old sha>` using the reflog.

The killed command can also leave a large partial copy of untracked data in that directory (here about 780G).

## Rule

Before every git write in a directory you created, run:

```bash
test "$(git -C "$dir" rev-parse --show-toplevel)" = "$dir" || { echo "not a repo root: $dir" >&2; exit 1; }
```

Stop if the output is not exactly that directory.

## Prefer clones for scratch trees

- Use `git clone --no-checkout <repo> <dir>` followed by `git -C <dir> checkout --detach <sha>`. It is a separate repository, so a failure cannot reach the parent's HEAD.
- If a worktree is required, run `git worktree add` with no deadline, or check `git worktree list` afterwards before you use the path.
- Copy a dirty working tree for parallel investigation with `cp -a --reflink=always <clone> <new>` on ZFS or Btrfs. The copy is instant and independent.

## Recovery

1. `git reflog -10` in the parent repository shows the stray commits.
2. Restore with `git reset --keep <sha before the stray commits>`. `--keep` refuses the reset if it would discard uncommitted changes.
3. Check: `git rev-parse HEAD^{tree}` equals the expected tree, and `git status --short` is empty.
4. List the stray directory, and compare it with the originals by path and size before you remove it. Ask before removal; a git restore cannot bring that data back.

## Subagent briefs

Tell each subagent to:
- check the repository root before any git write;
- give every file edit an absolute path;
- never run in the main checkout.

A relative edit path or a missing `cwd` lands in the main checkout.
