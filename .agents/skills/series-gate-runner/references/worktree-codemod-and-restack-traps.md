---
name: worktree-codemod-and-restack-traps
description: "Use when running a codemod (ast_edit) or restacking stacked-lane branches across git worktrees in a multi-PR campaign: covers the ast_edit session-root path trap, the fixup fold-replay loss, cross-lane signature drift with full caller migration, and the worktree lease push."
---

## The traps (each cost a real incident)

### 1. ast_edit resolves relative paths against the session root, not the active worktree
A codemod with `paths: ["crates", "bin"]` rewrites the **session-root checkout** even when the last bash command ran in `.outline/pr-wt/<lane>` (the bash `cwd` param scopes only that command; tool path resolution does not follow it). This silently edits the user's main checkout.

- Verify ownership BEFORE trusting a codemod result: the compile in the target worktree is the oracle. If the compiler still fails on files the codemod claims fixed, the codemod hit another tree.
- Detect damage: `git status --short` in the session root; the only legitimate change there may be the user's own edit (e.g. ` M AGENTS.md`). Revert exactly the codemod's files with explicit `git checkout -- <11 paths>`, never a blanket restore.
- Do the migration in the worktree with `sed` run via bash whose `cwd` IS the worktree, or with the edit tool using absolute paths.

### 2. Range-limited sed over-deletes past its intended call
`sed '/call(/,/));/ { /pattern/d }'` can run past the call's real end and delete an argument from a following call. Symptoms: `E0061 this function takes N arguments but N-1 supplied` with every later argument mis-typed. Restore the deleted argument; the compiler names the file.

### 3. Fixup + autosquash replay can lose a rewrite
A `--fixup=<mid-series>` fold replays later commits on top; if those commits touch the same files, the replay may drop the fixup's content silently (no conflict). After every autosquash rebase, treat the gate as mandatory and never batch the rebase with the gate in one background job (the gate races the rebase and reports the pre-rebase tree).

### 4. Cross-lane signature drift after restack
Lanes built on old copies of their parents carry calls to signatures the current line changed (new parameters, flattened structs, renamed fields). The compile lists them one at a time. For each: find the sibling pattern in the current line (e.g. a test helper that wraps the new argument) and adapt at the site. When a fix DELETES a parameter (clean-cutover rule), migrate EVERY caller including tests, benches, and other crates — grep the constructor across `crates` and `bin`, not just the fix's own files.

### 5. Worktree lease push
`git push --force-with-lease` fails "stale info" in a worktree whose tracking ref went stale or was deleted by a fetch. Lease against the live tip explicitly:
`SHA=$(git ls-remote origin refs/heads/<b> | cut -f1) && git push --force-with-lease=refs/heads/<b>:$SHA origin <b>`

## The landing loop (per lane)
Commit-split by concern (fixups + autosquash for lint/fmt repairs found by the gate, each folded into its owning commit) -> restack onto the real published parent tip (drop synthetic bases and old-line copies; the PR diff must be only the lane's own commits) -> gate (fmt + ci-pr.sh-style clippy + per-crate nextest) -> lease-push -> reply threads with final SHAs -> consolidated comment. Gate lints worth folding rather than allowing: `doc_markdown` (backticks), `expect_used` (sibling `ok_or` + `?` form), `items_after_statements` (nested helper above statements), `too_many_lines` (extract a real unit, or a test-scope allow where the file already uses them), `suspicious_operation_groupings` (name the conditions).
