---
name: gh-pr-head-sync-lag
description: "GitHub pull.head.sha lags ls-remote after pushing to a PR head branch; verify ref identity, not the stale SHA."
---

# GitHub PR head sync lag

After a successful `git push` to a PR's head branch, the REST/GraphQL `pulls/N.head.sha` (or `headRefOid`) can keep reporting the previous commit for roughly 30-90 seconds while GitHub propagates the ref update. Check runs and `statusCheckRollup` lag the same way.

## What this caused in practice

Four consecutive polls of `pulls/1657` returned the old SHA after `ls-remote` already showed the new tip on the branch. Advisors concluded the push targeted the wrong ref; it had not.

## Diagnostic procedure

1. Confirm the push target equals the PR head identity first:
   `gh api repos/<o>/<r>/pulls/<n> --jq '{sha: .head.sha, ref: .head.ref, repo: .head.repo.full_name}'`
2. Compare that `ref` and `repo` with the branch you pushed. If they match and the SHA is stale, it is propagation lag, not a wrong-ref push.
3. Ground truth for the branch tip: `git ls-remote <remote> refs/heads/<ref>`.
4. Poll `head.sha` with a bounded loop (e.g., 6 tries at 15s). Sync typically completes within a minute or two.
5. Only after `head.sha` matches, survey `commits/<sha>/check-runs` for new-head CI. Zero check-runs on the new SHA at first read is normal during the lag window; it is not "CI skipped".

## Traps

- Do not conclude "wrong ref" from a stale SHA alone; the ref identity check is the discriminator.
- Do not report prior-head CI as evidence for the new head; record the new head's checks as queued until they complete.
- `commits/<sha>/check-runs` returning `total: 0` during the lag window means jobs have not registered yet, not that CI never runs.
