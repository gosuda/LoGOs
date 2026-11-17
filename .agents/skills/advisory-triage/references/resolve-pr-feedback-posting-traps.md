---
name: resolve-pr-feedback-posting-traps
description: 'Use when running resolve-pr-feedback against a GitHub PR in this harness: the four script interfaces, PRRC/PRRT/PRC id mapping via get-thread-for-comment, and the five hard traps (in-band output truncation, post-mutation reply uncertainty, ask-timeout non-consent, unresolved-only fetch semantics, async bot re-review cycles), plus the fail-closed paced posting loop and fixer batching.'
---

# resolve-pr-feedback runbook (this harness)

Execution mechanics for the resolve-pr-feedback skill's four scripts and its
posting loop, learned from full multi-cycle runs. The skill owns judging and
dispositions; this runbook owns the plumbing and its traps.

## Script interfaces

- `scripts/get-pr-comments PR_NUMBER [OWNER/REPO]`: unresolved review threads
  + PR comments + review bodies as JSON. Run from inside the repo.
- `scripts/get-thread-for-comment PR_NUMBER COMMENT_NODE_ID [OWNER/REPO]`:
  returns the authoritative thread node id (PRRT_*) for one comment.
- `echo 'body' | scripts/reply-to-pr-thread THREAD_ID`: body on stdin.
- `scripts/resolve-pr-thread THREAD_ID`.

## ID model

`discussion_r<digits>` URL anchors are NOT node ids. Threads are `PRRT_*`,
comments are `PRRC_*` (may contain hyphens, e.g. `PRRC_...ych-W`; include
`-` in extraction regexes). Map comment -> thread with
`get-thread-for-comment <pr> <PRRC_...>` and use the RETURNED PRRT id for
reply and resolve; never trust an id copied from earlier output without this
check (compacted renders have mis-paired ids before).

## Hard traps

1. Output truncation: `get-pr-comments` output is huge; the harness
   truncates in-band ("lines truncated to 768 bytes", PNG compaction) and
   in-kernel regexes silently see partial JSON. Redirect to a file
   (`> /tmp/x.json`) and parse the file (jq/python), never the tool string.
2. Post-mutation uncertainty: a reply can LAND while the script exits
   non-zero (GraphQL "error executing your query" after the mutation).
   Never blind-retry a failed reply: fetch the thread and check for your
   comment first, or you double-post. Resume with resolve-only.
3. Ask timeouts are not consent: `ask` results reading "auto-selected
   after timeout" are NOT user decisions, especially for data-at-rest or
   evidence mutations. Keep the item open, say so once, re-ask explicitly
   at the summary. Two timeouts were discarded this way.
4. Unresolved-only fetch: `get-pr-comments` lists only UNRESOLVED
   threads; the list shrinking after resolutions is success. Counts are not
   a fixed inventory.
5. Async re-review cycles: every push triggers new bot reviews that file
   NEW threads minutes later (Codex: P1/P2 badges). Re-fetch after pushes
   and run another gate cycle; the done predicate re-opens per push.

## Posting loop (fail-closed, paced)

Per thread: verify id (`get-thread-for-comment`, require exact expected
match, stop on mismatch) -> reply (require exit 0 AND returned URL contains
OWNER/REPO and /pull/N) -> only then resolve. Sleep ~2s between mutations.
Feed bodies with `reply-to-pr-thread ID < body.md` (never `echo '...'`:
apostrophes and backticks garble). Stop the whole loop on first mutation
failure and report exactly what landed.

## Fixer dispatch

full-mode: judge centrally first, then dispatch fixers in groups of 4 (max
4 concurrent), one per file cluster (multiple same-file threads -> one
fixer, sequential). Fixers return verdict/feedback_id/reply_text/files/
reason; remind them the summary MUST include verdict and reply_text. Steer
in-flight fixers via `hub send` instead of editing their files (formatting
races). Verify security-guard fixes in the live tree after landing
(subagent advisors report transient mutation-window states as facts).

## Disposition discipline

Never bulk "acknowledge and resolve" bot threads: each finding is judged at
the gate against the code. Declines for evidence-archive artifacts use the
findings-material rationale (verbatim extracted product assets; the
redaction path with REDACTIONS.json covers identifying data only), not an
absolute immutability claim. Reply-list drafts live in a local:// artifact
kept current as verdicts flip.
