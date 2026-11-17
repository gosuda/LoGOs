---
name: recover-lane-edit-artifacts
description: "Use when a delegated lane's tree shows unexplained compile errors, unstaged residue, or harness literals in source after edit-tool or ast_edit work: separates interceptor artifacts, xd://reject snapshot residue, and session-root path leakage from real defects before re-diagnosing."
---

Use when a subagent-implemented lane's worktree shows unexplained compile errors, unstaged residue, or suspicious literals in source after an edit-tool or ast_edit wave. Distinguishes harness corruption from real code defects before any re-diagnosis.

## The three corruption classes

1. **Interceptor artifact in source.** An edit can leave a harness literal such as `__omp_shell("...")` in Rust source where a call belongs. It surfaces as E0425 (unknown function) plus a syntax error on a string literal. Detection: `grep -n '__omp_\|__omp_shell' <changed files>` before yielding a lane. A call-site audit that counts parentheses does not see inside string literals, so it cannot catch this. Recovery: rewrite the line to the intended call (usually an `assert!` reconstructed from its sibling asserts and message string).

2. **xd://reject snapshot residue.** Rejecting an ast_edit proposal reverts its files to pre-edit snapshots. If a worker mixed ast_edit staging with hand edits in one window, the rejection leaves reverted copies as unstaged changes on top of correct commits. Detection: `git diff --no-ext-diff --stat` shows unstaged churn in files the lane's commits already changed. Recovery: compare `git diff --stat <base>..HEAD` (committed) against the worker's reported totals. They match exactly -> the work is committed and the unstaged delta is residue: `git checkout -- .` is safe. They do NOT match -> the residue contains real uncommitted work: copy it aside first, fold it into its owning commit, then clean the tree. NEVER blanket-revert before this comparison.

3. **Session-root path leakage.** edit/write tools resolve relative paths at the session root (the main checkout), not the worker's worktree, regardless of any bash cd. Detection: `git status --porcelain` in the main checkout shows files no lane owns. Recovery: snapshot the leaked file (it may be the only copy — the worker's worktree can be empty of it), hand the snapshot to the owning worker, restore main from HEAD only after the copy exists. The main checkout's end state must equal its user baseline exactly.

## Gate-coverage traps that hide the above

- `cargo check --all-targets` can pass while the workspace kernel-free profile fails: test-cfg imports cover every test build while the plain lib build goes unchecked. The orchestrator gate runs `scripts/ci-pr.sh clippy` (all profiles) exactly for this.
- `--message-format=short` errors begin with the file path, not `error`; grep `: error:` unanchored. A `grep '^error'` on short output shows only the summary line and hides every real error.
- A "1 previous error" summary with no visible error means the grep, not the code, is wrong.

## Attribution order

1. Snapshot state (main checkout status, worktree status, both diffstats).
2. Separate corruption from work (the committed-diffstat comparison above).
3. Restore/repair the corruption.
4. Re-run the gate; only then judge the remaining failures as code defects.
5. Record the class in the campaign ledger; the same wave will hit it again.
