---
name: subagent-edits-landed-in-wrong-checkout
description: "Use when subagents must edit a git worktree nested under the session directory (for example .outline/worktree/name), or when a worker's edits show up in the main checkout instead of the worktree: brief wording that prevents it, detection, and the patch-move recovery."
---

# Subagent edits landed in the wrong checkout

A subagent starts in the session directory. A relative path such as `crates/x/src/y.rs` resolves there, not in the worktree that the brief names. When the worktree sits below the session directory, the same relative path exists in both trees, so the read and the edit both succeed on the wrong files and the worker reports success.

## Prevent it in the brief
- Give the worktree as an absolute path and say: "Every read and every edit uses this absolute prefix. A relative path resolves against the main checkout and is wrong."
- Name each owned file with its absolute path at least once.
- Ask for the final answer to list changed files as absolute paths.
- Tell the worker not to restore files in the other tree itself. The parent restores with git.

## Detect it
- After each worker finishes, run `git status --porcelain` in BOTH trees. Expected: worker files dirty in the worktree, nothing new in the main checkout.
- Signs: a worker report mentions "moved my edits" or "restored the originals"; the worktree shows none of a finished worker's files; the main checkout shows modified source files.
- Record the main checkout's status before dispatch. The user can commit or pull there during the run, so compare against the recorded state and `git log -3`, not against memory.

## Recover
1. Message the worker to stop (`write agent://<id>`), with the absolute prefix. Do not wait for it if it has finished.
2. Check that both trees hold the same source for the touched files: compare `git rev-parse HEAD:<path>` in both trees, or diff the base commits. If the base differs, the edits must be ported by hand, not applied.
3. In the wrong tree, save the edits outside build scratch:
   `git -c diff.external= diff --no-ext-diff --binary HEAD -- <paths> > <durable dir>/stray-<worker>.patch`
   Include untracked new files (`git ls-files --others --exclude-standard`); copy them separately, because `git diff` does not list them.
4. Restore only those tracked paths in the wrong tree: `git checkout -q HEAD -- <paths>`. Leave every path that was dirty before dispatch alone.
5. In the worktree: `git apply --check <patch> && git apply <patch>`, then `git status --porcelain` in both trees.
6. Run the formatter and the gate in the worktree. The worker never compiled anything there.
7. Keep the patch until the commit lands, then record the incident in the report.

## Limits
- A worker that "moved" its edits itself may have left the wrong tree clean but incomplete. Verify by status in both trees, not by its report.
- `git checkout HEAD -- <path>` discards the user's own uncommitted edits to the same path. If a path was dirty before dispatch, split the hunks instead of restoring the file.
