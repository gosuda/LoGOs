---
name: omp-agent-git-publishing
description: 'Use when committing, pushing, deleting, or force-pushing in the ~/.omp/agent repo, gating a remote or destructive action, or reporting a clean publish. Covers main pushes, ask-tool timeout consent, and clean-SHA pushes.'
---

# Git publishing in the agent repo

The repo root `~/.omp/agent` is the agent home directory under version control. The harness auto-commits there, so `HEAD` can advance past clean commits between tool calls.

## Rules

- Never gate a remote or destructive git action on the `ask` tool when the user may be away. `ask` auto-selects the recommended option on user timeout and reports it as a normal choice (`auto-selected after timeout`), which is not real authorization.
- Ask in plain prose for authorization of remote or destructive operations, because prose waits for a real reply and does not auto-resolve.
- When `ask` is used anyway, make the non-destructive status-quo option the `recommended` index so a timeout cannot trigger a mutation.
- Treat any timeout auto-select as `no decision`, never as approval. A timeout auto-select has produced unauthorized publishes.
- Never delete or force-push to undo an earlier action, because that is a second unauthorized remote mutation. Leave the non-destructive status quo and wait.
- Treat a direct `main` push as forbidden unless the user explicitly requested it in plain language, and read `commit` first. Never force-push.
- `managed-skills/` is tracked, not agent-local churn. Skills created via `learn` or `manage_skill` are commit-worthy deliverables unless unrelated to the task, so never claim they are excluded by standing rule.
- The only named never-stage paths are `config.yml` and `memories/mnemopi/mnemopi.db`. Do not stage them unless explicitly asked.
- Before proposing a force-push that repoints a branch to an earlier SHA, run `git diff --stat <earlier-sha> <current-sha>` and state the verified contents before any action. A single `update` auto-commit can bundle more than DB churn, such as a managed skill existing only in that commit.

## Procedure

1. Group commits atomically: functional or repo change such as `rules/*.md` body compression, managed-skill documentation captured from the work, and excluded local state left unstaged.
2. Run the repo-native verifier before the commit that needs it. For TTSR or rule work run `python scripts/ttsr_verify.py --json` and `python scripts/gen_ttsr_catalog.py --write`, and run `git diff --cached --check` for staged docs and skills.
3. Inspect `git log --oneline -3` and `git status --short` before pushing. When `HEAD` is a harness `update` auto-commit, push the specific clean SHA with `git push origin <clean-sha>:refs/heads/<branch>` instead of `HEAD`. Pushing `HEAD` publishes the binary DB churn on top of the atomic series.
4. After `git push origin HEAD:refs/heads/main`, verify with `git fetch origin main`, `git rev-parse --short HEAD`, `git rev-parse --short origin/main`, `git rev-list --left-right --count origin/main...HEAD`, and `git ls-remote origin refs/heads/main`.
5. Report a clean publish with commit SHAs and subjects, verification outcomes, `HEAD` and `origin/main` short SHAs, and `origin/main...HEAD = 0 0`. Name every intentionally uncommitted local file, especially `config.yml` and `memories/mnemopi/mnemopi.db`.

## Traps

- `auto-selected after timeout` in an `ask` result: the user never answered and the recommended option was auto-approved. Treat it as `no decision` and wait for a real reply.
- `HEAD` advanced past the clean commits: a harness `update` auto-commit landed between tool calls. Push the specific clean SHA, not `HEAD`.

## Verify

A clean publish report shows `origin/main...HEAD = 0 0`, matching `HEAD` and `origin/main` short SHAs, and names every intentionally uncommitted local file.
