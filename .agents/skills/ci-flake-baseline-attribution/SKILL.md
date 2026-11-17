---
name: ci-flake-baseline-attribution
description: Attribute a CI test failure to the diff vs the environment by re-running the exact test in isolation on the PR head and on the merge base in a detached worktree.
---

# CI failure attribution (diff vs flake)

Use when a CI check fails and the cause is unclear — never call a failure a flake without this evidence.

## Procedure

1. Get the exact failing test name and package from the job log:
   - `gh api repos/{owner}/{repo}/actions/jobs/{JOB_ID}/logs --allow-escape-sequences > /tmp/job.log` (the API refuses without the flag on logs containing ANSI escapes).
   - `gh run view` 404s on check-run IDs; those are not job IDs.
2. In a clean detached worktree at the PR head SHA, run the single test isolated with `-count=1` (repeat `-count=3` for presence/timing classes).
3. Repeat at the merge base (or parent SHA). A failure reproducing at baseline is not caused by the diff.
4. Classify:
   - **Passes at head, fails in CI, fails at base too** → environment/load flake; record assertion signature and CI-vs-local conditions.
   - **Fails at head, passes at base** → introduced by the diff; repair the code, never the test.
   - **Only fails under full-suite parallelism, passes isolated** → load flake; note parallel-vs-serial distinction explicitly.
5. Report the residual separately from green checks; a cancelled job (rollup `CANCELLED`, `gh pr checks` shows `fail`, log blob `BlobNotFound`) is a retry case, not a code defect.

## Anti-patterns

- `[no tests to run]` = wrong package; grep for the test function to find its package.
- Never blanket-restore files or re-run with `TMPDIR` unchanged and call it attribution.
- Never rerun a workflow without explicit authorization — it is an outward write.
