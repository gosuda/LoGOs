---
name: omp-plugin-audit-loop
description: "Use when the task is one of the Code audit and delegated verification procedures: Procedure audits a diff or verifies delegated findings, claims, merges, or PR bases. Read the matching references/<slug>.md for the situation detail."
---

# Run a multi-reviewer audit loop

The loop ran end to end on a small provider-plugin repository (28 files, `bun` plus `tsc`). Adapt file names and toolchains, and keep the shape.

## Procedure

1. Scope and signals inline as orchestrator. `git ls-files` and `git log --name-only --format='%H%x09%ad%x09%s'` give per-file touches, bugfix touches (`fix|bug|regress|crash|fault|hotfix|panic|leak`), and test co-changes. Add a complexity proxy (regex count of `function|if|for|while|catch|=>`) and a slop scan (empty catch, `TODO: implement`, `console.log`, `as any`, `@ts-ignore`).
2. Persist the queue to `.outline/audit/queue.json`. Ensure `.outline/` is ignored with `git check-ignore -v` first, because a global gitignore may already cover it and the line must not be appended redundantly.
3. Dispatch the review pass as one `task` call with N reviewers in `tasks[]`. The core four are code-quality, security (`agent: "security-reviewer"`), performance, and test-quality. Add a backend reviewer for provider plugins (host-contract tracing). The shared `context` carries what the code is, verified facts not to re-report, and host source paths in node_modules. It also carries priority signals, the false-positive clause, and the JSON contract. Each task is read-only, cites exact `file:line`, owns one domain, and states `findings: []` when nothing.
4. Consolidate inline in python `eval`. Normalize severity, coerce line numbers, honor `falsePositive` only with a non-empty reason, and dedupe on `pass:file:line:description`. Apply the blocked-ratio gate (`total >= 10 && dismissed/total > 0.5`) before the zero-check. Downgrade `high` test-quality gaps that guard unchanged invariants to medium, because they are not failure paths on normal inputs. Write LOWs to `TECHNICAL_DEBT.md` with generic text for security items.
5. Start the fix branch with `git checkout -b fix/audit-findings`, never on `main`.
6. Dispatch fixes as one `task` call with one subagent per disjoint file batch. Each gets the finding, the change, the exact tests to add with the invariant each pins, and the instruction to skip gates and not commit. Require every fix to ship a test that fails against the old code, and ask subagents to prove it by temporary mutation.
7. Run `bun run check` and `bun test` once over the union as orchestrator. A sibling's concurrent edit can break another batch's types, as when `FetchImpl` narrows in a test fake. Dispatch a corrective subagent instead of patching inline.
8. Commit per concern with the repo's convention, and verify each commit builds alone with `git stash`, `git checkout <ref> -- .`, and re-run gates before pushing.
9. Re-review targeted: same reviewer set, scope limited to the fix diff (`git diff <base>..HEAD`), and an explicit instruction not to re-litigate untouched files.

## Traps

- `security-reviewer` may fail with a provider usage-limit error and produce nothing. Check every job settles with output, and re-dispatch the identical prompt on the default agent when one dies.
- `security-reviewer` output uses a different schema (`rule_id`, `locations[]`, `optionalProperties`). Adapt it before consolidation.
- Expect stale debt entries after the fix branch resolves items the debt file still lists. Remove them, and re-anchor drifted line numbers by grepping the code instead of trusting the numbers.
- `expect(a).toBe(b)` on two strings is value equality and cannot pin `computed once`. To pin a hoist out of a retry loop, pass the body as a one-shot `ReadableStream` (`new Response(JSON.stringify(x)).body`). The hoisted code reads it once, a regression re-reads it on attempt 2, and bun throws `Body object should not be disturbed or locked`. Prove red by moving the call back inside the loop.
- Name the source of every count: the debt file count and the queue's `lowDebt` count differ, because the queue keeps items the file omits.
- Closing the `audit-project` todo requires the re-review to have run. A commit-and-push request does not discharge it.

## Verify

Every fixed finding has a red-then-green test, the re-review over the fix diff reports no new findings, and `TECHNICAL_DEBT.md` no longer lists resolved items.

