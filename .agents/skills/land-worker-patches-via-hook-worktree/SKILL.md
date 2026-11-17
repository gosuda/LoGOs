---
name: land-worker-patches-via-hook-worktree
description: "Use when many parallel subagents edit one dirty Go tree and each fix must land as its own hook-verified commit without committing other workers' half-edits."
---

# Land parallel worker fixes one concern per commit

Use a dedicated land worktree (e.g. `.outline/worktree/land`) that mirrors the branch tip, so the root tree can stay dirty with other workers' edits while each finished slice commits alone through the repo pre-commit hook.

## Two landing paths
- Whole files finished by one owner: rsync those paths from root into the land worktree, `go mod tidy`, `git add`, `git commit -F msg` (hook runs the full gate), `git -C ROOT update-ref refs/heads/<branch> <sha>`, `git -C ROOT reset -q`.
- Several concerns in one file: have the worker produce sequential patches against branch HEAD; apply each with `patch -p1` in the land worktree and commit one by one.
- Script both; trap ERR to `git reset -q --hard && git clean -fdq` in the land worktree and `git reset -q` in root, so a failed hook never leaves residue. Feed a list of `kind msg paths...` lines through one chain script that stops at the first failure.

## Worker brief rules that prevent rework
- Workers never commit, not even in scratch worktrees: the hook reformats files and contaminates patches.
- Patches: build in `git worktree add --detach /tmp/wt-X <branch>`, generate with `git diff --no-ext-diff --src-prefix=a/ --dst-prefix=b/` (repos with a difftastic diff driver or i/ w/ prefixes break `patch -p1` otherwise), verify each step builds and passes its tests, cumulative result byte-identical to root.
- Each worker runs gofmt, `golangci-lint run --allow-parallel-runners` (without the flag, parallel runs block the commit hook with "parallel golangci-lint is running"), and race tests on its own packages with its own `GOCACHE=/tmp/gocache-<slice>`; a shared cache gets thrashed or wiped by other sessions.
- Each patch ships with a `.msg` commit message file.

## Common failures
- Hook fails on lint in a test file: send the exact finding back to the owner, regenerate only the affected patch.
- Hook fails on a flaky test under load: rerun once; if it recurs, assign a flake triage agent (stray loopback probers and stdout/stderr ordering were real causes before) instead of retrying blindly.
- A later patch rejects because an earlier commit already contained its hunk: dry-run the remaining chain with `patch -f` and `golangci-lint fmt --diff` before a long landing run.
- Never commit the root tree while workers are still editing.
