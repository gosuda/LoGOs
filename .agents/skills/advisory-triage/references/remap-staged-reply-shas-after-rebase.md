---
name: remap-staged-reply-shas-after-rebase
description: 'Use when staged PR review-thread replies cite commit SHAs and the branch was rebased, amended, or force-pushed before posting: remap every orphaned SHA to its replayed equivalent before anything posts. Not for composing the reply texts or for the posting run, where the remap is one step of `post-staged-pr-review-replies`. This skill owns the mapping mechanics when they are the problem.'
---

# Remap staged reply SHAs after a rebase

A staged reply of the form `Fixed in abc1234.` cites a commit that a later rebase or force-push strands. GitHub still resolves the orphaned SHA because it was pushed once, so the link renders normally while the commit is unreachable from the branch. A reviewer clicking it lands on a dangling commit that is not in the PR. Nothing warns, the replies post cleanly, and this is silent misinformation at the moment someone is asked to trust the accounting.

## Procedure

1. Detect the drift before posting. Ask whether the branch head changed since the texts were written: any rebase, amend, or `--force-with-lease` push means yes.
2. Build the map by subject, not by position. Commit subjects survive a rebase, positions and SHAs do not:

```bash
git -C <worktree> log --format='%h %s' <upstream-base>..HEAD
```

3. For each old SHA cited in the staged text, resolve its subject and find the new commit carrying that subject:

```python
subj = subprocess.run(["git","-C",wt,"log","-1","--format=%s",old_sha],
                      capture_output=True, text=True).stdout.strip()
```

   The old SHA stays readable locally because the reflog keeps it after it left the branch, which is what makes subject matching work.
4. Verify every mapping resolves. An `UNMATCHED` means the commit was squashed, dropped, or reworded. Stop and decide what the reply should say now rather than citing a commit that no longer exists in any form.
5. Rewrite, then post. Apply the map to every staged body before the first API call:

```python
for old, new in SHA_MAP.items():
    body = body.replace(old, new)
```

6. Dry-run first. Print the thread id, the resolve/reply-only disposition, and the first line of each body. Confirm the count matches the open threads the replies answer and that every rewritten SHA appears in the new history.

## Traps

- Short SHAs: if the staged text uses 10-char abbreviations, match that length, because a 7-char prefix can collide after a rebase adds commits.
- Cross-worktree lookup: `git -C <wt> log -1 <sha>` works from any worktree because the object store is shared. Do not assume a SHA is missing because the lookup used the wrong worktree.
- Replies already posted: comments stay editable through `PATCH /repos/{owner}/{repo}/pulls/comments/{id}`. Capture the `databaseId` of each posted comment so a bad citation can be corrected rather than left standing.
- Never skip the remap because GitHub still resolves the old SHA. Resolving is not the same as being in the PR. The reviewer is checking whether the fix is in the branch about to merge.

## Verify

Reconcile three numbers and refuse to post until they agree: open threads on the PRs, replies in the plan, and threads intentionally left silent. `open == planned + intentionally_silent`, where silent threads are maintainer calls and held positions. A mismatch means a thread arrived after the survey, so re-survey rather than posting a stale sweep, because new threads routinely land mid-campaign.
