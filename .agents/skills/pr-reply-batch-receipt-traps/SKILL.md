---
name: pr-reply-batch-receipt-traps
description: "Use when posting an approved batch of GitHub PR review-thread replies or resolutions by script: scope of a terse approval, pre-flight census, a failed account check (anonymous rate-limit 403, lost gh login), receipt parsing, no blind retry after a failed parse, read-back proof, and the post-push check that the reviewer has seen the new head."
---

# Post a batch of PR thread replies without double posts

## Scope of the approval
- An approval names acts. "Push" covers pushes. "Post all replies" covers replies. Resolve a thread only when the approval says resolve. Edit a PR description only when the approval names it.
- A form that times out submits its defaults. That is not approval. Write nothing and report the staged set.
- Threads that arrive after staging are not in the approved set. List them as a new round.

## Pre-flight, right before the first write
1. `gh api user --jq .login` equals the wanted account. Run this command alone, not as the first command of a long chain: when it fails, the other checks in the chain do not run and you learn nothing about local state.
2. For each PR: the remote branch head equals the head you staged against, the local head is a fast-forward of it, and the tree is clean.
3. Re-run the thread census. Every staged thread is still open and has no new comment. Note the PR state: a PR can be merged between staging and posting, and a reply on a merged PR is still valid when the approval covers it.
4. When replies cite commits, push first and read the remote ref back, so that the cited commits exist.

## When the account check fails
- `API rate limit exceeded for <IP address>` with HTTP 403 names an IP address, not an account. The request was anonymous: the gh login is gone. It does not mean that the account used its quota.
- Confirm with two reads. `gh api rate_limit --jq '.resources | {core, graphql}'` does not count against the limit; `core.limit: 60` and `graphql.limit: 0` mean no credentials were sent (an authenticated token shows 5000). `gh auth status` then prints `You are not logged into any GitHub hosts`.
- Wait 60 seconds before the first read after a 403. Make each read once. Do not retry the failed command.
- Make no write. Do not try a push to "see if git still works": an HTTPS remote usually uses the same gh credential (`git config --get-all credential.https://github.com.helper` shows `gh auth git-credential`), and a failed authentication is a write attempt on the host.
- Do not create, copy, or substitute a credential. Report the three command results, the staged set (local heads, remote heads as last read, reply files, description file), and the one act the user must do: `gh auth login` as the wanted account.
- Record the stop in the durable record directory beside the staged replies, with `writes_done: []`, so that a later turn does not assume a partial batch.
- After the user logs in again, run the whole pre-flight again. The earlier census is stale.

## Posting
- Order of a full batch: push, read the remote ref back, replies, resolutions, description edit, read-back, census. Gate each stage on the stage before it.
- Call the reply and resolve scripts by full path and check that the path exists. A helper that builds the path from a variable breaks when the variable later points at another directory.
- The receipt is JSON and can span several lines. Parse the whole stdout. Do not parse the last line.
- Exit code 0 means the write happened, also when your parse fails. After a parse error with exit 0: stop, read the thread back, count your comments, record the URL, and continue with the next thread. Never rerun the same reply to "retry".
- Stop the batch on the first non-zero exit. Keep at least one second between writes.

## Read-back proof
- Per thread: exactly one comment by the account, and its body equals the staged text after newline normalisation. Check the resolved state against what was approved.
- Per push: the `old..new` line of git and the remote sha read back through the API.
- Per description edit: the live body equals the staged file. Then copy the staged file over the local copy of the live description and remove the staged file.
- Save push receipts and reply URLs in one file beside the staged replies.

## After the batch
- A push triggers automatic reviewers. Run the census again and report new threads with file, line, and title. Do not reply to them before triage and a new approval.
- Zero open threads right after a push is not a clean review. The reviewer needs minutes. Read `gh pr view <n> --repo <o>/<r> --json headRefOid,reviews` and compare the commit of the reviewer's last review with the new head. Your own replies appear there as reviews by your account on the new head, so filter by author. When the reviewer's last review is on an older commit, report "not reviewed at the new head yet", not "no findings". A stop rule that counts clean reviews counts only reviews on the current head.
- A PR description that names a commit in its validation section is stale after a new push. Say so; changing it is a separate write.
