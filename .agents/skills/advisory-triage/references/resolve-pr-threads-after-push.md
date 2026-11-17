---
name: resolve-pr-threads-after-push
description: "Post fix-citing replies to unresolved GitHub PR review threads and resolve them, with approval-gated write list, serial pacing, and zero-remaining verification."
---

# Resolve PR review threads after a push

Use when the fixes for live GitHub review threads are already committed locally and the user authorizes replying/resolving. Covers the full outward-write sequence safely.

## Preconditions
- Fixes for each thread verified in-tree (commit hashes mapped to threads).
- Branch pushed; remote tip == local tip.
- User authority for outward writes on the host.

## Steps
1. **Push** first: `git merge-base --is-ancestor <remote-ref> <branch>`; fast-forward if possible, else `--force-with-lease`. Confirm `git rev-parse upstream/<branch>` equals local tip.
2. **Get thread IDs**: `gh api graphql` with `reviewThreads(first:100){nodes{id isResolved comments(first:1){nodes{path line author{login}}}}}`. On a response missing `data`, print the raw `errors` field; never parse a failed response as thread data. Stop on auth or rate-limit errors.
3. **Count writes**: one reply + one `resolveReviewThread` per thread = 2 writes per thread. More than 5 total outward writes in a task → show the target and each reply text and get explicit list approval (per AGENTS.md). "Push and resolve" is not list approval.
4. **Draft replies** from the actual commit message/diff semantics: terse, cite the fix hash, say what changed and why it closes the finding. One reply per thread; edit rather than add comments.
5. **Execute serially**: `addPullRequestReviewThreadReply` then `resolveReviewThread`, one thread at a time, ≥1 s apart (e.g. `time.sleep(1.2)` between calls). Any 429, rate-limit/IP 403, or ToS warning halts all remaining writes on that host — report and stop, never route around.
6. **Verify zero remaining**: re-query the thread list, assert `unresolved == 0`, and report the count.

## Traps
- Do not resolve threads whose defect is not actually fixed on the pushed commit.
- Do not use `gh pr comment` for review threads — use the thread reply mutation.
- Keep replies plain text; no badges, no restating the finding.
- The `isResolved` check on a `resolveReviewThread` response is the receipt, not the HTTP status.
