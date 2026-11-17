---
name: audit-restack-hunks-against-real-base
description: "Use when cherry-picking or rebasing a lane built on a synthetic/stub base onto its real base and a conflict appears, or when a restacked lane's tests fail on behavior the real base never had. Audits each conflict hunk against the real base's file so synthetic-base scaffolding cannot ride the replay."
---

A lane built on a synthetic (stub) base replicates surface the real base does not have. When that lane replays onto the real base, git's three-way diff reports those lines as context or additions, and a conflict resolution that takes "theirs" wholesale imports them. The result is a tree with foreign scaffolding that the lane's own tests may not notice but the base's tests do.

## The trap

A cherry-pick conflict with `--remerge-diff` or `diff3` style shows three blocks:

- `<<<<<<< HEAD` — the real base's content.
- `||||||| parent of <commit>` — the SYNTHETIC base's content (the stub the lane was built on).
- `=======` / `>>>>>>> <commit>` — the lane's change.

The parent block is not a neutral ancestor. Lines present there but absent from HEAD are synthetic-base scaffolding: replicated surface the stub carried to make the lane compile. Keeping them is wrong even when the lane's side keeps them too.

Case: a lane folded two types together on a stub base that had a recovery call `reconcile_at_boot` placed before `configure_checkpointing`. The real base had no such call there; its recovery ran after checkpoint configuration. The resolution that took "theirs" imported the early call, and the base's crash-recovery test failed with "the restored tip is not below the stored head; the state is not a publication lag". Removing the scaffolding and amending the lane's commit restored the base ordering and the test passed.

## Procedure

1. When a cherry-pick or rebase stops on a conflict, read the parent block (`.keepConflictStyle=diff3` or `merge.conflictStyle=diff3`). List every line in the parent block that HEAD does not have: those are suspected scaffolding.
2. For each conflicted file, compare against the real base directly: `git show <base-sha>:<path>`. The lane's commit must contribute only its own change on top of what the base already has. Synthetic-base lines go away.
3. Never take `--theirs` or `--ours` wholesale. Resolve each hunk to base content plus the lane's delta.
4. If the replayed lane then fails a test the base passes, attribute first: run the failing test at the base tip in a clean checkout (its own CARGO_TARGET_DIR — see the target-dir trap). Green at base proves the lane's replay at fault; red at base means the failure is pre-existing and the lane is not the owner.
5. Fold the correction into the lane's own commit (`git commit --amend` or a fixup folded before push), then run the full gate on the final tree. A separate fixup commit leaves the intermediate commit broken.
6. Record any scaffolding class found so the next restack in the same campaign skips it.

## Detection signature

The failure after such a replay is a behavior the lane never touched: a recovery, initialization, or ordering path owned by a different target. The diff of the replayed commit shows additions the lane's original worktree never authored — check with `git show <replayed-sha>` against the lane's pre-rebase diff.
