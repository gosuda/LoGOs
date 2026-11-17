---
name: oh-my-pi-upstream-cross-fork-execution
description: 'Use when proposing, verifying, publishing, or resolving review on `oh-my-pi` cross-fork pull requests from `metaphorics/oh-my-pi` to `can1357/oh-my-pi`, as a single pull request or parallel atomic-unit campaigns. Not for issue-only work. Use propose-omp-upstream-issue.'
---

# Execute `oh-my-pi` changes across the fork boundary

The repository's AGENTS.md commit rule applies: proposing a pull request, or committing and pushing, is the explicit request to commit. For a standalone issue with no pull request, use `propose-omp-upstream-issue` instead, because the issue-only path omits any pull request reference.

## Procedure

1. `origin` is `https://github.com/metaphorics/oh-my-pi`, the writable fork, with `gh` auth as `metaphorics`.
2. `upstream` is `https://github.com/can1357/oh-my-pi`, the canonical repository with no direct pushes. `viewerPermission: READ` means fork mode.
3. Push to the fork by URL, and open pull requests in `can1357/oh-my-pi` with `--base main --head metaphorics:<branch>`.
4. Local `main` normally tracks `upstream/main`, so ahead of `origin/main` means the fork is behind, not a wrong base:
   ```bash
   git fetch upstream --quiet
   git rev-list --left-right --count HEAD...upstream/main   # expect 0 0 when local == upstream
   git merge-base --is-ancestor <campaign-base> upstream/main
   ```

   A green campaign-head check alone is insufficient: upstream may have moved, and every unit needs checking against current `upstream/main`.

## Prepare a single pull request

1. Branch with `git checkout -b <type>/<short-slug>`.
2. Commit atomically as `<type>(scope): <past-tense description>`, for example `refactor(omp-rpc): imported X from owner`, with a configured identity, a concise body, and no `Op:` or `Co-Authored-By` trailers.
3. Stage hunks separately when two concerns share a file, disabling the external diff driver:
   ```bash
   printf 'y\ny\nn\nn\n' | GIT_PAGER=cat GIT_EXTERNAL_DIFF= git -c diff.external= -c interactive.diffFilter= add -p <file>
   git -c diff.external= diff --no-ext-diff <file>
   git -c diff.external= diff --cached --no-ext-diff --stat
   ```
4. After all commits, compare `git -c diff.external= diff --no-ext-diff --stat upstream/main..HEAD` against the original change.
5. Bootstrap Python changes locally, because CI has no Python job:
   ```bash
   uv venv .venv
   uv pip install --python .venv/bin/python -e python/omp-rpc -e 'python/robomp[dev]'
   .venv/bin/python -m pytest -q python/omp-rpc/tests python/robomp/tests
   .venv/bin/python -m ruff check <touched files>
   ```

   Pre-existing `ruff format --check` debt in the affected files is not bundled into a behavioral change. Record it in the pull request.

## Verify every unit on current upstream/main

1. Use one isolated worktree and one unique branch per unit:
   ```bash
   git worktree add --detach /tmp/omp-u-<UNIT> upstream/main
   cd /tmp/omp-u-<UNIT>
   bun install
   ```
2. Create the unit branch and cherry-pick commits in order:
   ```bash
   git switch -c <type>/<unit-slug>
   git cherry-pick <commit-1> <commit-2> ...
   ```

   Resolve only unambiguous context or import drift, or an upstream-adjacent `await`, and abort and report when ambiguous. For a modify/delete on a file owned by another unit and absent on main, `git rm` it.
3. Gate with exit 0, watching for `Exited with code` and `error`:
   ```bash
   bun check
   ```

   `bun run check:ts` is the TS form, and `bun check` runs both. For biome drift, run `biome check --write` on unit files, amend, and re-run `bun check`.
4. Build native code before tests:
   ```bash
   bun --cwd=packages/natives run build
   bun test <focused files>
   ```

   Smoke one bench with `bun run packages/.../<bench>.bench.ts`. When a focused test fails, use `branch-diff-base-triage`: rerun on pristine `upstream/main`. A failure there is inherited, so disclose it.
