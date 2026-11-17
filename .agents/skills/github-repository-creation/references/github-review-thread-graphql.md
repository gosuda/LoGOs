---
name: github-review-thread-graphql
description: Exact GraphQL mutations and pagination traps for replying to and resolving GitHub PR review threads via gh api graphql
---

# Reply and resolve GitHub PR review threads via gh api graphql

Use when a workflow must post replies to review threads and resolve them programmatically through the GitHub GraphQL API.

## Mutations that exist (verified 2026-10-23)

- Reply: `addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: "<id>", body: "..."})`
- Resolve: `resolveReviewThread(input: {threadId: "<id>"})`

`resolvePullRequestReviewThread` does NOT exist on the Mutation type, and `resolveReviewThread` does NOT accept `pullRequestReviewThreadId` (the argument is `threadId`). If the resolve call fails with `undefinedField`, introspect first:

```
gh api graphql -f query='query { __type(name: "Mutation") { fields(includeDeprecated: true) { name } } }'
```

## Thread IDs and pagination

Thread node IDs look like `PRRT_kwDOVOGZ-86vRRBZ`; match review threads by the last 8 characters of the ID when triage ledgers name suffixes.

Pagination traps:
- `reviewThreads(first: 100, after: "100")` with a numeric cursor is accepted but returns overlapping pages with `hasNextPage: true` forever. Use the real `pageInfo.endCursor` from the previous page, or walk pages in one script until `hasNextPage` is false.
- A pull request can carry well over 100 threads (117 seen); a single `first: 100` page silently misses threads.

## Posting safely

- Shell-quoting a body through `gh api graphql -f query=...` breaks on quotes and backticks. Encode the body with `json.dumps` in Python and interpolate the JSON literal into the mutation string, or write the whole mutation to a temp file and pass `-f query="$(cat file)"`.
- For top-level PR comments, use `gh pr comment --body-file` and verify the posted body through the API afterward; backticks inside a double-quoted `--body` execute as command substitution and silently lose text.

## Batch pattern

Reply then resolve per thread, checking each response for the expected field before proceeding; on secondary rate limits, back off 20 seconds times the attempt. Post deliberately-open threads (design-lane findings) as replies only, without the resolve mutation. Re-survey after posting and count fresh unresolved threads to confirm convergence to the intended-open set.
