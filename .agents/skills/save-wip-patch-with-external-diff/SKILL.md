---
name: save-wip-patch-with-external-diff
description: "Use before saving, exporting or handing off git WIP as a patch (git diff, git show, format-patch, stash export) on a host where diff.external or a difftool such as difftastic is configured, or before any reset/abort that could lose uncommitted work."
---

# Save WIP as a real patch when an external diff is configured

## Problem
With a global `diff.external` set (for example `difft`), plain `git diff > file` and `git show <sha> > file` write the external tool's human-readable output, not a unified diff. `git apply` cannot read it. Agents have lost conflict resolutions by saving this way and then running `git reset --merge` or `git cherry-pick --abort`.

## Procedure
1. Check: `git config --get diff.external`. If it prints anything, every patch export must bypass it.
2. Save uncommitted work: `git -C <dir> diff --no-ext-diff --binary HEAD > <abs>/wip.patch`. Include staged changes by diffing against HEAD.
3. Export a commit: `git -C <dir> show --no-ext-diff --binary --format=email <sha> > <abs>/c.patch`, or use `git format-patch`, which never uses the external diff.
4. Verify before any destructive step: `git -C <dir> apply --check <abs>/wip.patch` against a clean checkout of the same base. Exit 0 means the file is a usable patch.
5. Only then reset or abort.
6. Patch-id and body comparisons also need `--no-ext-diff`, for example `git show --no-ext-diff <sha> | git patch-id --stable`.

## Related guard
A killed `git worktree add` can leave a plain directory with no `.git`. Then `git -C <that dir> am` resolves to the parent repository and commits there. Before any git write in a scratch dir, check that `git -C <dir> rev-parse --show-toplevel` prints exactly that dir.
