---
name: gh-pr-body-rest-when-graphql-limited
description: 'Use when `gh pr edit --body-file` fails with `GraphQL: API rate limit already exceeded` while `gh api rate_limit` still shows remaining quota: patch the PR body over REST and verify via REST. Not for creating PRs or commenting.'
---

# REST fallback when GraphQL is exhausted

`gh pr edit` uses GraphQL. GitHub applies a secondary per-app GraphQL mutation limit that `gh api rate_limit` does not report, while core REST quota can still be full. Three identical GraphQL retries waste the turn, and the REST PATCH writes the same body.

## Procedure

1. Keep the canonical draft on disk (`local://pr-<N>-body.md` or equivalent). Do not rebuild it from `gh pr view` while GraphQL is exhausted.
2. PATCH over REST on core quota:

```bash
python3 - <<'PY'
from pathlib import Path
import json, subprocess, sys
body = Path("PATH_TO_DRAFT").read_text()
r = subprocess.run(
    ["gh", "api", "-X", "PATCH", "repos/OWNER/REPO/pulls/N", "--input", "-"],
    input=json.dumps({"body": body}),
    capture_output=True, text=True,
)
sys.stderr.write(r.stderr)
raise SystemExit(r.returncode)
PY
```

3. Verify with REST, not GraphQL, because the exhausted family cannot prove anything:

```bash
gh api repos/OWNER/REPO/pulls/N --jq '{sha:.head.sha[0:8], has:(.body|contains("UNIQUE_SHA_OR_PHRASE"))}'
```

4. Stop when `has` is true and `sha` matches the branch HEAD meant.

## Traps

- GraphQL `gh pr edit` failed and the REST PATCH succeeded: stop. A later GraphQL retry is a no-op.
- REST also returns 403 or a rate limit. Leave the draft on disk, do not loop, and record the blocked body update in the hand-back.
- `gh pr view --json body,commits` (comma) is GraphQL. A space in `--json body commits` is a second failure mode (`accepts at most 1 arg`). While GraphQL is exhausted, verification goes through REST.

## Verify

The REST read-back shows the draft's identifying SHA or phrase in the live PR body and a head SHA matching the intended branch.