5. Strip internal labels such as `WS-*` and `Workstream` from comments, headers, and `describe(...)` strings. Do not rewrite benchmark `console.log` output, because the harness parses it. `ts-debug` is for authored code. Re-run `bun check` after any label amendment, because template-literal edits break only at type-check time.
6. Push the verified unit branch:
   ```bash
   git push https://github.com/metaphorics/oh-my-pi <branch>:refs/heads/<branch>
   ```

   Record unit, branch, head SHA, and all check, test, and push results.

## Worktree and install hazards

- `/tmp` may run out of inodes while retaining free bytes, with `df -i` showing zero free. Do not delete shared `/tmp/pi-sdk-home-*` directories. Move the worktree home and repair:
  ```bash
  mv /tmp/omp-u-<UNIT> "$HOME/omp-u-<UNIT>"
  git worktree repair
  ```
- Alternatively symlink dependencies to a real-filesystem target ending in `node_modules`, for example `$HOME/.omp-nm/omp-u-<UNIT>/node_modules`. Otherwise Bun resolves by realpath, and `react` and `scheduler` can fail during `gen:tool-views`.
- In fork mode, flatten every unit onto canonical `main`, because cross-fork stacked pull requests cannot use a fork branch as base. Publish only the primary commit per unit, and do not fold enforcement commits that would fail on current main while siblings are unlanded.

## Prepare public bodies

1. Use the public part of each `.outline/sdd/upstream-proposals/*.md`, splitting at `# Local publication notes`, and never paste the local-notes section.
2. Titles may appear as `**Title:**`, `## Title`, or a bare line after the header. Drafts wrapped in `## Body` lose that wrapper.
3. Remove `Fixes #ISSUE_NUMBER` from the initial pull request body until an issue number exists.
4. The pull request body states what and why, a per-commit table, exact verification results, and out-of-scope notes including pre-existing format debt. Mark only `bun check` and `Tested locally` as verified from the pushed tree. Leave `CHANGELOG` unchecked unless that commit touches it. When a unit removes a referenced benchmark, state that it ships in the measurement pull request.
5. Prepare titles in files or variables. Backticks in titles such as `/exit` or `convertToLlm` must never sit inside a double-quoted shell argument, because of command substitution risk. Under the harness use `read` and `write`, not `cat` with redirect or `sed` and `awk`.

## Publish cross-fork pull requests

1. Workers push branches concurrently, and the coordinator creates public objects only after all branch gates and body extraction succeed.
2. Authorization rule: a typed instruction to publish authorizes it in principle. An `ask` timeout auto-selection is not consent, so hold when the only go-ahead is an auto-selection and the user is absent. Do not re-ask once authorization and verification exist:
   ```bash
   git push -u origin <branch>
   gh pr create --repo can1357/oh-my-pi --base main --head metaphorics:<branch> \
     --title "<conventional title>" --body-file <public-pr-body>
   gh pr view <PR_NUMBER> --repo can1357/oh-my-pi \
     --json baseRefName,headRefName,isCrossRepository,commits,additions,deletions
   ```
3. Verify cross-repository: `baseRefName=main` and the expected fork head.
4. Route `feat`, `fix`, and `perf` through an issue and pull request pair, while `test`, `docs`, `style`, `refactor`, and `chore` are pull-request-only unless requested otherwise. For issue and pull request units, in order:
   1. Create the pull request with `--title` and `--body-file`, and capture its number.
   2. Create the issue from the issue body plus `Proposed fix: #M`, and capture the issue number.
   3. Insert `Fixes #N` before the first `^### ` header, and run `gh pr edit` with `--body-file`. `--body-file` replaces the entire body, so rewrite from the prepared public body rather than append.
5. Do not create public objects until per-branch checks are complete. Never claim the full test suite passed when named focused tests or inherited base failures are the evidence.

## Resolve unit pull request feedback

1. Feedback fixes belong on the branch backing each open unit pull request, not only the integration branch. Run one worktree per unit in parallel.
2. Make one fix commit per pull request, `fix(coding-agent): address PR review feedback (#NNNN)`, and run targeted tests. Never force-push a unit branch unless explicitly authorized.
3. Push and verify each fixed branch:
   ```bash
   git push https://github.com/metaphorics/oh-my-pi \
     refs/heads/<unit-branch>:refs/heads/<unit-branch>
   git ls-remote --heads https://github.com/metaphorics/oh-my-pi <unit-branch>
   gh pr list --repo can1357/oh-my-pi --author metaphorics \
     --json number,headRefName,headRefOid
   ```
