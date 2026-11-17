---
name: gh-merge-queue-self-approval
description: Merge a GitHub PR gated by a merge queue and required reviews when the gh token is the PR author
---

When `gh pr merge N --merge` fails with `Auto merge is not allowed` / `The merge strategy for main is set by the merge queue` and `enqueuePullRequest` returns `At least 1 approving review is required by reviewers with write access`:

1. Check who the token is: `gh auth status`, and the PR author: `gh pr view N --json author`. `gh pr review --approve` fails with `Can not approve your own pull request` when they match (including bot/app identities that count as the author).
2. With admin on the repo (`gh api repos/<o>/<r> --jq .permissions.admin`), `gh pr merge N --admin --merge` bypasses the required-review rule and merges directly. It is the only mechanical path when no second reviewer exists; it skips governance, so use only under explicit user authorization and disclose the bypass afterward.
3. Alternatives without admin: request a review from a write-access collaborator (`gh pr edit N --add-reviewer`) and wait; there is no token-side workaround — do not create or rotate tokens to self-approve.
4. After merge, confirm with `gh pr view N --json state,mergeCommit`.
