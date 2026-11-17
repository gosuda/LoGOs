---
name: cross-pr-bot-review-sweep
description: "Sweep unresolved bot review threads across multiple GitHub PRs: verdict ledger, per-thread evidence replies, GraphQL resolve, worktree fixes, mutation-verified tests."
---

# Cross-PR bot-review sweep

Use when many PRs on one repo accumulate reviewer-bot threads (cubic, coderabbit, greptile, amazon-q) that need verdict, fix, reply, resolve.

## Order
1. GraphQL `reviewThreads` per PR (one PR per query; batched aliases have returned null). Record `PRRT_` id + comment `databaseId` + author + path:line per UNRESOLVED thread only; resolved ones need nothing.
2. Classify each thread: HOLDS (fix), ALREADY-FIXED (quote the fixing line at current head), FAILS (refute with literal code).
3. Refutation needs a quote of the contradicting code, not a claim. Declined findings get a rationale reply citing Core semantics or contract docs.
4. Fix in a worktree per PR (`<repo>/.outline/worktree/pr<N>`); one concern per commit, code commits separate from doc commits.
5. New tests MUST be mutation-verified: break the fix (minimal source mutation, never `git stash` the whole file — stash removes the test too), observe red, restore, observe green.
6. Gates unmasked: `cargo clippy -p <crate> --all-targets -- -D warnings; echo "CLIPPY=$?"` — never pipe to tail before `$?`. Same for fmt/test.

## Push/reply/resolve
- Push: `git push <remote> HEAD:refs/heads/<branch>`; check `headRepositoryOwner` first — fork PRs push to the fork remote, upstream-head PRs to upstream. `maintainerCanModify=false` still allows pushes when you hold upstream write access.
- Verify sync: `git ls-remote <remote> <branch>` equals worktree `rev-parse HEAD`.
- Reply: `gh api repos/<o>/<r>/pulls/<pr>/comments/<id>/replies -F body=@file`; open with a blockquote of the finding, cite the landing SHA. REST 404 "Parent comment not found" means the digest id is stale; refetch live ids via GraphQL.
- Resolve: `resolveReviewThread` mutation with the `PRRT_` id; then recount `unresolved=N/total` per PR.
- Bot re-reviews land after each push; re-census until 0 unresolved twice in a row, then wait for CI to settle on the final head (`gh pr checks`, pending/fail buckets; `--json` conflicts with `--watch`).

## Traps hit on gosuda/bitcoin-rs
- `cd <path> && ...` fails intermittently (`__zsh_like_cd` missing); always pass `cwd` to the bash tool or use `git -C`. A failed cd silently runs in the main checkout: wrong-HEAD pushes get non-fast-forward rejects and diffs balloon to hundreds of files.
- A flag-clear inside a lock can't see a disconnect between planning and write; use a generation counter snapshotted under the same lock (see `block_announce.rs` announcement_epoch).
- Bots reopen resolved-looking claims as new threads at line-referenced positions; re-verify against CURRENT file, not the earlier verdict.
- Keep durable ledgers in `local://pr<N>-threads.md`, never /tmp.
