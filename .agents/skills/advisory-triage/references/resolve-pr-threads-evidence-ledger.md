---
name: resolve-pr-threads-evidence-ledger
description: "Resolve GitHub PR review threads at scale: per-thread verdicts, commit-cited replies, GraphQL resolve, and harness traps"
---

# Resolve PR review threads with an evidence ledger

For campaigns that answer many bot review threads on GitHub PRs (cubic, greptile, coderabbit, amazon-q).

## Verdicts
- Give every live thread one of: HOLDS (fix + commit), ALREADY-FIXED (cite the commit at current head), FAILS (reply-only with literal code quotes that refute the premise). Never reply "won't fix" without a literal refutation.
- Bot findings collapse on literal code quotes most of the time; verify against the worktree, not the digest.

## Reply format
- Open with a blockquote of the finding's core sentence, then one short paragraph citing the landing commit SHA and the file:line or test name that proves the disposition.
- No em dashes in any authored prose (replies, commit messages, doc edits).

## API mechanics
- Reply: `gh api repos/<o>/<r>/pulls/<pr>/comments/<id>/replies -F body=@file` — the comment id is the first comment's `databaseId` in the thread.
- Resolve: GraphQL `resolveReviewThread(input:{threadId:"PRRT_..."})`.
- Fetch live threads: GraphQL `reviewThreads(first:100){nodes{id isResolved comments(first:1){nodes{databaseId author{login} path originalLine}}}}`. Digest-time comment ids go stale between rounds; refetch before replying.
- New bot review runs land on every push: recount unresolved threads after each push, never assume a resolved PR stays resolved.
- Single PR per graphql query; combined multi-pr aliases can return null.

## Pushing
- Confirm `gh pr view <pr> --json headRepositoryOwner` first: same-repo head → push to upstream; fork head → push to the fork URL directly. `maintainerCanModify=false` on a same-repo PR is advisory; upstream push access suffices.
- After push, verify `headRefOid` equals the pushed SHA (`gh pr view --json headRefOid`).

## Harness traps (empirically observed)
- `pipeline | tail; echo $?` records tail's status: run gates unmasked or `set -o pipefail` before trusting an exit code.
- `cd` can fail with `command not found: __zsh_like_cd` and silently run in the wrong directory: pass the tool `cwd` param or use `git -C`, and confirm `pwd` when it matters.
- NEVER run `git fetch/push/log` from the main checkout when acting on a worktree branch; a stale FETCH_HEAD produced a false non-fast-forward diagnosis.
- New tests: mutation-verify (revert the fix, confirm red, restore). A stash that takes the test file too produces a "0 tests run" false-negative.
- Subagents on long scout/fix jobs stall mid-verification: bound the wait, then finish verification yourself from the transcript.

## Ledger
Keep per-PR digests and an outward-write ledger under `local://` (e.g. `pr<N>-threads.md`); never /tmp. The ledger answers "which commit closed which thread" when bots re-review.
