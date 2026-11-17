---
name: prove-both-sides-merge-resolution
description: "Use when a GitHub PR is CONFLICTING but no local merge is stopped, when both sides edited neighbouring lines for different purposes, or when a semantic merge driver (weave, mergiraf) wrote the conflict blocks: create the stop safely, strip driver notes, and prove the result with an ancestor-plus-both-hunks oracle."
---

# Prove a keep-both merge resolution

## A conflicting PR with no local stop

1. Read the state: `gh pr view N --repo O/R --json mergeable,mergeStateStatus,headRefOid`. Fetch the base and the head. The `baseRefOid` field can be stale; trust the fetched base ref.
2. List the conflicts without a working tree: `git merge-tree --write-tree --name-only --messages <base> <head>`.
3. Create the stop in a detached worktree at the PR head: `git merge --no-ff --no-commit origin/<base>`. Merge, do not rebase. The merge commit is a fast-forward of the remote branch, so no force push is necessary.
4. The merge is local and reversible. The push is a separate act that needs the user's word.

## Driver notes inside conflict blocks

A semantic driver such as weave labels the markers and adds a line of its own inside the ours section, for example:

```
// refused_by: merge_ladder_exhausted · collision: none (1 contested hunk(s), ...)
```

That line is not content from either side. A grep for conflict markers does not find it. Delete it, and after the resolution grep for `refused_by:` in addition to the markers.

## Adjacent-line conflicts

Compare each side with the ancestor at zero context:

```
git diff --no-ext-diff -U0 :1:<file> :2:<file>
git diff --no-ext-diff -U0 :1:<file> :3:<file>
```

When the two sides changed different lines, both intents fit. For each line, take the side that changed it.

## Edit tool trap

`PUT a.=b @register` over a range can be rejected with "the body ends by restating the line just below the range". Use `CUT` for the lines to drop, `CUT n @reg` plus `PUT <m @reg` for a line that must move, and leave the kept lines in place.

## Oracle

Run this for every file that both sides changed, auto-merged files included.

1. Take the ancestor blob.
2. Collect the `-U0` hunks of ancestor to ours and ancestor to theirs. Assert that their ancestor line spans do not overlap.
3. Apply all hunks to the ancestor, from the bottom up.
4. Compare the result with the working file byte for byte.

Equal means that no line of either side was lost and nothing was invented. When spans overlap, the oracle cannot decide: that hunk is a real competing edit and needs a judgement with the commit messages of both sides.

## Finish

- Stage the files and confirm zero unmerged paths. Record `git write-tree`.
- Run the gates on that tree. Commit. Check that the commit tree equals the tested tree.
- `git merge-tree --write-tree <base> <merge commit>` must be clean and give the same tree.
- Keep the worktree until the push. A detached worktree holds the only reference to the commit.
