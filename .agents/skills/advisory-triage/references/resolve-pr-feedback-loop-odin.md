---
name: resolve-pr-feedback-loop-odin
description: "Run resolve-pr-feedback rounds: fetch threads, triage, stdin replies, resolve; odin-plugin mirror sync; payload shape and post-push bot-comment checks for any repo"
---

Use when running resolve-pr-feedback rounds on the OutlineDriven/odin-claude-plugin PRs (scripts under `plugins/odin-git/skills/resolve-pr-feedback/scripts/`). The fetch, triage, reply, and verify sections also apply to any GitHub repo; step 7 (mirror sync, GATES.md) is odin-plugin only.

## Tool contract

- `get-pr-comments PR` payload lists **open/unresolved review threads only**. Once resolved, threads (and their replies) disappear from the payload. `threads: 0` means "nothing currently open", not "never reviewed".
- `reply-to-pr-thread THREAD_ID` takes the body on **stdin**, never as argv: `printf '%s' "body" | reply-to-pr-thread PRRT_...`. Passing argv fails with "No body provided on stdin" while `resolve-pr-thread` still succeeds, producing resolved-without-reply threads. Always reply first, resolve second, and check each reply call returned an `addPullRequestReviewThreadReply` JSON.
- To verify replies on resolved threads (invisible to `get-pr-comments`), use `get-thread-for-comment PR PRRC_...` with a reply comment id from the mutation response.

## Payload shape (jaq)

- Threads: `.review_threads[].node` with `id`, `path`, `line`, `originalLine`, `isOutdated`, `isResolved`; comments at `.node.comments.nodes[]` with `author.login`, `body`, `id`. Header dump: `jaq -r '.review_threads[].node | "\(.id) \(.path):\(.line // .originalLine) [\(.comments.nodes[0].author.login)] outdated=\(.isOutdated)"'`.
- `pr_comments` and `review_bodies` carry no usable timestamps or commit ids. For those, use `gh api repos/O/R/pulls/N/reviews --jq '.[] | "\(.id)\t\(.user.login)\t\(.state)\t\(.commit_id[:7])\t\(.submitted_at)"'` and `gh api repos/O/R/issues/N/comments --jq '... \(.created_at)\t\(.updated_at)'`.

## Loop sequence

1. Fetch. If a push just landed, expect the bots (cubic-dev-ai, qodo-code-review) to have opened threads on the NEW commits; a clean fetch taken before their run goes stale after your next push.
2. Triage every thread against ground truth: read the cited source, run the repro, check canonical upstream source for API claims. Decline with citations when wrong (e.g. spec + hardware-oracle evidence); fix what's real; answer either/or findings by taking their documented branch.
3. Reply (stdin) to every thread with disposition + commit sha + how it was verified.
4. Resolve each thread.
5. Verify: fresh fetch shows 0 open threads.
6. Gates (`just check`), commit, push, then re-fetch: the push itself can trigger the next bot round, so report after that fetch, not before.
7. (odin-plugin only) Sync the Devin mirror with an explicit `--target /home/alpha/.claude/outline-driven-development` (the default target is absent from worktrees and the in-check gate skips vacuously), commit and push in the sibling repo, append the round line to `.outline/GATES.md`.

## Post-push completion check (any repo)

- `open_threads=0` is not the whole check. Bots also answer in review bodies and issue comments. Filter reviews by `commit_id` equal to the head; older-commit bodies are superseded.
- CodeRabbit edits its one summary issue comment in place: compare `updated_at` to the push time, then grep that body for "No actionable comments", "Merge Risk", and the "Pre-merge checks" table. Its `@coderabbitai ...` reply comment is only an acknowledgement. An APPROVED review on a later commit supersedes earlier CHANGES_REQUESTED reviews.
- Codex posts "Didn't find any major issues" with `Reviewed commit: <sha>`; check that sha is the head.
- Bots may auto-resolve their own outdated threads before you reply. Those vanish from the payload; reply to them by id anyway, so every thread carries a disposition.

## Commit hygiene inside the loop

- Fold a fix into the commit a reply cites only before posting that reply. After replies cite SHAs, add a new commit on top or amend only a commit no reply cites, so cited SHAs stay valid.
- Keep code comments, test doc comments, and the PR body consistent with declined-thread replies; reviewers and later bots read all three.
- Run the CI's exact gate list locally (read `.github/workflows/ci.yml`): `cargo test` misses clippy `-D warnings` and rustfmt. A `pnpm -r exec` gate leaves a root `node_modules/.pnpm-task-run-state-v1`; remove it before committing.

## Gotchas seen live

- Bot threads review your own fix commits; the next round's findings often sit in the code you just wrote.
- A fetch returning an empty `review_threads` array right after your pushes does not mean the bots approved: they run asynchronously, so re-fetch before declaring done.
- Judgment calls recur: E4M3 (`fp8_e4m3fn`) has no infinity (e15/m0-6 finite 256-448, only 0x7F is NaN); HF `kernels` `has_kernel(repo_id: str)` takes a repo id and `revision_or_version` raises without `version=`/`revision=`; cite `kernels/src/kernels/load.py` and `_versions.py` at main.

## Execution refinements (2026-09-27 round)

Mechanics that the two-round, 137-thread run proved.

- Scripts live at `.devin/skills/resolve/scripts/` inside the outline-driven-development checkout when the plugin path is absent; the marketplace cache also ships them at `~/.claude/plugins/cache/odin-marketplace/odin-git/<ver>/skills/resolve-pr-feedback/scripts/`. `get-pr-comments` needs an explicit `OWNER/REPO` second argument outside the repo cwd; it silently resolves to the cwd repo otherwise. `reply-to-pr-thread` and `resolve-pr-thread` take only the global thread node id.
- Post idempotently: parse reply drafts from files, then post only thread ids still present in a fresh `get-pr-comments` payload. Resolved threads vanish from payloads, so the still-open filter makes replays safe. Count unique thread ids mechanically; hand tallies drift.
- Delegated triage returns drafts, not truth. Apply every edit with exact-match replacement that fails loudly when the old string occurs zero or multiple times; never fuzzy-splice without reviewing the resulting diff hunk. Draft failure classes seen: prose specifications passed off as code (splicing them breaks syntax), non-contiguous composites presented as one old block, escaped template literals, doubled command substitutions, fence glues (` ```c#include `), duplicated sentence tails, and windows that eat adjacent content and fabricate lines.
- A NEW block can contain another edit's OLD string; re-running an applier over applied edits double-splices. Track applied state and assert each OLD is absent and each NEW present exactly once after application.
- Verdicts revise mid-round. When a reply is already posted for a verdict that later flips to fix, post a corrective reply on the resolved thread and let the fix carry the commit; reply "fixed at <sha>" for findings that were true at review time but landed after, never "declined".
- Derive fixes from history when drafts disagree: `git log -p` on the contested lines shows which contract is current, and the later fold wins. Date changelog relocations against the release dates before moving published notes.
- Rounds recur on your own fix commits (111 threads, then 26 on the fix PR, then zero). Include the newly opened PR in every verification fetch, and mirror-sync after each push wave with a fresh `.outline/GATES.md` line.
- Home-carrier gate failures (voice, carriers, mirror) share root causes: stale `~/.codex`/`~/.omp` carrier files, sandbox-denied repair, or a mirror stale after later commits. Re-run `sync-outline-skills --target <sibling>` before diagnosing the mirror gate; `sync-carriers` rewrites live harness config and may delete user sections, so leave that decision to the user.
- Long tool output truncates at 768 bytes per line; dump long text to files and verify with lengths and tails instead of display copies.
