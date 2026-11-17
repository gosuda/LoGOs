---
name: stacked-pr-conflict-cascade-protocol
description: "Use when clearing merge conflicts across a stacked PR fleet while a concurrent writer pushes to the same branches: the query-then-dispatch cascade loop, two push classes with never-clobber reconcile, owner-outside-range base repair, and exact-OID merge-tree verification of stuck-UNKNOWN PRs. Not for resolving one PR's in-progress rebase: use resolve-merge-conflicts."
---

# Stacked-PR conflict-cascade protocol

Use when clearing merge conflicts across a stacked PR fleet on one repo while a concurrent writer (or another tool) pushes to the same branches. This skill owns the ORCHESTRATION loop: dispatch geometry, concurrency guards, and verification. Per-conflict-family resolution: `stack-restack-conflict-families`. Single-PR rebase mechanics: `resolve-merge-conflicts`.

## Survey loop (query-then-dispatch)
1. Survey the full PR list (`gh pr list --state open --json number,mergeable,mergeStateStatus,headRefOid`). Counts only ever describe that snapshot; rerun before reporting totals.
2. Dispatch a restack only when a query shows `CONFLICTING` AND the head is stable across two queries. A head that moved between queries means a concurrent writer is mid-sequence: wait, do not race.
3. Every brief carries a pre-flight self-skip: re-query first; if `MERGEABLE`, stop and report no work. This makes premature dispatches free.
4. `UNKNOWN` is recompute lag, not a conflict. Not counted either way; dispatched only on an explicit `CONFLICTING`.
5. Cascade bottom-up: a restack moves a base, which re-conflicts its dependents. Re-survey after every push; the loop ends when a fresh full survey shows zero `CONFLICTING`.

## Dispatch brief contents
- Exact target: PR number, branch, base branch @ exact tip SHA (fetch it live; assignment SHAs go stale while queued).
- Marker verification before rebasing: verify lane content by subjects/content, not SHA ancestry. Whole-stack rebuilds make ancestry lie.
- Boundary anchoring: replay above the topmost copied base commit. If stale copied generations sweep into resolution, abort and re-anchor. Copies already upstream auto-drop.
- Conflict families, drift-repair folding (autosquash into in-range owners), denied-lint list.
- Gates on the exact final tree: fmt RC 0, the repo's real clippy entry (e.g. `./scripts/ci-pr.sh clippy`, all profiles) RC 0, scoped nextest. Create worktree TMPDIR roots; provision reference fixtures. Symbol counts and subject lines are never build proof.
- Push classes:
  - ADDITIVE push: remote tip MUST be an ancestor of HEAD (stale-base clobber guard).
  - REWRITTEN push (restack/force): old head intentionally superseded; guard = lease against the exact fetched SHA. On lease reject: STOP and reconcile both lineages, never clobber.
- Report: final SHA, recompute state from a fresh query, deviations with recovery.

## Concurrent-write reconcile (never clobber)
When a remote branch advances under you mid-work:
1. Classify each concurrent commit's delta against your tree per hunk: `already-present` (quote file:line proof) vs `genuine` (keep).
2. Text-presence scans and contiguous-block matches produce only `genuine-or-diverged` labels. Keep/drop decisions come from exact per-hunk review. Equivalent wording scores absent on any text matcher.
3. Apply genuine parts: chain-order cherry-picks, or one net commit naming the source SHAs. Redundant drops are recorded with their SHAs.
4. Re-gate and push with a fresh lease. If the tip moved again, recurse.

## Owner-outside-range drift
A failure whose files your commits never touched belongs to the base lineage. Prove it (empty diff on the failing paths plus a base-tree reproduction), then route the repair to the OWNER'S branch, never patch lane PRs. If the owner is `main`, stop and ask. If the fix is an API-surface change (visibility narrowing, method removal), report only and let the human decide: that is an ask-gate act regardless of who owns the branch.

## Stale-UNKNOWN verification
When GitHub's recompute sticks at `UNKNOWN` with stable heads and old `updatedAt`:
1. Fetch exact base/head OIDs from the API; fetch the objects; `git cat-file -e` both.
2. `git merge-tree --write-tree <base> <head>`; RC=0 with a tree OID = clean merge. Conflict markers output = real conflict.
3. Report GitHub's status and the local result separately. A clean local merge proves the conflicts are resolved; the flag is stale machinery. Never fabricate full SHAs from 9-char prefixes — always `gh pr view --json headRefOid` or `git rev-parse`.
4. Full-SHA mistakes present as "not something we can merge"; that is a bad-ref error, not a conflict result.

## Verification discipline
- Every state claim carries the query that produced it. Absence from a filtered list proves nothing; query the item directly.
- `mergeStateStatus` describes mergeability only. Never characterize CI from it; inspect checks or say nothing.
- After a rebuild, content markers/subjects verify rewrites; SHA ancestry lies in both directions.
