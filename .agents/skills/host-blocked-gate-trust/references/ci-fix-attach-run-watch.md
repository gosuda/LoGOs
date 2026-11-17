---
name: ci-fix-attach-run-watch
description: Poll GitHub Actions run state once and attach a background gh run watch when CI is mid-flight during repeated ci-fix invocations.
---

# Poll run once + attach watcher (repeated ci-fix invocations)

Use when ci-fix keeps auto-firing while a post-merge or long CI run is in flight and nothing is failing.

1. Poll once: `GH_PAGER=cat gh run view <run-id> --repo <owner>/<repo> --json status,conclusion,jobs --jq '"run: \(.status)\t\(.conclusion // "-")", (.jobs[] | "\(.name)\t\(.status)\t\(.conclusion // "-")")'`.
2. If all completed: read `conclusion` — success → report `checks-pass`; failure → `gh run view <run-id> --log-failed` then classify per ci-fix.
3. If `in_progress` with 0 failures: report `partial-state` (counts green/total, which job still runs), attach `gh run watch <run-id> --repo <r> --exit-status --interval 60 > /dev/null 2>&1; echo "watch-exit:$?"` as a named background bash, and yield — do NOT poll again yourself.
4. After a context rollover, the prior watcher may be dead: re-attach it once, then yield again.
