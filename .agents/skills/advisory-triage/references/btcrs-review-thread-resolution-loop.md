---
name: btcrs-review-thread-resolution-loop
description: "Resolve review threads across gosuda/bitcoin-rs PRs: verdict adjudication, reply IDs, push targets, traps."
---

# bitcoin-rs review-thread resolution loop

## Loop
1. Fetch unresolved threads per PR via GraphQL `reviewThreads(first:100){nodes{id isResolved comments(first:1){nodes{databaseId author{login} path originalLine}}}}` — never reuse a stale digest of comment IDs.
2. Adjudicate each finding against the worktree code at the PR head before acting: quote the literal code for FAILS verdicts; HOLDS gets a fix.
3. Work in `.outline/worktree/pr<N>` at detached HEAD equal to `headRefOid`; push `HEAD:refs/heads/<branch>` to `headRepositoryOwner` repo (forks like DPS0340 need `https://github.com/DPS0340/bitcoin-rs`, upstream heads push to gosuda).
4. Reply with `gh api repos/gosuda/bitcoin-rs/pulls/<pr>/comments/<commentDatabaseId>/replies -F body=@file` — one reply per thread, blockquote opening, cite landing SHA. REST `pulls/comments` 404s mean the ID list is stale, not the thread.
5. Resolve via GraphQL `resolveReviewThread(threadId: PRRT_…)`.
6. Re-run the thread query; bots (cubic, greptile, amazon-q) reopen threads on each pushed head. Loop until census is stable at 0 and checks green.

## Gates
- Run all gates unmasked from the worktree (`cwd` param or `git -C`; bare `cd` can fail with `__zsh_like_cd`): `cargo clippy -p <crate> --all-targets -- -D warnings; echo "EXIT=$?"` with `;` separators — pipelines like `| tail` mask failures.
- `cargo test -p <crate> --lib`, `cargo fmt --check`. Mutation-verify every new test (revert fix → red → restore → green).
- `git commit` per concern: code+tests separate from docs/contracts edits.
- Commit message: imperative subject + "Review: PR #<n> <file>:<line>" trailer; no em dash.

## Traps
- `git push`/`rev-parse` run in the main checkout, not the worktree, produce misleading non-fast-forward rejections and huge diffs — always confirm `cwd`.
- A stale flag cleared mid-send loses announcements to session replacements; p2p uses `announcement_epoch` + `is_current` + hook arming (see #1666).
- Effective-fee-rate in packages: per-row over the member's `effective_includes` set using `modified_fee_for`, fail-closed (`Option<Vec>`) — never aggregate or `unwrap_or(base_fee)` (see #1667).
- Skipped CI checks are conditional-job skips, not failures; report separately.
