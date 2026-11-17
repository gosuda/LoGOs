---
name: pr-unknown-mergeability-local-proof
description: "Use when GitHub reports mergeable=UNKNOWN on a PR (stuck or delayed recompute) and a conflict verdict is needed before closing a conflict-clearing task: settle it locally with merge-tree at exact API OIDs. Also for bounding conflict-campaign claims to observed facts."
---

# Settle a GitHub `UNKNOWN` mergeability locally

GitHub can report `mergeable: UNKNOWN` and `mergeStateStatus: UNKNOWN` long after a
push. Do not poll it into a verdict and do not assert why it is uncomputed. Answer
the real question — does a merge conflict exist — locally.

## Procedure

1. Fetch exact OIDs from the API, never from memory or a prefix:
   `gh pr view <N> --json headRefOid,baseRefOid,baseRefName`.
   A fabricated full SHA (guessing hex after a 9-char prefix) makes `git merge-tree`
   fail with "not something we can merge" — that failure is not a conflict result.
2. Also resolve the base branch's live tip: `git rev-parse origin/<baseRefName>`.
   When it differs from `baseRefOid`, report BOTH; which one GitHub computes against
   is not established.
3. Fetch the head OID explicitly, then confirm each commit object exists:
   `git cat-file -e <sha>^{commit}` and record `git log -1 --format=%s <sha>`.
4. Run `git merge-tree --write-tree <base-full-sha> <head-full-sha>`.
   RC=0 plus a tree OID = clean. Nonzero with conflicted paths = real conflicts.
5. Rerun the full open-PR survey whenever the PR set changes (a restore, a new PR,
   a writer push): the exhaustive claim covers only the set of the latest survey.

## Claim discipline

- Report GitHub's status and the local result as two separate facts:
  "GitHub reports UNKNOWN; local merge-tree at exact OIDs returns RC=0".
- Never state why GitHub has not computed mergeability ("stale", "stuck", "lag")
  unless independently proven. Observed facts only: heads and updatedAt values
  unchanged since the pushes.
- Gate claims ("every push was gated") are bounded to what transcripts establish:
  name the pushes that ran the gates and name those that did not (concurrent
  writer's pushes, externally updated lane heads).
- A task closes on evidence at exact OIDs, not on the absence of a red flag.
