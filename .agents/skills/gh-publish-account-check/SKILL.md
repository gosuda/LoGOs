---
name: gh-publish-account-check
description: "Use before any gh push, PR create, or comment that must appear under a specific GitHub account; verifies the token's real login."
---

# Check the real GitHub account before publishing

## Problem
The account name in `gh auth status` is a keyring label. It can differ from the login GitHub uses for that token. An observed case: `gh auth status` showed `greptile` as the active account, but PR #5 recorded `metaphoric-dev` as its author. A PR author cannot be changed after the PR exists.

## Procedure
1. Before the first outward write, run `gh api user --jq .login`. This is the identity GitHub will record.
2. Compare it with the account the user asked for. If they differ, stop. Show the user both names, and ask before you push or create anything.
3. Git commit authorship is separate. It comes from `git config user.name/user.email`, not from the gh token. Check it with `gh api repos/<o>/<r>/commits/<sha> --jq '.author.login, .committer.login'`.
4. Watch for other outward writes made under the same token, for example an `@codex review` comment the harness or user posted. Report them as not yours. Do not answer them.

## Recovery
To publish under a different account, close the PR and create a new one. Closing a PR is an outward write and needs the user's approval. Never use a different token to get around a mismatch the user has not decided on.
