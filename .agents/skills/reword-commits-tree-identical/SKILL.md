---
name: reword-commits-tree-identical
description: "Use when rewording several local commit messages in place (adding measured numbers, fixing names) and you must prove the rewrite changed no tree; also covers the git -C trap after a failed worktree add."
---

# Reword commits and prove trees are unchanged

Use this procedure when the user approves a rewrite of local history that changes messages only.

## Steps

1. Write one draft file per commit: `<drafts>/<full-sha>.txt`, holding the full message (subject, blank line, body).
2. Record the old state before the rewrite: for each commit in `<base>..HEAD`, write `<tree-sha> <subject>`, plus the old HEAD.
3. Run a non-interactive rebase with a generated sequence editor. After each `pick <sha>` whose draft exists, the editor inserts `exec git commit --amend --quiet -F <drafts>/<full-sha>.txt`. Run `GIT_SEQUENCE_EDITOR=<editor> git -C <repo> rebase -i --keep-empty <base>`.
4. Record the same `<tree-sha> <subject>` list for the new commits and compare the two lists with `cmp`. Stop on any difference.
5. Check that the author is unchanged and that no trailers appeared: `git log --format='%(trailers:only)' <base>..HEAD | grep -c .` prints 0.

## Message content rules

- Take every number from the recorded measurement file, and cite file:line in a SOURCES file.
- If the benchmark ran on a draft commit that is not in the final history (check with `git merge-base --is-ancestor`), name the draft commit and its parent. State that the final commit is the reshaped form and was not measured again. Do not say "compared with the parent commit" unless the trees or diff bodies match.
- Compare diff bodies with paths stripped (`git show --format= -U0 | grep '^[+-]' | grep -v '^(+++|---) ' | sha256sum`). Only an exact match justifies the wording "makes the same line changes".

## Trap: a killed `git worktree add`

When `git worktree add` dies, it can leave a plain directory with no `.git`. A later `git -C <that dir> am|commit|reset` then resolves to the parent repository and writes there. Before any git write in a scratch directory, check that `git -C <dir> rev-parse --show-toplevel` prints exactly that directory. Prefer `git clone --no-checkout <repo> <dir>` over `worktree add` for agent build trees.
