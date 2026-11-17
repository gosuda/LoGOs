---
name: codex-review-state-watch
description: Use when watching a GitHub PR reviewed by chatgpt-codex-connector to tell whether Codex is still reviewing the current head before calling the watch clean.
---

# Codex review state on a watched PR

Codex keeps one summary issue comment per PR (body starts `<!-- codex-pull-request-review-summary -->`). It holds a machine marker:

`<!-- codex-review-state:v1 {"code_review":{"commit_sha":"<40hex>","has_any_findings":...,"has_unresolved_findings":...,"status":"running|completed"},...} -->`

## Read it

```sh
gh api graphql -f query='{node(id:"<IC_node_id>"){... on IssueComment{body}}}' --jq '.data.node.body' \
  | grep -o 'codex-review-state:v1 {.*} -->'
```

Find the node ID once in the census (`pr_comments`, author `chatgpt-codex-connector`, body has the summary marker).

## Rules

- Codex is an expected reviewer while `commit_sha` is not the current head, or `status` is `running` on it. Do not call the PR clean then.
- An `eyes` reaction on the PR from `chatgpt-codex-connector[bot]` also marks a review in progress.
- Findings arrive as a review (`<!-- codex-review-receipt:v1 -->`, "Reviewed commit: `<sha>`") plus inline threads marked `<!-- codex-code-review-finding:v1 -->`. Comments that say "Codex usage limits have been reached" need no action.
- Wait with one background job that re-reads the marker about every 45 s and exits when `status` is no longer `running`, with a cap of about 30 min. Do not poll by hand.

## Fork PR CI

On a fork PR, a `CI` run with conclusion `action_required` and event `pull_request` waits for a maintainer to approve it. Record it as an external wait owned by the maintainer. Never push an empty commit to retrigger it.
