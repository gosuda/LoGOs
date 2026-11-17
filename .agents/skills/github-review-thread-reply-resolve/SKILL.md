---
name: github-review-thread-reply-resolve
description: "Use when replying to and resolving GitHub PR review threads with gh after an approved fix, including reading dstack get-pr-comments census output."
---

# Reply to and resolve GitHub review threads with gh

Use this after a fix is pushed and the user approved the exact reply text and the resolution.

## Read the census

- `scripts/get-pr-comments <PR> OWNER/REPO` (in the resolve-pr-comments skill directory) prints JSON. Each entry in `review_threads` and `all_review_threads` is wrapped as `{node: {...}}`, so read `.review_threads[].node`. Top-level comments and review bodies can also be wrapped; read them with `(.node // .)`.
- Treat the census as complete only when `.coverage.complete` is `true`.
- Codex summary comments and `codex-review-receipt` review bodies are wrappers with no action. The findings are the thread comments.

## Post the reply

1. The census gives the comment's node ID (`PRRC_...`). The REST reply endpoint needs the numeric ID:
   `gh api graphql -f query='query{node(id:"PRRC_..."){... on PullRequestReviewComment{databaseId}}}' --jq .data.node.databaseId`
2. Write the approved body to a file, then post it:
   `gh api repos/OWNER/REPO/pulls/<PR>/comments/<databaseId>/replies -F body=@reply.txt`
3. The receipt is the returned JSON. Check that `body` equals the approved text exactly, `user.login` is the acting account, and `html_url` is present.

## Resolve the thread

- Resolve only after the reply receipt checks out:
  `gh api graphql -f query='mutation{resolveReviewThread(input:{threadId:"PRRT_..."}){thread{id isResolved}}}'`
- The receipt must have no `errors`, the expected thread `id`, and `isResolved: true`.
- Wait at least 1 s between writes to the same host.

## Push before replying

- Check that local HEAD equals the approved commit and that the remote ref (`git ls-remote origin refs/heads/<branch>`) equals the expected old OID.
- Push the explicit refspec `<sha>:refs/heads/<branch>`, never with force, and read the `old..new` line in the push output.

## Close the batch

- Run the census again and confirm `unresolved` is 0, or matches the set you intend to leave open.
- Confirm the PR's `headRefOid` equals the pushed commit.
