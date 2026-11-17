---
name: diagnose-lost-pr-synchronize-event
description: "Diagnose and recover when an accepted PR-branch push triggers no CI run (lost synchronize event, frozen headRefOid)"
---

Use when a push to a PR head branch is accepted (`ls-remote` shows the new SHA, `git rev-list --left-right --count` prints `0 0`) but GitHub creates no workflow run, no check-runs, and the PR `headRefOid` stays frozen at the old commit for more than a few minutes.

## Diagnosis sequence (exact field names matter)

1. Wire ref: `git ls-remote <remote> refs/heads/<branch>` — confirm the new SHA is advertised.
2. Commit exists: `gh api repos/O/R/commits/<full-sha> --jq '.sha'` — pads/typos in the full SHA return a misleading `No commit found` 422; always derive it with `git rev-parse HEAD`, never hand-pad.
3. Check-runs at that commit: `gh api repos/O/R/commits/<full-sha>/check-runs --jq '.total_count'` — the field is `total_count`; `.total_suites`/`.total_runs` are silently null and print blank lines that look like data.
4. Runs at that commit: `gh api "repos/O/R/actions/runs?head_sha=<full-sha>" --jq '.total_count'`.
5. PR head: GraphQL `pullRequest(number:N){headRefOid}` — a lagging head alone is normal for minutes; head lag PLUS zero runs at the exact SHA for tens of minutes means the `synchronize` event was lost.
6. Rule out config before blaming delivery: read the workflow `on:` block (a `pull_request` with no type/branch filter must fire on synchronize), the `concurrency` group (cancel-in-progress cancels QUEUED runs, it does not prevent creation), and any `paths:` filter. Check for a queued run once via the Actions list before concluding loss.
7. Distinguish from a billing block: billing shows all-fail/missing logs across NEW runs; here there are simply no new runs at all.

## Recovery (approval-gated)

Both re-triggers are visible PR actions; the original push approval does not cover them. Present options and wait:

- Close and reopen the PR: fires `opened` at the current head; no repo content changes; two timeline entries. Preferred.
- Push an empty commit: forces `synchronize` but permanently adds a noise commit.
- Waiting is legitimate: events occasionally deliver late; re-probe steps 3-5 before acting.

## Traps seen live

- `gh pr checks --watch` started before the new run posts can display the PREVIOUS run's rows (old run URLs); treat its output as stale when the run ids match an older head.
- A thread reply posted through `gh` under the owner's token appears as the owner's empty-bodied COMMENTED review wrapping it; that is the reply, not a missing user comment.
