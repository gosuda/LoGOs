---
name: audit-review-thread-accounting
description: 'Use when declaring PR review feedback resolved on a bot-reviewed PR: count total, answered, and never-touched threads, diff against the intended-open map, and unresolve bot-flipped threads. CodeRabbit auto-resolves declined or unread threads on reply. Not for extracting hidden body findings: use `fetch-hidden-coderabbit-findings`.'
---

# Reconcile PR review-thread accounting

`isResolved` is not a record of what was addressed. On PRs reviewed by CodeRabbit and similar bots, the bot resolves a thread when a reply lands on it, regardless of what the reply said. Two silent consequences:

- A finding explicitly declined shows as resolved, so a rejected finding reads as handled.
- A finding posted while work was in progress can be resolved before it is ever read, and it never appears in the open-thread queue.

## Procedure

1. Never conclude from an open-thread count of zero. Reconcile three numbers:

```js
// Paginate first; the page cap and argv traps are the fetch skill's job.
const answered   = threads.filter(t => t.comments.nodes.some(c => c.author.login === ME));
const unanswered = threads.filter(t => !answered.includes(t));
// unanswered.length MUST be 0 before reporting the review as handled.
```

2. Query `comments(first: N) { nodes { author { login } } }` alongside `isResolved`. Filtering only on `isResolved` cannot detect either failure.
3. Reconcile against intent. Keep an explicit map of threads meant to stay open, each with its reason:

```js
const INTENDED_OPEN = { "PRRT_...": "declined: rustix is not a dependency", ... };
```

   Diff it against the live open set. A thread in the map that reports `isResolved: true` was flipped by the bot, not by the author of the map.
4. Unresolve a bot-flipped thread, then post a short note saying it was re-opened and not addressed. Without the note the next reader sees an open thread with a reply and no indication of why it is open:

```graphql
mutation($thread: ID!) { unresolveReviewThread(input: {threadId: $thread}) { thread { id isResolved } } }
```

   Assert `isResolved == false` from the response. The auto-resolve fires on reply, not continuously, so an unresolve made after the last reply to that thread is stable. Re-poll after a delay to confirm the state holds.
5. Do the unresolve pass last, after all replies are posted.
6. Report the count that was verified. Report total / answered / resolved / open, and list each open thread with its reason. A summary that says only "N resolved" is compatible with unread findings.

## Traps

- A one-thread gap between intended and actual looks plausible and hides. A one-thread difference is still unread feedback.
- Small counts make the reconciliation feel skippable. Both failure modes above hid behind a plausible open count.

## Verify

The report shows total == answered + never-touched, never-touched is zero, and every open thread matches an entry in the intended-open map.
