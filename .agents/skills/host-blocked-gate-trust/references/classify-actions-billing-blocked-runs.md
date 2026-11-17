---
name: classify-actions-billing-blocked-runs
description: 'Use when every GitHub Actions check on a PR or branch is FAILURE, gh run view --log-failed reports log not found, and the job logs endpoint returns BlobNotFound: read the check-run annotations to distinguish an account billing or spending-limit block from a product failure before dispatching any log investigation.'
---

# Classify Actions runs that never started

## Signal

All matrix jobs and unrelated jobs fail in the same run within seconds, `gh run view <run> --log-failed` prints `log not found: <job-id>`, and `gh api repos/O/R/actions/jobs/<job-id>/logs` returns an Azure `BlobNotFound` XML error. Logs are missing because no step ever ran, not because they expired.

## Procedure

1. Confirm zero steps per job, one call per run:

   ```bash
   GH_PAGER=cat gh api repos/O/R/actions/runs/<run>/jobs \
     --jq '.jobs[] | "\(.name) steps=\(.steps|length) \(.conclusion)"'
   ```

   `steps=0` on a completed FAILURE job means the runner never claimed it.

2. Read the check-run annotations; the platform writes the reason there, never in a log:

   ```bash
   GH_PAGER=cat gh api repos/O/R/check-runs/<job-id>/annotations \
     --jq '.[] | select(.annotation_level=="failure") | .message'
   ```

   The billing text is: `The job was not started because recent account payments have failed or your spending limit needs to be increased.`

3. Repeat step 2 across every run under review and `sort | uniq -c` the messages. One identical message on every job on every run is the whole diagnosis.

4. Classify `infrastructure` (ci-fix taxonomy). Next owner is the org or repo billing admin. Next action: restore billing or raise the spending limit, then re-run the workflows. No workflow or source edit can change the outcome; do not propose one.

5. Report the verification tier honestly: remote CI executed nothing, so local worktree runs of the workflow's exact steps (`gofmt`, vet script, `go test -race -count=1 ./...`, boundary script) are the only evidence, and every PR reply must say so.

## Traps

- Two parallel log-hunting subagents burned the whole budget on `gh run download`, cached zips, and job-log endpoints before anyone read annotations. Read annotations first; it is one call per job.
- `run_attempt: 1` with `updated_at` a few seconds after `created_at` is the same signal seen from run metadata.
- A green third-party status context (CodeRabbit, etc.) on the same PR is unrelated; it does not mean Actions ran.
