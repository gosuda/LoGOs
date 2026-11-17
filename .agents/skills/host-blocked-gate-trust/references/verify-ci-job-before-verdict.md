---
name: verify-ci-job-before-verdict
description: 'Use when a GitHub Actions lane verdict must be claimed and job IDs must be mapped to names first. List the jobs on the run, quote the mapped name, and never trust a job ID from memory or a prior listing.'
---

# Verify CI Job Before Verdict

When a CI lane verdict is needed from GitHub Actions, never trust a job ID from memory or a prior listing.

1. List jobs on the run first: `gh api repos/{owner}/{repo}/actions/runs/{run_id}/jobs --jq '.jobs[] | "\(.id) | \(.name) | \(.status)/\(.conclusion // "-")"'` and record the ID-to-name map.
2. Query the target job by its mapped ID and quote `.name` in the verdict line. Never hardcode a lane label in the jq literal: the literal is not the job's name.
3. On failure, enumerate distinct errors before diagnosing: pull logs once, count unique `error` lines, then get per-site locations. Name the crate/target that died; do not assume the previous failure mode still holds.
4. If a background poll watches a job ID, cancel it when the target ID is corrected, so a stale poll cannot deliver a mislabeled result.
5. State proof scope honestly in PR bodies: run ID, head SHA, which legs are green vs pending. Correct a premature claim in the same surface (PR body) plus the ledger, not the ledger alone.
