---
name: github-repository-creation
description: "Use when the task is one of the GitHub API and repository operations procedures: Procedure uses GitHub GraphQL, pagination, Actions filters, PR metadata, or repository creation. Read the matching references/<slug>.md for the situation detail."
---

# Create a GitHub repository and push a local project

Two modes hinge on local git state: a fresh import with no history, and existing local history. Pick the mode from what is on disk, never a blended sequence.

## Procedure

1. Confirm authentication and access:
   ```bash
   gh auth status
   ```

   Confirm `gh` can reach the `owner` in `owner/name`, and confirm the target `owner/name` and its visibility, public or private.
2. Inspect local git state:
   ```bash
   git status --short --branch
   git remote -v
   git log --oneline --decorate --max-count=5
   ```
3. Treat missing remotes and missing remote repositories as distinct states. No local remote means add one after creation. A local remote whose remote repo is missing means create the repo, then reuse or correct the remote. Unrelated remote history means stop on a non-fast-forward rejection and never force-push without explicit authorization.
4. Run only on an explicit push request, and never invent a remote the user did not name.

## Fresh import mode

1. Write `.gitignore` first when absent. Cover the language plus `.venv/`, `__pycache__/`, `*.py[cod]`, `.pytest_cache/`, `.ruff_cache/`, build and dist dirs, IDE files, `.env` and `.env.local`, and any ephemeral run or output dir. Keep committed deliverables, such as `samples/`, out of the ignore set.
2. Stage explicit paths, never `git add .`. A blanket add sweeps in `.venv`, `output/`, and `__pycache__/`:
   ```sh
   git add .gitignore pyproject.toml src tests config samples ...
   ```
3. Run the leak guard before commit. It must print nothing:
   ```sh
   git diff --cached --name-only | grep -E '^(\.venv|output|__pycache__|\.pytest_cache|\.ruff_cache)/'
   ```

   Sanity-check the staged directory set and file count as well.
4. Commit on `main`. A first import is the exception to the do-not-push-the-default-branch rule, because that rule guards existing shared defaults, not a first import into a brand-new remote.
5. Create, wire, and push in one call:
   ```sh
   gh repo create <owner>/<name> --private --source=. --remote=origin --push
   ```

   This creates the repo, adds `origin`, and pushes `HEAD` to `main` with upstream tracking. Use `--public` only when the user explicitly asked for a public repo.

## Existing history mode

1. Create the repo with explicit owner, name, and visibility, passing all flags with no interactive prompts:
   ```bash
   gh repo create OWNER/REPO --public --description "DESCRIPTION"
   gh repo create OWNER/REPO --private --description "DESCRIPTION"
   ```
2. Configure the remote. Add `origin` when it does not exist:
   ```bash
   git remote add origin https://github.com/OWNER/REPO.git
   ```

   When `origin` points elsewhere, inspect first and replace only when the target is clear:
   ```bash
   git remote set-url origin https://github.com/OWNER/REPO.git
   ```
3. Push current HEAD to main with an explicit refspec:
   ```bash
   git push origin HEAD:refs/heads/main
   ```

   Never use `--force` or `--force-with-lease` unless the user explicitly authorizes force-push. A non-fast-forward rejection stops the push and gets reported. Pushing to `main` authorizes a normal push to `main`, not a force-push.

## Topics and verification

1. Add topics after the push lands:
   ```bash
   gh repo edit OWNER/REPO \
     --add-topic topic-one \
     --add-topic topic-two \
     --add-topic topic-three
   ```
2. Verify immediately:
   ```bash
   gh repo view OWNER/REPO --json repositoryTopics --jq '.repositoryTopics[].name'
   gh repo view OWNER/REPO --json nameWithOwner,visibility,defaultBranchRef,url
   git status --short --branch
   git remote -v
   ```

## Failure handling

- `Repository not found` during push: check `gh repo view OWNER/REPO`, and create the repo when the user asked for a new one.
- `gh repo view` fails but `gh repo list OWNER` works: the target repo is missing, so create it.
- Org API calls may need extra scopes. Prefer `gh repo view` and `gh repo list`.
- Non-fast-forward push rejection: stop. Do not rewrite remote history.

## Verify

The repo URL exists and the remote URL matches the created repo. Visibility matches the request. The default branch is present. The worktree is clean unless the task intentionally changed files. For a fresh import, `git status -sb` shows `## main...origin/main` clean.

## Absorbed situations

- skill://github-repository-creation/references/duplicate-search-before-defect-investigation.md (references/duplicate-search-before-defect-investigation.md): Use when turning a user-reported symptom into a tracker issue, to run `gh issue list` queries with multiple symptom phrasings before deep source investigation. 
- skill://github-repository-creation/references/gh-auth-status-inactive-account.md (references/gh-auth-status-inactive-account.md): Use when gh auth status exits nonzero despite a valid active account; distinguish stale inactive credentials from an actual authentication blocker.
---

# Diagn
- skill://github-repository-creation/references/gh-graphql-jq-pagination.md (references/gh-graphql-jq-pagination.md): Use when combining gh api graphql --paginate --slurp with jq and hitting "Argument list too long", double-nested page arrays, or "undefined filter" from def in 
- skill://github-repository-creation/references/gh-merge-queue-enqueue.md (references/gh-merge-queue-enqueue.md): Merge a PR when gh pr merge fails with \"Auto merge is not allowed\" because the base branch uses a GitHub merge queue ruleset."
---

# Merge-queue enqueue when
- skill://github-repository-creation/references/gh-merge-queue-self-approval.md (references/gh-merge-queue-self-approval.md): Merge a GitHub PR gated by a merge queue and required reviews when the gh token is the PR author
---

When `gh pr merge N --merge` fails with `Auto merge is not
- skill://github-repository-creation/references/gh-pr-body-rest-when-graphql-limited.md (references/gh-pr-body-rest-when-graphql-limited.md): Use when `gh pr edit --body-file` fails with `GraphQL: API rate limit already exceeded` while `gh api rate_limit` still shows remaining quota: patch the PR body
- skill://github-repository-creation/references/gh-pr-head-sync-lag.md (references/gh-pr-head-sync-lag.md): GitHub pull.head.sha lags ls-remote after pushing to a PR head branch; verify ref identity, not the stale SHA."
---

# GitHub PR head sync lag

After a successf
- skill://github-repository-creation/references/github-actions-filter-semantics.md (references/github-actions-filter-semantics.md): Verify GitHub Actions branch/tag/paths filter patterns (+ and ? are quantifiers, not fnmatch literals) before flagging or rewriting them"
---

Use when reviewin
- skill://github-repository-creation/references/github-review-thread-graphql.md (references/github-review-thread-graphql.md): Exact GraphQL mutations and pagination traps for replying to and resolving GitHub PR review threads via gh api graphql
---

# Reply and resolve GitHub PR review
- skill://github-repository-creation/references/pr-review-api-traps.md (references/pr-review-api-traps.md): GitHub API traps for PR review-thread replies/resolution: REST 404s on review-summary comments, replies endpoint, fork-PR check tiers, closed-PR resolution"
---
- skill://github-repository-creation/references/publish-inline-pr-review.md (references/publish-inline-pr-review.md): Use when publishing a code review as inline GitHub PR comments: pin the head SHA, recover swallowed subagent findings from the raw transcript, verify each findi
