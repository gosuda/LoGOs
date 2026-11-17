---
name: codeql-pr-check-clearing
description: "Use when the task is one of the Security review and CodeQL procedures: Procedure audits code or dependencies for vulnerabilities, CodeQL, hardening, or push protection. Read the matching references/slug.md for the situation detail."
---

# Clear a CodeQL PR evaluation

Use when a CodeQL check fails although its language-analysis jobs passed, or dismissed alerts still count against a PR.

## Establish the actual failure

1. Read the current PR head and complete check rollup.
2. Read the failing check-run details and annotations through the official GitHub API. The open-alert list alone is insufficient: PR evaluation and alert state are different views.
3. Read the named alert and latest instance. Record its head SHA, ref, rule, source, sink, and test classification.
4. Distinguish scanner execution from policy evaluation. Successful `Analyze (rust)` and `Analyze (python)` jobs mean the scanners completed; a separate `CodeQL` check can still fail on a new finding.
5. Do not infer stale evaluation solely because its displayed completion time precedes the Analyze jobs. Check conclusions can change as analysis arrives. Never create an empty commit merely to retry a real source finding.

## Attribute "new" alerts on a very large PR

When a PR changes more than 300 files, GitHub cannot retrieve the full diff. The `CodeQL` check then can report base alerts as new. Its summary says so: "Alerts not introduced by this pull request might have been detected because the code changes were too large." Prove inheritance before you repair or report anything:

1. Find the check run: `gh api 'repos/OWNER/REPO/commits/<head-sha>/check-runs?per_page=100'`, select the run named `CodeQL`, and read `output.title` and `output.summary`.
2. List the annotated paths and lines: `gh api --paginate 'repos/OWNER/REPO/check-runs/<id>/annotations?per_page=100'`.
3. Map each annotation to an alert number: `gh api --paginate 'repos/OWNER/REPO/code-scanning/alerts?ref=refs/pull/N/head&state=open&per_page=100'`, matched on rule, path, and line.
4. For each alert, read `gh api repos/OWNER/REPO/code-scanning/alerts/<n>` (`created_at`) and `.../alerts/<n>/instances`. An alert is inherited when it predates the PR and has an open instance on the base branch at the current base head.
5. Confirm the branch did not touch the file: `git diff --numstat <merge-base> HEAD -- <path>` and `git diff --numstat <base-head> HEAD -- <path>` both print nothing.

Comparing the open-alert lists of the PR ref and the base ref is not enough alone: both lists can be identical while the check still fails. Use `sort` (not `sort -n`) before `comm`.

Verdict for a proven inherited alert: not addressed in the PR. Do not edit vendored or upstream code to silence it, and do not dismiss it without the owner's explicit instruction. Report the check as red on inherited alerts, with the alert numbers and the evidence above. Verified example: gosuda/LoGOs PR #16, eight `go/allocation-size-overflow` alerts in upstream Go standard-library files, all open on the base since an earlier date, zero diff on the five files.

## Remove the sink, not the alert

CodeQL treats Rust panic and assertion messages as logging sinks. Dynamic values can carry taint through test helpers even when their Rust type looks harmless.

- Credential-bearing debug interpolation: remove the value from the failure message while preserving the assertion.
- Correlation identifiers: retain the identifier for matching, but omit it from panic formatting. A constant description of the awaited reply plus the timeout duration is sufficient.
- Do not remove matching logic, extend deadlines, serialize tests, suppress the query, or dismiss an alert to obtain green.
- Search for consumers of the old diagnostic text before editing. Do not add a permanent test that merely pins replacement wording.

Verified example: PR #121 had successful Python and Rust analysis jobs but a failed CodeQL evaluation. Alert 82 traced a test helper's `session_id` into `Rpc::reply`'s `panic!("... reply {id} ...")`. Removing only identifier interpolation preserved the absolute deadline, reply correlation, and stash. Formatting, strict workspace Clippy, and 269 wire tests passed. One fix push produced successful analysis and evaluation checks.

## Publish and verify

1. Gate the actual changed surface and obtain independent review where required.
2. Commit and push once under user authority. Post a commit-cited reply, then resolve the handled review thread.
3. Obtain the new run ID from the current-head check rollup. Default-setup CodeQL may run on `refs/pull/N/head`, so filtering `gh run list` by feature branch can return an empty list even while checks run.
4. Watch that exact run with a bounded `gh run watch --exit-status --interval 60`; do not replace watching with repeated polls. The watch can exit 0 while the separate `CodeQL` evaluation check fails, because that check is not a job of the run.
5. After Analyze finishes, re-read the current-head rollup. Require success from both language jobs and the separate CodeQL evaluation.
6. Re-fetch all review threads and substantive review summaries. Confirm zero unresolved findings and that reviews name the new head.
7. Keep merge policy separate. `MERGEABLE` plus `REVIEW_REQUIRED` and `BLOCKED` can coexist with green checks. Do not merge or bypass required reviews without explicit authority.

## Known limitations

- `.github/codeql.yml` on a PR branch does not configure default setup; default setup reads the default branch.
- Inline Rust suppression pragmas are not a reliable fix for CodeQL findings.
- Dismissal reason spelling is `used in tests`, not `used_in_tests`; dismissal still may not clear a PR evaluation while the sink remains.
- Existing alert instances on an old head are not evidence about the newly pushed head.
- A prior full-workspace pass remains separate evidence from the narrower post-fix test run. Report both accurately.

## Absorbed situations

- skill://codeql-pr-check-clearing/references/bypass-github-push-protection-with-unblock-token.md (references/bypass-github-push-protection-with-unblock-token.md): Land a branch whose git push is blocked by GitHub secret-scanning push protection when the flagged values are non-confidential. Read the reference for the conditions and steps.
