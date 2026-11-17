---
name: recover-clobbered-concurrent-push
description: "Use after a force/lease push from a stale local base overwrites another writer's newer commits, or before any push onto a branch a concurrent writer may have moved: proves base currency with an ancestry gate, recovers dropped commits from GitHub's PR timeline by full SHA, and rebuilds the union."
---

A `--force-with-lease` push is blind to one failure: the lease proves the remote is exactly where you read it, never that your local base is current. A commit made on a stale base overwrites whatever the concurrent writer pushed in between.

Pre-push guard (mandatory on every push to a shared branch):
1. `git fetch origin <branch>`.
2. `REMOTE=$(git ls-remote origin refs/heads/<branch> | cut -f1)`.
3. `git merge-base --is-ancestor $REMOTE HEAD` must exit 0 (your HEAD contains the remote tip). If not, `git rebase --onto $REMOTE <old-base> HEAD` or cherry-pick your commits onto `$REMOTE` first.
4. Only then `git push --force-with-lease=refs/heads/<branch>:$REMOTE origin HEAD:refs/heads/<branch>`.

Recovery after a clobber (objects live on GitHub until GC, typically ~2 weeks):
1. Get the lost full SHAs from the PR timeline; REST `/pulls/N/events` 404s, force-push history is GraphQL only:
   `gh api graphql -f query='query{repository(owner:"<o>",name:"<r>"){pullRequest(number:<N>){timelineItems(last:20,itemTypes:[HEAD_REF_FORCE_PUSHED_EVENT]){nodes{...on HeadRefForcePushedEvent{beforeCommit{oid}afterCommit{oid}createdAt}}}}}}'`
   The event whose `afterCommit` is your push has `beforeCommit` = the tip you overwrote. Note also any earlier force events whose lineage your base lacks (a plain fast-forward emits no event: diff the consecutive events' after/before pairs to spot gaps).
2. `git fetch origin <full-sha-1> <full-sha-2>` — GitHub serves unreachable objects by full SHA (short SHAs are refused: "couldn't find remote ref").
3. In the affected worktree: `git reset --hard <newest-lost-sha>`, then cherry-pick your own commit(s) onto it (conflicts are the two writers' true overlap; resolve normally).
4. Verify the union's content markers (grep counts of both writers' distinctive lines) before pushing with the guard above (lease = the SHA you yourself last pushed).

Disclose the clobber and the recovery in the session record; add the guard to the repo's push checklist. Never "restore" by guessing content — the lost commits' own diffs are the only truth.