## Absorbed situations

- skill://omp-plugin-audit-loop/references/audit-delegated-code-restructure.md (references/audit-delegated-code-restructure.md): Use when a subagent fixer, codemod, or autofix rewrote an existing function instead of adding one. Diff the removed lines and tick off each old effect, because 
- skill://omp-plugin-audit-loop/references/audit-dropped-args-at-branch.md (references/audit-dropped-args-at-branch.md): Use when a review finding or bug report says a CLI flag or option is accepted but ignored on a dispatch branch, adapter, or conversion into a narrower struct. N
- skill://omp-plugin-audit-loop/references/audit-reviewer-capture-loop.md (references/audit-reviewer-capture-loop.md): Capture full untruncated reviewer JSON from task agents, verify findings before queueing, and append durably during multi-pass audits"
---

## When
Running mult
- skill://omp-plugin-audit-loop/references/branch-diff-base-triage.md (references/branch-diff-base-triage.md): Use when triaging review findings or reports that a branch removes or downgrades something, to separate branch-introduced changes from behind-main artifacts wit
- skill://omp-plugin-audit-loop/references/corpus-verify-contested-rule.md (references/corpus-verify-contested-rule.md): Use when a contested behavioral rule such as a prompt instruction, heuristic, or validation constraint claims empirical or canonical status, when sources disagr
- skill://omp-plugin-audit-loop/references/enumerate-entries-when-relocating-invariant.md (references/enumerate-entries-when-relocating-invariant.md): Use when moving a guard, lock, flag, or invariant''s enforcement point out of a shared function to a call site, or reviewing such a move. Enumerate every entry 
- skill://omp-plugin-audit-loop/references/execute-byte-exact-plan-literals.md (references/execute-byte-exact-plan-literals.md): Use when an approved plan mandates byte-for-byte literals across carriers or a `GONE` assertion conflicts with the mandated text. Extract by line index, assert 
- skill://omp-plugin-audit-loop/references/omp-harness-audit-project-rig.md (references/omp-harness-audit-project-rig.md): Run the audit-project skill in the omp harness: parallel reviewer agents, queue.json consolidation, hunk-split commits from mixed agent worktrees, and gate disc
- skill://omp-plugin-audit-loop/references/pause-writers-for-approval-gated-review.md (references/pause-writers-for-approval-gated-review.md): Use when a user interrupts an active parallel implementation wave with a read-only review or tidy request that requires approval before edits: freeze writers, p
- skill://omp-plugin-audit-loop/references/preflight-diff-scoped-review-skill.md (references/preflight-diff-scoped-review-skill.md): Use when about to invoke a diff-scoped review skill such as simplify, resolve, or audit-project: preflight for the empty change-set pass-through, the protected-
- skill://omp-plugin-audit-loop/references/prove-published-script-reproduces-deliverable.md (references/prove-published-script-reproduces-deliverable.md): Use when a script that produced a deliverable is published into the tracked tree after a run-local scratch copy did the actual work, or when a scratch and track
- skill://omp-plugin-audit-loop/references/verify-delegated-review-findings.md (references/verify-delegated-review-findings.md): Use when findings arrive from parallel subagent reviewers before any edit lands: verify structural premises, re-anchor drifted line numbers, recompute claimed n
- skill://omp-plugin-audit-loop/references/verify-plan-not-already-upstream.md (references/verify-plan-not-already-upstream.md): Use when about to execute an approved plan on a shared or forked repo, to verify the upstream base is current and the planned work is not already merged or in a
- skill://omp-plugin-audit-loop/references/verify-pr-base-and-range.md (references/verify-pr-base-and-range.md): Use when opening or retargeting a pull request, after force-pushing one, or when its diff shows far more commits and files than authored: prove the base and com
- skill://omp-plugin-audit-loop/references/verify-prompt-pointer-reachability.md (references/verify-prompt-pointer-reachability.md): Use when auditing or mutation-guarding prompt dedup that replaces rules with cross-references and proving each pointer owner co-renders in the same composed pro
