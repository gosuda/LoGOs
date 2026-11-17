---
name: subagent-salvage-and-continue
description: 'Use when a background task worker failed and its worktree under .outline/worktree/<lane> may hold landed commits or uncommitted salvage, so only the remaining steps respawn instead of a blind re-dispatch or a redo.'
---

## When to use
A background `task` worker failed (timeout, exit 1, quota) with a worktree under `.outline/worktree/<lane>` possibly holding landed commits and/or uncommitted salvage. Use instead of re-dispatching blind or redoing work.

## Procedure
1. Inspect worktree state first (never trust the failure blurb):
   - `git log --oneline -8`, `git status --porcelain`, `git branch --show-current`, `git diff --stat` with `cwd` set to the worktree path.
   - Read the failed transcript tail at `history://<WorkerId>` to separate landed steps from in-flight work.
2. Record the salvage: note landed SHAs, dirty files, and tree-clean state. Append one ledger block with SHAs + next step. Update todos: mark the verify item done if superseded by a finish item, add a `Finish ...` item for remaining steps only.
3. Respawn a continuation, never a restart:
   - Target the EXISTING worktree + branch; state landed SHAs and `tree clean|dirty` explicitly.
   - Forbid redo: `ONLY the remaining steps; redo of landed commits is forbidden`.
   - Require reading the survey payload (`agent://...`) and failure transcript tail first.
   - Require absolute worktree paths (relative reads/edits leak into the parent checkout), the cargo quota env (`env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR TMPDIR=$PWD/target/tmp CARGO_TARGET_DIR=/home/alpha/.omp/wt/<lane>-target`), one concern per commit, no push/merge/PR/comment.
   - Order: `COMMIT AFTER EVERY GREEN STEP — never hold more than one step uncommitted`.
4. If several lanes run: `hub send to: all` the commit-early order once.
5. Quota instant-fail (empty output, `quota exhausted`, duration seconds): do NOT respawn. `todo block` the finish item with the quota reason, record the ledger, leave salvage on its branch, retry only after quota frees or another yield arrives.
6. Verify on yield: SHAs + `file:line` evidence + own gate re-run. Pool/worker output is evidence, not truth.