4. Reply to each thread with `reply-to-pr-thread`, body on stdin, then resolve with `resolve-pr-thread THREAD_ID`. Re-run the comment fetcher with the pull request number first and the optional `OWNER/REPO` second, as in `get-pr-comments <N> can1357/oh-my-pi`, and require empty `review_threads`. Never pass `owner/repo pr`, because that order makes the pull request variable a string and breaks GraphQL.
5. Cherry-pick review-fix commits onto the integration branch and push, so local and fork integration are not stale. Integration is convenience, and unit pull request heads are the merge targets. Verify remote tips in the main repository tree with its linked `node_modules`. Missing modules in a bare detached worktree are an environment problem, not a test failure.

## Direct GraphQL fallback

1. Bypass with raw `gh api graphql` when the helper tools fail because the installed `gh` lacks `gh api --slurp`. Reply and resolve helpers use plain GraphQL and may continue. Substitute the owner, repo, pull request number, review id, and thread id in the calls below.
2. Expect an empty unresolved list:
   ```bash
   gh api graphql -f owner=OWNER -f repo=REPO -F pr=N -f query='
   query($owner:String!,$repo:String!,$pr:Int!){repository(owner:$owner,name:$repo){pullRequest(number:$pr){reviewThreads(first:100){nodes{id isResolved}}}}}' \
     | jq '[.data.repository.pullRequest.reviewThreads.nodes[]|select(.isResolved==false)]'
   ```
3. Map a `discussion_rNNN` comment to its thread id:
   ```bash
   gh api graphql -f owner=OWNER -f repo=REPO -F pr=N -f query='
   query($owner:String!,$repo:String!,$pr:Int!){repository(owner:$owner,name:$repo){pullRequest(number:$pr){reviewThreads(first:100){nodes{id comments(first:100){nodes{url}}}}}}}' \
     | jq -r '.data.repository.pullRequest.reviewThreads.nodes[]|select(.comments.nodes[]|.url|test("discussion_rNNN"))|.id'
   ```
4. Count pending draft reviews, expecting zero:
   ```bash
   gh api graphql -f owner=OWNER -f repo=REPO -F pr=N -f query='
   query($owner:String!,$repo:String!,$pr:Int!){repository(owner:$owner,name:$repo){pullRequest(number:$pr){reviews(first:50,states:[PENDING]){nodes{id}}}}}' \
     | jq '.data.repository.pullRequest.reviews.nodes | length'
   ```
5. Submit a pending review with `event: COMMENT` only. GitHub rejects self-`APPROVE` and self-`REQUEST_CHANGES`. Submission posts all draft comments atomically and does not reopen resolved threads. A `Can not submit a pending review` response means already submitted, and success carries `state: COMMENTED`:
   ```bash
   gh api graphql -f id="$RID" -f query='
   mutation($id:ID!){ submitPullRequestReview(input:{pullRequestReviewId:$id, event:COMMENT}){ pullRequestReview{ id state } } }'
   ```

   The reply returns a comment URL, and the resolve mutation must return `isResolved: true`:
   ```bash
   gh api graphql -f tid="$TID" -f body="your reply" -f query='
   mutation($tid:ID!,$body:String!){ addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$tid, body:$body}){ comment{ url } } }'

   gh api graphql -f tid="$TID" -f query='
   mutation($tid:ID!){ resolveReviewThread(input:{threadId:$tid}){ thread{ isResolved } } }'
   ```
6. When a pull request can exceed 100 threads, inspect `pageInfo.hasNextPage` and paginate. A later `APPROVED` can supersede an earlier `CHANGES_REQUESTED` from the same reviewer, while resolution stays per-thread via `isResolved`, not per-review.

## Verify

Every unit branch tip on the fork matches the recorded head SHA. Every open pull request reports `baseRefName=main` with the expected fork head. The comment fetcher reports empty `review_threads` after the last resolve.
