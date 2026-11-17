---
name: ledger-driven-review-write-pass
description: "Execute an approved PR review reply/resolve batch from a disposition ledger by diffing live thread state first, so already-resolved threads get a reply but no duplicate resolve."
---

# Ledger-driven review write pass

Use when an approved batch of PR replies and thread resolutions must be posted from a stored disposition ledger. A ledger is a snapshot: live thread state has usually moved. Diff first, then write.

## Preconditions

- The user approved the exact reply texts and the exact thread IDs. Approval of a preview file is not approval to post; require the explicit write approval.
- Each ledger row has `thread_id`, `rest_comment_id`, and `reply_draft`.
- Reply texts are posted verbatim. Never paraphrase, never regenerate them at post time.

## Procedure

1. Read the ledger and assert its shape before any network call: row count, no empty `reply_draft`, no missing `rest_comment_id`. Fail closed on any gap.

2. Query live resolution state for every thread in one call:

   ```
   query($ids:[ID!]!){ nodes(ids:$ids){ ... on PullRequestReviewThread { id isResolved } } }
   ```

   Pass it with `gh api graphql --input -`. Compare against the ledger's `is_resolved`.

3. Classify each row:

   | Live state | Action |
   |---|---|
   | unresolved | post reply, then resolve |
   | already resolved | post reply only, then re-read state and confirm it stayed resolved |
   | missing node | stop and report; do not guess |

   Skipping an already-resolved thread entirely leaves an approved reply unposted. Resolving it again is wasted and can error. Reply without resolve.

4. For each row, in ledger order:
   - POST the reply to `repos/<owner>/<repo>/pulls/<n>/comments/<rest_comment_id>/replies` with `-f body=...`.
   - Write the raw response to an evidence directory keyed by thread ID.
   - Sleep about 1 s.
   - Resolve with `resolveReviewThread` only when live state was unresolved, or when a post-reply re-read shows unresolved.
   - Record `reply_id`, `reply_url`, and `sha256(reply_text)` so the posted text is auditable against the approved text.

5. Stop at the first failure. Do not continue the batch and do not retry silently. A partial batch is a reportable outcome, not a success.

6. After the loop, re-read live state for the whole set and write it to evidence. Exit success only when every thread is resolved and every row is either posted-and-resolved or replied-and-already-resolved.

## Traps

- Ledger `is_resolved: false` is a snapshot claim, not live state. In practice some threads are already resolved by the author or another tool.
- A thread can be resolved while its reply is still approved but unposted. Resolution does not satisfy the reply requirement.
- Posting the same reply twice is visible to reviewers. Check whether a reply from the active account already exists before re-running a partially completed batch.
- The authenticated `gh` account may not be the human operator. Read `gh auth status` first and report the acting account in the execution record.
- Do not touch threads outside the approved set, including newer threads that appeared after the ledger snapshot.

## Output

An execution record with: row count, replies posted, threads resolved, already-resolved rows and how they were handled, live unresolved count after the run, and the evidence directory. State any preserved limits, such as excluded threads and forbidden force-pushes.
