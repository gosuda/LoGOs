---
name: resolve-rename-modify-delete-conflict
description: "Use when a merge stops on a modify/delete conflict where the branch renamed a file and upstream edited the old path. Resolve by deleting the old path, then decide per-intent whether upstream's edit belongs in the renamed file. Not for deleted subsystems: use merge-stale-branch-past-deleted-subsystems."
---

# Resolve a rename-against-upstream-edit conflict

A branch renames `old/SKILL.md` to `new/SKILL.md`. Meanwhile `main` edits `old/SKILL.md`. A merge reports one modify/delete conflict on the old path and nothing else.

The trap: staging the resurrected old file adds a duplicate, and blindly copying `main`'s body into the new file silently deletes branch routing that `main` never touched.

## Procedure

1. Reproduce in an isolated worktree off the PR head. Never merge in a tree with active editors.
   `git worktree add --detach .outline/worktree/<name> origin/<branch>`
2. Prove the conflict set before touching anything.
   `git merge-tree --write-tree --name-only origin/main HEAD` lists every conflicted path without mutating the worktree.
3. Diff the upstream change to the old path.
   `git diff --no-ext-diff <merge-base>..origin/main -- old/SKILL.md`
   Read what changed: one phrase, a whole body, or nothing.
4. Check whether upstream touched the renamed path too.
   `git diff <merge-base>..origin/main -- new/SKILL.md`
   Empty means the branch owns that file outright.
5. Resolve by deletion, then decide the content question separately.
   - `git rm -- old/SKILL.md` always. Staging it ships a duplicate skill.
   - Keep the renamed file from HEAD.
   - Copy an upstream edit into the renamed file only when that edit names behavior the renamed file still contains and the branch did not deliberately reverse it.
6. Stage, then prove the tree.
   `git diff --name-only --diff-filter=U` must be empty, and `grep -c '^<<<<<<<' <newpath>` must print 0.
7. Run the repository generators and gates before committing the merge.
   Render `--check` for every generated surface, plus routes and frontmatter. A renamed slug reaches README tables and the skill index, so a merge without a regeneration check ships stale listings.
8. Confirm only the new slug is tracked.
   `git ls-files <skills-dir> | grep <slug-stem>`
9. Commit the merge with both intents named: the rename, and the upstream edit with its disposition.

## Publishing

- A merge commit is local until pushed. `gh pr view` keeps `CONFLICTING` until the head ref moves.
- From a detached worktree, push the SHA with an explicit refspec: `git push origin <merge-sha>:refs/heads/<branch>`.
- If a second commit sits on the same parent, it is a sibling, not a parent. Merge or rebase so ancestry holds before pushing; never force.
- Re-read `gh pr view <n> --json state,mergeable,mergeStateStatus,headRefOid`. `UNKNOWN` right after a push means GitHub has not finished computing; poll again rather than reporting a verdict.
- After merge, fast-forward local `main` to the merge commit.

## Traps

- `git add -A` after a modify/delete stages the resurrected file.
- Deleting the old path without checking the renamed file's content drops nothing, but *editing* the renamed file can drop branch routing for a change upstream never made.
- `git diff` and `ls-files` default to the current checkout; in a shared tree with editors running, confirm you are reading the worktree you think.
- Submodule and prompt-corpus repos have their own remotes. Publishing the plugin PR does not authorize pushing them.
