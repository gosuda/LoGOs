---
name: chunked-review-fix-worker-discipline
description: "Use when one PR's many review findings are chunked across several fixer workers, especially in a shared worktree or under a flaky model provider: file-ownership manifests, wall-resilient chunk sizing, report-based recovery of wiped edits, and gate/commit ordering."
---

When a review wave must process 40+ findings on one PR and workers die to provider quota mid-run, chunk the findings (about 20 per worker) and dispatch several workers. Chunking by finding id is fine for READING, but write ownership must follow files, and the worktree discipline decides whether the work survives.

## Rules

1. One worktree per worker, or one strict file manifest per worker. Never two workers editing one worktree without disjoint, written file manifests. A worker that "restores fmt residue to HEAD" cannot distinguish pre-existing residue from a sibling's in-flight edits; it will destroy the sibling's work silently.
2. Never start a gate in the same parallel tool block as an edit to its tree. The gate formats or tests a moving tree, and its verdict describes a state that no longer exists. Launch gates only after the edits settle.
3. Treat each worker's `Files changed:` report list as the recovery source of truth. When a collision wipes uncommitted edits, re-apply them from the report rows (each row must carry file, site, and the exact change rationale). This is why the report contract demands per-file evidence.
4. Wall-resilient chunking: accept a PARTIAL report that names the exact stop, what is resolved, and the recipe for the next attempt. A force-stopped worker that leaves a clean tree plus a re-application recipe is a success class of its own; the next worker consumes the recipe instead of re-deriving.
5. Parent gates after ALL chunks land in the worktree: fmt (prove idempotence; the ci-pr family reports RC 1 when reflows remain, and a stale RC 1 after a clean tree means check-mode residue that must be fixed and folded), clippy, and the touched-crate test suite. Serialize gates across worktrees; concurrent gates on one host stall each other into false timeouts.
6. Commit grouping: one concern per commit, and every commit must compile. Group files so no intermediate commit has a dead helper (for example, a new free function with its only caller in a later commit is not a valid split). Fold whitespace-only repairs into the commit that introduced them; if a merge tool may consume the branch at any moment, prefer a follow-up commit over a history rewrite, and name the deviation.

## Recovery procedure after a collision

1. Collect every worker's report (artifact or transcript) and diff the claimed file sets against the worktree's `git status`.
2. Missing claimed files = wiped work. Re-apply each fix from its report row verbatim (same site, same rationale), then re-gate the whole set once.
3. Verify the restored set with the same gates the wiped worker claimed, and record in the landing message which fixes were re-applied rather than landed first-hand.
