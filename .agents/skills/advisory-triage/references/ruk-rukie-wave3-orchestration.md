---
name: ruk-rukie-wave3-orchestration
description: "Orchestrate multi-wave review-fix-publish cycles across the ruk/rukie fork pair: classify PR threads, fan per-file fix lanes, gate, push, post replies."
---

# ruk/rukie review-wave orchestration

For the gosuda/ruk + gosuda/rukie fork pair under `/home/alpha/rewrite/git-renewed/{ruk,rukie}`.

## Sequence
1. Fetch open threads: `gh api graphql` reviewThreads(first:100) for the PR; save JSON snapshot to /tmp.
2. Classify per thread against `git diff <base>..HEAD -- <path>`: FIXED(<sha>) / NOT-INTRODUCED (diff didn't touch it; cite blame) / DISPUTED (premise false; cite file:line) / OPEN.
3. OPEN findings: fan `task` lanes grouped by FILE OWNERSHIP (never two lanes on one file). Worktree `git -C <repo> worktree add .outline/worktree/<name> <base>` detached; one commit per finding; no push/stash/repo-gates in lanes (compile-check only). `isolated: true` FAILS here ("Git repository not found") — always `isolated: false`.
4. Verify lane on its worktree (run the previously-failing targeted test), then cherry-pick onto the branch. Watch for stale CHERRY_PICK_HEAD (`git cherry-pick --quit`).
5. Gates: ruk = `cargo fmt --check` + `clippy -D warnings` + `nextest --workspace`; rukie = `make check`. Rerun FULL gate on the FINAL head after every pick batch; mask nothing (log to file, echo exit code).
6. Push (ruk→upstream=github.com/gosuda/ruk, rukie→origin=github.com/gosuda/rukie). Replies: GraphQL addPullRequestReviewThreadReply + resolveReviewThread, ~1.1s pacing, bodies staged in .outline/replies/<repo>-replies.md (`### <threadId>` / VERDICT / REPLY with `> quote` + fix evidence).

## Traps hit
- Lane deaths leave worktrees with uncommitted salvage: `git diff > salvage.patch` before pruning.
- commentcheck bans line comments incl `//nolint` → put gosec suppressions in .golangci.yml exclusions.
- `cd` via `__zsh_like_cd` alias breaks in bash tool → use `git -C`.
- Lane commits can carry wrong/duplicate subjects → map commit→finding by diff content before picking.
- Reviewer "still at HEAD" defect text must be REPLACED in replies (not just verdict line) or posts lie.
- make check catches govet fieldalignment — group int64 fields after strings, or before, per vet's optimal layout.
- Periodic cleanup: `.outline/scripts/clean-test-artifacts.sh` — allowlist-only worktree removal + narrow /tmp prefixes (`ruk-pin-*`, `ruktest*`, `rukie-test-*`) + `go clean -testcache`. NEVER remove worktrees by clean-status/ancestor heuristics (kills live lanes).
