---
name: gh-merge-queue-enqueue
description: "Merge a PR when gh pr merge fails with \"Auto merge is not allowed\" because the base branch uses a GitHub merge queue ruleset."
---

# Merge-queue enqueue when `gh pr merge` fails

Symptom: `gh pr merge <N> --repo <o>/<r> --merge` errors with
`The merge strategy for <branch> is set by the merge queue` +
`GraphQL: Auto merge is not allowed for this repository (enablePullRequestAutoMerge)`.

Cause: the base branch has a `merge_queue` ruleset, but repo-level `enablePullRequestAutoMerge` is off. `gh pr merge` resolves this as auto-merge and calls the wrong mutation. It does not fall back to `enqueuePullRequest`.

Procedure:

1. Confirm the ruleset:
   `gh api repos/<owner>/<repo>/rules/branches/<base>` → look for `type: "merge_queue"` (note `merge_method`, `grouping_strategy`, `check_response_timeout_minutes`).
2. Get the PR node id:
   `gh api graphql -f query='{repository(owner:"<o>",name:"<r>"){pullRequest(number:<N>){id}}}'`
3. Enqueue (no `mergeMethod` arg — `EnqueuePullRequestInput` rejects it; queue uses the ruleset's `merge_method`):
   `gh api graphql -f query='mutation{enqueuePullRequest(input:{pullRequestId:"<PR_...>"}){mergeQueueEntry{id position mergeQueue{url}}}}'`
4. Verify: `isInMergeQueue: true` and `state: "OPEN"` — it stays OPEN until the queue's group build finishes:
   `gh api graphql -f query='{repository(owner:"<o>",name:"<r>"){pullRequest(number:<N>){state isInMergeQueue}}}'`
5. Watch `https://github.com/<o>/<r>/queue/<base>`; the queue merges when the merge-group checks pass (can take the full check window, e.g. ~30 min on pi-oxidized).

Notes:
- Do NOT delete a reusable source branch (e.g. `release/*` that's merged repeatedly) after the merge.
- Enqueueing is a remote mutation — confirm merge approval before step 3.
