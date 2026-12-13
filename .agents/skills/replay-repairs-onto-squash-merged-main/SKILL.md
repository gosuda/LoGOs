---
name: replay-repairs-onto-squash-merged-main
description: "Use when a PR was squash-merged with a local repair stack still based on its old head, and main may already hold parallel fixes; builds a follow-up PR with only the gaps, and keeps that pushed PR current with a moving main."
---

# Replay repairs onto a squash-merged main

Merging `origin/main` into the old stack conflicts everywhere, because the squash shares no history with it. Replaying the whole stack can overwrite fixes that another session pushed to the PR before the merge. Carry only what main still lacks.

## Procedure

1. Fetch. Read the squash body (`git show -s <squash>`) and `gh pr view <n> --json commits`. Extra commits from the same account mean parallel fixes. Check thread state with GraphQL `reviewThreads { isResolved isOutdated }`.
2. Pin the old tip: `git branch -f <name>-stack <tip>`. List your own commits: `git rev-list --first-parent --no-merges --reverse <old-pr-head>..<tip>`. Main's commits that came in through an earlier merge are not yours.
3. Classify each commit independently. Detach at `origin/main`, run `git cherry-pick <sha>`, record CLEAN, EMPTY, or CONFLICT, then `git cherry-pick --abort; git reset --hard origin/main; git clean -fdq`. EMPTY means main already has it.
4. For each CONFLICT or CLEAN commit, prove the gap against main's code before porting. Check out `origin/main`, overlay the commit's test files with `git checkout <stack> -- <test>`, then run `go vet` and `go test`. A compile error on a white-box helper proves nothing. Read main's code for that finding instead. Write a throwaway probe using only main's API.
5. Branch from main: `git checkout -B <follow-up> origin/main`. Cherry-pick the gaps. On a conflict where main's side is already right, run `git checkout --ours <file>` (ours is main's side during a cherry-pick). Check which side holds the guarded error handling before choosing.
6. Mutation-probe each new test. Revert only the fix, watch the test fail, restore. Make cached or expected values differ from what a fallback path would return, or the test cannot tell reuse from refetch.
7. Verify. The pre-commit hook runs the full verify on `git commit` and on `git cherry-pick --continue`, but not on a plain `git cherry-pick`. One green verify on the final tree covers earlier plain cherry-picks.
8. Fix a wrong commit message with `git branchless reword -m "..." <sha>`. It restacks descendants and keeps the tree, and no hook runs. Confirm with `git rev-parse HEAD^{tree}` before and after.
9. Before pushing, re-fetch main and rebase if it moved. Confirm no remote branch and no open PR for the head. Push with `git push -u origin HEAD`, then `gh pr create --body-file`. Read the PR back for state, head SHA, and body.

## After the PR is pushed: keep it current without rewriting

Never rebase or amend a pushed branch (no force-push). Fix review findings as new commits. Bring main in with `git merge origin/main`.

1. Trial first with `git merge-tree --write-tree --name-only HEAD origin/main`. A tree OID alone means clean. Do not read a diff against a HEAD that lacks the new main commit as "overlap".
2. On a real conflict, start `git merge --no-commit --no-ff origin/main`, read the stage 1/2/3 versions, and name each side's intent. When both sides fixed the same defect, keep main's version of the file if it is the larger fix, and delete your now-dead helper. Then `git commit` with a message naming both intents and the rationale. This commit runs the verify hook.
3. A clean merge auto-commits and does NOT run the lefthook pre-commit. Run `just verify` by hand on that exact tree before any push.
4. If verify is red, attribute it before touching code: `git worktree add --detach /tmp/mainwt origin/main`, run the same check there, then `git worktree remove --force /tmp/mainwt`. Red on pristine main means main is broken. Do not fix it inside the merge. Back out your unpushed merge with `git reset --keep <last-verified-sha>` (never `--hard`), push the verified head, and report the main break.
5. Main moves while you verify. A later non-overlapping main commit does not make the PR conflicting. Push the last green head instead of chasing main.
6. Pushing under `resolve-pr-comments` needs exact-text approval of refspec, expected remote OID, new head, and account. A timed-out `ask` is not consent; an explicit "yes" answer is. Validate OIDs and the acting account immediately before pushing, then read the remote ref back.
7. CI on GitHub-hosted runners can queue for an hour or more. That is a host limit, not a code result. Watch with `gh pr checks <n> --watch --fail-fast`, and do not re-run or re-trigger bots.

## Pitfalls

- Never `git add` blindly. Stage and commit by explicit paths (`git commit --only <paths>`), and check `git status` first.
- A timed-out `ask` form is not consent. An explicit user request naming the push and the PR is.
- Cut scope honestly: say which findings main already fixed, and which checks could not run, such as tests that skip without external clients.
- Do not `pkill -f 'gh pr checks <n>'` while another watcher you still want is running; it kills every match.
