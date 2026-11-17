---
name: post-staged-pr-review-replies
description: 'Use when posting staged replies to PR review threads: re-verify head SHA and thread state, remap SHAs orphaned by a rebase, page oversized thread sets, and handle a concurrent author push. Not for an inline review. Use `publish-inline-pr-review`.'
---

# Post staged PR review replies

Approval covers the exact staged bytes. Every posting run keeps posted text identical to them and validates everything before the first mutation.

## Procedure

1. Re-verify before any mutation. State moves between approval and posting.
2. Check the head SHA. Query each PR's current `headRefOid` and require it to still start with the commit the replies cite. If it moved, stop and check the concurrent-session signature below.
   - mode remap-orphaned-SHAs: a moved head means staged texts may cite SHAs the rebase stranded. Before anything posts, map every old SHA to its new commit by commit subject (subjects survive a rebase, positions and SHAs do not), verify each mapping resolves, and rewrite the staged bodies. GitHub still resolves an orphaned SHA, but the reviewer lands on a commit absent from the PR: silent misinformation.
3. Check thread state. For every target thread, fetch `isResolved`, `isOutdated`, and the last comment's author and body. If the last comment already carries the staged text under the same account, the post already happened. Verify and report instead of duplicating.
   - mode triage-review-sources: fetch the `reviews` and top-level `comments` connections in the same pass. Review bodies carry findings that never became threads, and a failed-to-post batch is a separate review node.
   - mode triage-pending-decisions: after fetching, a thread whose only comment is the original reviewer comment is new. A thread with a substantive deferring reply is a pending decision, and a pending decision is not reprocessed. Strip `<details>` blocks (`🤖 Prompt for AI Agents`, `🧩 Analysis chain`) and HTML fingerprint comments before putting bodies into briefs.
   - Treat `isOutdated: true` as a moved hunk, not an addressed concern. Locate the construct by symbol name against current file state, never by the reported line.
4. Parse bodies from the staged file at runtime. Never retype them into the posting script. Each `### PRRT_...` header carries the thread ID, and the body is the text after the blockquoted `> ` title line. Keyed parsing keeps posted text identical to approved text.
5. Confirm resolve authority separately. Posting a reply and flipping thread status are different authorities. Resolve only when the approval explicitly covers resolution, or ask.
   - mode central-dispositions: judge centrally with six dispositions: `fixed`, `fixed-differently`, `not-addressing` (cite current file:line evidence), `declined`, `replied`, and `needs-human`. Threads opened by bots verifying the fixes are `replied`; when resolution authority is granted, resolve them immediately.
   - mode fix-groups-and-push: fix in disjoint file groups, one commit per concern class, and push only fast-forward. If a push is rejected, fetch and inspect ancestry first. Rebase only unpushed local commits, and never rewrite the shared range.
   - Every reply must quote the original finding and name the landing commit SHA.
6. Post with the verified mutation, then resolve where authorized:

```graphql
mutation($tid: ID!, $body: String!) {
  addPullRequestReviewThreadReply(
    input: { pullRequestReviewThreadId: $tid, body: $body }
  ) { comment { id } }
}
```
   Run `gh api graphql -F query=@query.graphql -F tid=PRRT_... -F body=@reply.txt` (`@-` reads stdin; `-F` expands `@file`, plain `-f` does not). Long review-bot bodies die at exec with `Argument list too long` (E2BIG) when passed through argv: keep every payload out of argv. Resolve with `resolveReviewThread(input: {threadId: $tid}) { thread { id isResolved } }` under the same account, both mutations per thread.
7. Check the response body, not the exit status. `gh api graphql` exits 0 on GraphQL-level errors. Success requires parsing stdout as JSON with no `errors` key and the expected node present.
8. Batch the run. Parse thread id and body per thread, run the mutation per thread, and print `OK` or `FAIL` per thread id plus a failures list. On a verify-query failure, check whether the failure is only the slug or a field name before retrying anything.
9. Post-verify. Assert `isResolved == true` from the mutation response rather than assuming. Then re-fetch with pagination and confirm the remaining unresolved set is exactly the threads intended to stay open. Re-fetch each thread and confirm the last comment body and the resolved state match intent.
10. After the last push, re-run the unresolved-count query, not only once before it. Bots open new threads asynchronously after every push, and a fix commit can itself draw review. Treat those threads in the same disposition pipeline.

## Fork PRs resolve against the base repo

- A fork PR resolves only under the base owner in GraphQL `repository(owner: ...)`. Branches push to the fork owner while the PR lives on the upstream owner.
- `Could not resolve to a PullRequest with the number of N` against the push remote means the query hit the fork, not that the PR is gone.
- Replying is safe either way. `PRRT_` node IDs are global, so the reply mutation lands on the right thread even when the query slug is the fork.

## Concurrent-session collision

- Signature: head moved on the pre-post check or new commits touch the same files. A third signature is threads already resolved with the staged wording as the last comment. Another session or bot may have posted the exact staged replies between staging and approval.
- Abort the post. Never duplicate.
- Compare live bodies against staged texts normalized: strip blockquote title lines and rejoin hard 72-column wraps before comparing. Raw-byte comparison reports false mismatches from the staged file's line wrapping.
- Report which posts exist, with comment URLs, and that the head advanced.
- Leave the concurrent session's thread resolutions alone. Un-resolving is itself an unapproved status flip.
- If the moved head is the author's own fixes for the same findings, the fix-set adjudication belongs to `reconcile-concurrent-author-push`: abort the post here and hand the branch repair there. Never force-push from a posting run.

## Traps

- `addReviewThreadReply` does not exist. The field is `addPullRequestReviewThreadReply`, and the input key is `pullRequestReviewThreadId`, not `threadId`.
- A `thread` selection in the reply payload fails the whole mutation. Select `comment { id }` or `clientMutationId`.
- Order every script so all validation (slug, head SHA, thread state) runs before the first mutation call. A validation failure must leave zero side effects.
- A substantively valid finding with a wrong line number: grep the quoted fragment before rejecting.

## Verify

After the last push, a paginated re-fetch shows unresolved equal to the deliberately open `needs-human` threads. Every resolved thread carries a reply quoting its finding with the landing commit SHA. The post-verify re-fetch shows every thread carrying the staged body under the approved account. Resolution state matches the granted authority. The failure list is empty or explained.
