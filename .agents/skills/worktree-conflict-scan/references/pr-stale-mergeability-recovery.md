---
name: pr-stale-mergeability-recovery
description: "Use when a GitHub PR reports mergeable=CONFLICTING/DIRTY or UNKNOWN but the conflict state is doubted, when a survey contradicts a verified local merge proof, or when a stale flag must be cleared so an exhaustive zero-conflict claim can be measured. Recovers the real merge state at exact OIDs and triggers GitHub's recompute with an empty commit."
---

# Stale GitHub mergeability recovery

GitHub's mergeable/mergeStateStatus flags lag reality in both directions: UNKNOWN can persist for hours, and CONFLICTING/DIRTY can survive after the conflict is proven gone. Never treat the flag as the conflict state; never assume staleness either. Prove it.

## 1. Prove the real merge state at exact OIDs

- Get exact SHAs from the API (`gh pr view --json headRefOid,baseRefOid,baseRefName`). NEVER reconstruct a full SHA from a short prefix — a fabricated tail fails with "not something we can merge", which is not a conflict verdict.
- Confirm every object: `git cat-file -e <sha>^{commit}` and record its subject.
- Fetch both the API-reported `baseRefOid` AND the live base-branch tip (`git ls-remote`/`rev-parse`). They often differ (API lags). Test BOTH; report both.
- `git merge-tree --write-tree <base> <head>`: RC=0 with a tree OID = clean; conflicted-file output = real conflicts. If the merged tree OID equals the head tree OID, the base side contributed nothing — a conflict is impossible at merge time.
- `git merge-base --is-ancestor <base-tip> <head>` succeeding proves the same thing structurally: empty base-side delta.
- Record the exact OIDs, subjects, RC, and tree OIDs in the report. Report GitHub's flag state separately from the local proof; state explicitly that GitHub's own computation is not established.

## 2. Clear a stale flag with an empty retrigger commit

Repo culture (observed on active writer lineages): an empty commit forces GitHub's recompute queue to pick the PR up.

- Only when the local proof is complete (step 1) and the flag still reads CONFLICTING/DIRTY over a provably clean merge.
- `git commit --allow-empty -m "Trigger the mergeability recompute after the restack"` on top of the fetched remote tip (global identity, no trailers, tree unchanged).
- Push ADDITIVELY: the fetched remote tip must be the commit's parent/ancestor. Never force-push for this.
- Poll `gh pr view --json mergeable,mergeStateStatus` at most 3 times ~1 min apart. Expect the transition to pass through UNKNOWN; it may not settle within the window — report the progression and the settled state at the next survey. UNKNOWN after the trigger is success (the false CONFLICTING was invalidated), not a failure.

## 3. Trust rules when flags and workers disagree

- A worker's "0 unresolved" or "clean" claim is true only at its measurement time. Any push triggers fresh bot review rounds within minutes — re-verify claimed end states against live queries before closing a task, and re-scan after every push when the scope is "every open PR".
- Advisory demands to "rerun the survey" after a set-changing action (restored PR, moved base) are correct: a set change invalidates exhaustive claims over the old set.
- Chain maintenance: a base-branch push (including a seal or a retrigger) flips dependents; survey immediately and dispatch chain-ordered restacks bottom-up, and warn in-flight restack workers when their base may move again.

## 4. Related skills (do not duplicate)

- UNKNOWN-only settling at API OIDs: pr-unknown-mergeability-local-proof.
- Push classes and never-clobber reconcile: btcrs-campaign-push-and-worktree-protocol.
- Flaky-vs-real test verdicts during gates: classify-flaky-suite-failure (four-cell verdict).
- Post-push bot re-rounds on review threads: resolve-pr-feedback-loop-odin.
