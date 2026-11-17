---
name: omp-harness-audit-project-rig
description: "Run the audit-project skill in the omp harness: parallel reviewer agents, queue.json consolidation, hunk-split commits from mixed agent worktrees, and gate discipline"
---

Use when running the audit-project skill (or any multi-reviewer code audit) inside the omp harness, where agent outputs, gates, and advisors have traps that quietly corrupt evidence.

## Agent outputs are truncated in previews
- `<task-result>` blocks and `read agent://<id>` truncate long lines (4096 chars). Full output lives at the agent URI; `read` cannot bypass the cap from eval.
- Recover with bash, which resolves internal URIs as paths: `cat agent://<AgentId> > /tmp/x.json`, then parse with python3 from the file. `python3 -c "open('agent://...')"` fails — only cat works.
- Never bank a truncated finding list; always fetch raw before consolidating.

## Verify every reviewer finding before fixing
- A file read confirms the reviewer's quoted code, NOT the semantics claim. The release.yml tag-filter false positive: both reviewer and verifier read `v[0-9]+...` correctly but adopted "fnmatch, + is literal" — wrong because GitHub Actions filter patterns define `+` as one-or-more of the preceding character (docs.github.com workflow-syntax filter-pattern-cheat-sheet). The advisor caught it; a forward `git revert` plus a doc-cited falsePositiveReason in the queue repaired it.
- Rule: any finding whose premise is an external system's syntax/semantics gets its premise checked against that system's docs before the fix.

## Mixed working trees from parallel fix agents
- Agents share one checkout; `git status` shows all siblings' churn. Before each commit: `git add` ONLY the completed mechanism's files, list `git diff --cached --name-only`, then commit. Never `git add -A` mid-wave.
- Serialize agents that touch the same file (e.g. two lib.rs fixes = one agent, two mechanisms); parallelize only disjoint crates/files.
- When one agent's batch gate hits a sibling's in-flight compile errors, gate that batch on the agent's isolated-worktree run (`git worktree add` clean HEAD + only its files), then re-run the full gate on the combined tree before the next commit.

## Splitting one file's two mechanisms into two commits
- `git diff` may route through `diff.external` (difftastic): output has no `@@` hunks. Use `git --no-pager diff --no-ext-diff -U1 -- <file> > f.diff`, split hunks by line range with sed, then `git apply --cached --unidiff-zero part.patch`, commit, `git add` the rest, commit.

## Gates and ledger
- Long gates (cargo test/clippy) auto-background; never poll — they wake you. Edit files only after the running gate's compile phase or after it completes, and re-run the gate on the exact final HEAD so the record attributes results to a SHA.
- A `todo(done)` that over-marks items cannot be reopened; re-add the pending items with a fresh `todo init` immediately, because advisors watch the ledger for false completion.
- Ask gates that time out auto-select the recommended option; record the choice as a default, not an explicit user decision, in the queue's decisions log.
- cargo gates must match CI: `--locked` on clippy and test. Windows-target compile proof: `cargo xwin clippy --target x86_64-pc-windows-msvc -- -D warnings`; runtime proof for cfg(windows) tests exists only on CI legs — say so in the register.

## Queue discipline
- Append each reviewer's raw JSON to .outline/audit/queue.json (via temp file + atomic rename) as it arrives; the queue is the durable partial result.
- Reviewer JSON literals are lowercase `false`/`true` — python NameError bait when pasted into scripts; write Python booleans or json.load the temp file.
- Severity adjustment happens at consolidation with a recorded reason (e.g. API-hygiene high → medium: no runtime failure path).
