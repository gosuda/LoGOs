---
name: upstream-pr-triage-tape
description: 'Use when classifying or repairing an open upstream pull request and the authoritative review tape must be collected first: identity, merge state, checks, review threads, diff baseline, failing checks, and push path.'
---

# Upstream PR Triage Tape

Use before classifying or repairing any open upstream pull request.

1. Pin identity from the PR record, never the checkout:
   `gh pr view N --repo OWNER/REPO --json number,state,headRefName,headRefOid,headRepositoryOwner,headRepository,isCrossRepository,baseRefName,baseRefOid,mergeable,mergeStateStatus`
   Record head owner/repo (fork heads need their own remote) and base shas.

2. Merge state + checks in the same cycle:
   `gh pr checks N --repo OWNER/REPO` plus `mergeable/mergeStateStatus`.
   Treat `gh` mergeable as async/stale: confirm conflicts with
   `git fetch upstream <base>` then three-dot diff off `merge-base`.

3. Threads via GraphQL only (REST lacks resolution):
   `gh api graphql -f owner -f name -F num -f query='query(...) { ... reviewThreads(first:100){nodes{isResolved isOutdated path line comments(first:1){nodes{author{login} bodyText}}}}}'`
   Report total vs unresolved; ignore outdated/resolved line comments.

4. Diff baseline: `baseRefOid` + `git merge-base upstream/<base> <head>` then
   `merge-base..head`. Never two-dot against a remote-tracking tip, never a
   same-named branch on another remote, never a stale tape sha.

5. Failing-check triage: pull the failed job log
   (`gh run view <run> --job <job> --log-failed`), then check `main` CI
   (`gh run list --branch main`). Untouched-package or timing-only failure
   with green main = flake/infra, not a code fix. Never widen the diff to
   fix infra inside the PR.

6. Push path: `gh api repos/<fork>/<repo> --jq .permissions.push`.
   Push only to the PR head via explicit refspec `local:head`, never to
   upstream, never `--force`. Missing remote or missing explicit human
   approval = `blocked-with-owner`. DIRTY/conflict = `blocked-with-owner`,
   no rebase (rebase of a published branch is a force-push).
