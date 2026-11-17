---
name: pr-review-api-traps
description: "GitHub API traps for PR review-thread replies/resolution: REST 404s on review-summary comments, replies endpoint, fork-PR check tiers, closed-PR resolution"
---

# PR review-thread API traps

Use alongside parallel-multi-pr-review-resolution when replying to or resolving review threads on GitHub.

## Reply endpoint
- `POST repos/{o}/{r}/pulls/{n}/comments` does NOT accept `in_reply_to`; it 422s. Reply to a thread via `POST repos/{o}/{r}/pulls/{n}/comments/{comment_id}/replies` with a `body` field.
- `gh api ... -F body=@file` sends the file contents as the body — write bodies to files; backticks inside double-quoted `--body` execute.

## REST 404 on review-summary comments
- File-level/review-summary comments (greptile P2 badges, review bodies) 404 via `GET repos/{o}/{r}/pulls/comments/{id}` even though they exist and accept replies. Verify existence and resolution state via GraphQL `reviewThreads { nodes { isResolved comments(first:1){nodes{databaseId}} } }` — never infer unresolved from a REST 404.

## Resolution
- `resolveReviewThread` needs the thread's PRRT node id: fetch via `pullRequest(number:){reviewThreads{nodes{id isResolved comments(first:1){nodes{databaseId}}}}}` and join on the opening comment's databaseId.
- Replies and resolves still work on CLOSED PRs; the verdict record survives closure.

## Pushing to others' PRs
- Same-repo PR branch: `git push upstream HEAD:<branch> --force-with-lease=<branch>:<old-remote-sha>`. Fork PR with `maintainerCanModify=true`: push directly to `https://github.com/<owner>/<repo> <sha>:<branch>`.
- Check `headRepositoryOwner` + `maintainerCanModify` before pushing; `ls-remote` on the same-repo remote 404s for fork heads.
- A mid-campaign `head_ref_force_pushed` + `closed` event pair with the branch tip equal to a main merge commit = deliberate withdrawal; replies can still land, but stop pushing.

## CI honesty on fork PRs
- Fork PRs commonly run only reviewer checks (cubic/greptile) — the required suite never runs. Report the tier explicitly: local worktree `cargo test`/`clippy`/`fmt` output is then the evidence, and name it as such.
