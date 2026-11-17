---
name: grill-stale-protected-main
description: 'Use when running a review-fix loop from a stale protected main whose local checkout holds a unique commit but sits far behind origin/main: review in detached worktrees, integrate onto current origin/main before fixes, and publish only on authorization. Not for an authorized protected-main push blocked by a tool guard: use blocked-protected-main-push-recovery.'
---

# Run a review-fix grill loop from stale protected main

The checkout sits on `main` with a non-empty diff while the local default branch is behind `origin/main`. Fixes baked into stale text cause old-main verifier failures misattributed to the change, so integrate onto current main before fixing.

## Procedure

1. Resolve and preserve the original scope exactly as the original resolved change-set defines it. Record the old merge-base as `scope.originalBase`. Capture the root checkout state with `git rev-parse HEAD` and `git status --short --branch` before any worktree work. Do not edit or commit in the protected root checkout.
2. Review in isolation. Create a detached worktree at the local change commit when an initial scoped review needs one. Launch reviewers against only the resolved `changedFiles[]`. Consolidate and resolve findings before editing, and persist the original merge-base as `originalBase` provenance.
3. Integrate onto current main before fixes. Create a second detached worktree at current `origin/main`. Re-read each finding against the integrated text before calling it valid. Cherry-pick the user's unique local commit into that worktree, and resolve conflicts there, never in the root checkout. Set current `scope.base` to the integration-base commit while retaining `scope.originalBase` as provenance.
4. Use the real repository guard. Read `.github/workflows/ci.yml` and run the exact relevant commands. Do not substitute a broader generic fallback when CI defines package and feature selection. For bitcoin-rs, the generic `cargo clippy --workspace --all-targets -- -D warnings` can fail on unrelated test targets even when the native Clippy lanes pass. Use the CI package and feature commands instead. The generic form is a named example, not a rule.
5. Honor fix-loop rollback: each fix attempt is a checkpoint commit. Keep the commit when the native guard is green. Revert with `git revert HEAD --no-edit` when the guard is red. If the guard itself was wrong, record that fact, reapply the same minimal patch as a new attempt, and verify with the corrected native guard. Never reset away checkpoint history.
6. Re-review only files changed by the kept fix. Exclude findings outside the original and targeted universes, retaining them only as review provenance. Route in-scope findings below the severity floor to `belowFloor[]`. Persist queue and iteration state atomically.
7. Publish only when the user asks:
   1. Remove canceled fix and revert pairs with a non-interactive one-off rebase in the detached publishing worktree.
   2. Fetch `origin/main` and prove it is an ancestor of HEAD with `git merge-base --is-ancestor origin/main HEAD`.
   3. Prove the cleaned HEAD tree is byte-identical to the already verified tree: `git rev-parse 'HEAD^{tree}' '<verified-commit>^{tree}'`.
   4. Push without force using an explicit refspec only when the user authorized main: `git push origin HEAD:main`.
   5. Fetch and verify `origin/main` equals the pushed SHA.
8. When staying unpublished, report the full commit SHA, worktree path, exact checks and results, root checkout HEAD and status, and whether anything was pushed. A detached checkpoint commit is recoverable but unpublished.

## Rules

- Never rebase, reset, or move the user's stale root `main` unless the user separately authorizes that local-branch operation.
- Never attach a branch to the detached worktree, push, or open a PR unless the user authorizes publication.

## Verify

`git merge-base --is-ancestor origin/main HEAD` succeeds, `git rev-parse 'HEAD^{tree}'` equals the verified tree hash, and the root checkout `main` ref is unchanged unless separately authorized.
