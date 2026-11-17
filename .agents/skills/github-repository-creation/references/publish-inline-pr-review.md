---
name: publish-inline-pr-review
description: 'Use when publishing a code review as inline GitHub PR comments: pin the head SHA, recover swallowed subagent findings from the raw transcript, verify each finding on a checkout, and post one atomic review. Not for replying to an author or someone else review.'
---

# Publish a review as inline PR comments

One `POST /repos/{owner}/{repo}/pulls/{n}/reviews` call carries every comment. Never post comments one at a time: each becomes a separate notification and the review has no single verdict.

## Procedure

1. Pin the head SHA:

```bash
gh api repos/OWNER/REPO/pulls/N --jq '.head.sha,.base.ref,.user.login'
```

   `commit_id` in the payload MUST be that SHA. A stale SHA lands every comment on the wrong revision or returns 422.
2. Recover findings from a reviewer subagent when the structured result swallowed them. A subagent commonly returns `findings: []` while its real findings were emitted as incremental `yield` calls, and transcript summary URIs truncate them. Read the raw session transcript (JSONL) directly:

```bash
f=~/.omp/agent/sessions/<slug>/<AgentName>.jsonl
jq -r 'select(.type=="message")|.message.content[]?\
  |select(.type=="toolCall" and (.name=="yield" or .toolName=="yield"))\
  |(.arguments//.input)|tostring' "$f"
```

   Each `type:["findings"]` yield carries `title`, `body`, `priority`, `confidence`, `file_path`, `line_start`, `line_end`.
3. Verify every finding before publishing. Subagent findings are leads, not evidence. Clone the branch and confirm each one:

```bash
git clone -q --depth 1 --branch BRANCH https://github.com/OWNER/REPO.git /tmp/rev
```

   Grep the actual consumer, read the actual config, count the actual lines. Drop anything that cannot be reproduced, and say in the review body which findings were withdrawn and why. A withdrawn blocker is credibility, not embarrassment.
4. Resolve every target line against the branch checkout with `cat -n`, not against diff hunk headers. GitHub rejects an inline comment whose `line` is not part of the PR diff. New files: every line is commentable. Modified files: only added and changed lines are.
5. Comment on unchanged code by anchoring on the changed producer line and quoting the consumer inline. Do not guess a line outside the diff. Multi-line comments need `start_line` and `line` on the same `side`.
6. Build the JSON payload in a real scripting runtime, where template literals survive backticks and fenced code better than shell heredocs. Post from a file:

```js
await Bun.write("/tmp/review.json", JSON.stringify({
  commit_id: HEAD_SHA,
  event: "REQUEST_CHANGES", // or COMMENT / APPROVE
  body,
  comments: [{ path, start_line, line, side: "RIGHT", body }],
}));
```

```bash
gh api repos/OWNER/REPO/pulls/N/reviews --method POST --input /tmp/review.json \
  --jq '.id, .state, .html_url'
```

7. Verify it landed:

```bash
gh api repos/OWNER/REPO/pulls/N/comments --jq '.[] | "\(.path):\(.start_line // .line)-\(.line)"'
```

   The count must match what was sent. Then delete the scratch clone and payload.
8. Split the content by medium. Inline comments carry the defect and the corrected code. The review body carries what has no single line. List there the commit-split verdict, the missing PR description, an anchor or rubric table, the ranked top three, and anchor collisions left for the author.

## Traps

- A multi-arch Docker build flagged for missing `setup-qemu-action` is usually a false positive. If the builder stage pins `FROM --platform=$BUILDPLATFORM`, cross-compiles via `GOOS`/`GOARCH`, and the runtime stage runs no `RUN`, Buildx needs no emulation.
- Publishing to GitHub is user-visible and hard to retract. Post only when the user explicitly asked for it in this conversation.

## Verify

The landing check lists every comment path and line that was sent, the count matches, and the scratch clone and payload are deleted.
