---
name: ruk-native-forge-publish-flow
description: "Publish ruk/rukie campaign work to GitHub from git-renewed: remote topology, branch conventions, PR update pattern, push traps."
---

# Publishing ruk/rukie campaign work to GitHub

Use when asked to push, open a PR, or update a PR for the ruk/rukie repos under `/home/alpha/rewrite/git-renewed/`. Stock commit-push-pr assumes push→`origin`; this campaign's topology breaks that.

## Remote map
| Repo | GitHub remote | Other remote | Landing branch | Default |
|---|---|---|---|---|
| ruk | `upstream` = gosuda/ruk | `origin` = GitLab mirror (metaphorics/git-renewed) | local `main` | main |
| rukie | `origin` = gosuda/rukie | none relevant | `feat/f-stacks-review-fixes` | main |

Both gosuda repos are org-owned roots (parent: null). No CONTRIBUTING file; agent-authored work is the norm. `gh` account is greptile.

## Push + PR route
- ruk: never push local `main` directly in PR mode. Cut `feat/<scope>` at local main's tip, `git push -u upstream feat/<scope>`, then `gh pr create --repo gosuda/ruk --base main --head feat/<scope>`. The PR is the merge vehicle; main stays local until the PR lands. First publication used `feat/hosted-forge` (123 commits) → PR #2.
- rukie: `git push origin feat/f-stacks-review-fixes`; PR gosuda/rukie#1 is the standing cumulative PR. Rewrite its title/body with `gh pr edit 1 --body-file <file>` whenever new lanes land on the stack — the body must cover the whole lane set, not just the new delta.
- Always write PR bodies via `--body-file` from a heredoc'd temp file; never `--body` inline.
- No-push posture: only push on an explicit user request that names GitHub; commits otherwise stay local.

## Traps that already bit
- `cd` resolves to a `__zsh_like_cd` alias that fails in chained commands (`cd X && gh ...` silently skips the rest). Use `git -C <path>` or a bare `cd` as the whole command.
- Never stage `internal/gitssh/scratch_probe_test.go` or other `*_probe_*.go` files in rukie — they are live debugging scratch from running agents, not landings.
- ruk `git status` clean ≠ publishable state: check `git rev-list --left-right --count upstream/<branch>...HEAD` for `0 0`.
- After publishing, update `rukie/.outline/sdd/progress.md`: fix stale lane rows (a lane may already be an ancestor of main while its row says "implementing") and add a `publish-<date>` row recording branch, commit range, and PR numbers.

## Verification
`gh pr view <N> --repo <slug> --json url,title,state` → OPEN; `git rev-list --left-right --count` → `0 0` for both pushed branches; untracked scratch files remain untracked.
