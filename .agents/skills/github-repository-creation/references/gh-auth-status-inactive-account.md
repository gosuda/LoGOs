---
name: gh-auth-status-inactive-account
description: Use when gh auth status exits nonzero despite a valid active account; distinguish stale inactive credentials from an actual authentication blocker.
---

# Diagnose a failing aggregate GitHub auth status

`gh auth status` can exit nonzero because an inactive account has invalid credentials, while the active account remains authenticated. Do not translate its exit code alone into `GH_NOT_AUTHENTICATED`.

## Procedure

1. Inspect the ordinary `gh auth status` output and its exit code. Identify which account is active and which account failed. Never use `--show-token` or `gh auth token` for this diagnosis. Do not preserve credential values in reports.
2. If the output reports a valid active account, run `gh api user --jq .login` from the intended checkout. A successful response establishes the identity authenticated for that API call.
3. Resolve repository metadata separately. A successful public repository lookup alone does not prove authentication or write permission.
4. If the authenticated-user call succeeds and only an inactive account failed, record the aggregate-status failure as an inactive-account problem, not an active-authentication blocker. Do not refresh, remove, switch, or rewrite credentials without separate authority.
5. Preserve publication gates. Successful API authentication does not prove Git HTTPS credential-helper behavior, repository push permission, or approval to publish. Do not perform a push or PR mutation merely to test authentication.

## Evidence and reporting

Record the aggregate exit, active-account result, and authenticated-user result separately. Correct any earlier authentication-blocked conclusion. Keep detached-HEAD PR lookup failures separate from repository-wide PR existence; a missing branch-associated PR does not mean an already known PR disappeared.

This procedure diagnoses authentication only. It does not authorize branch changes, commits, pushes, credential changes, or PR creation.
