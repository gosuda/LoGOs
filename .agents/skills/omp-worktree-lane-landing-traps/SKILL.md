---
name: omp-worktree-lane-landing-traps
description: "Use when orchestrating omp task subagents in per-lane git worktrees and landing their commits through a pre-commit gate: stray edits in the main checkout, replaced lanes that keep running, a hook-bypass variable that leaks into landing, and lint found only at the gate."
---

# Worktree lane landing traps in omp

Use this when a parent agent dispatches `task` subagents into per-lane git worktrees and then cherry-picks their commits through a pre-commit gate. Each trap below was observed, with its symptom and its fix.

## 1. Lane file tools write into the main checkout

Symptom: the main checkout shows modified files that no parent command touched. A lane reports its own worktree clean, or reports "another lane's edits" in main.

Cause: a subagent's `read`, `edit`, `write`, `grep` and `find` resolve a relative path against the session's main checkout, not the lane's worktree. The `[PATH#TAG]` header inside an `edit` input counts as a path. A bash call without `cwd` also runs in the main checkout, so a `git commit` there creates a stray commit on main's HEAD.

Fix:

1. Put this in the shared `context` of every dispatch: use absolute paths under the lane's worktree in every file tool, including the `[PATH#TAG]` header of an edit, and pass the worktree as `cwd` to every bash call, git included.
2. Never land in the main checkout. Create one dedicated `landing` worktree and cherry-pick there. Lanes cannot taint it, because they do not know its path.
3. To move stray edits back to a lane, save them with `git --no-pager diff --no-ext-diff > file.patch`. A plain `git diff` can print difftastic output, which `git apply` rejects. Then restore main and tell the lane to `git apply` the patch in its worktree.
4. To find the writer, search the lane session logs (`<session dir>/<LaneName>.jsonl`) for the main-checkout path of the dirty file.

## 2. A killed lane keeps running

Symptom: after `write proc://<Lane>/kill`, `read proc://` shows the job as `cancelled` and a second row for the same name as `running`. A replacement lane in the same worktree reports duplicate or interleaved commits and stops to ask who owns the worktree.

Cause: the first kill cancels the background job. The agent session survives until a second kill, which reports "killed session, dropped registration".

Fix:

1. Kill, then read `proc://`, and kill again until no row for that name says `running`.
2. Only then dispatch the replacement into the same worktree.
3. Say in the replacement brief that it is the only agent in its worktree and must not stop to ask about ownership.
4. Check the worktree for commits or dirty files the old lane left, and reset or hand them over on purpose.

## 3. The hook-bypass variable leaks into landing

Symptom: several gated landings finish in a few seconds when one gate takes minutes.

Cause: `export LEFTHOOK=0` in one bash call persists in the session shell. Later landing commits skip the pre-commit hook without any error.

Fix:

1. Set the bypass only per command or in a subprocess environment, never with `export`.
2. In the landing script, commit with `env -u LEFTHOOK -u LEFTHOOK_EXCLUDE git commit ...`.
3. After the commit, assert that the gate log contains the hook's trace, that `HEAD~1` is the previous tip, that the committed tree equals the staged tree, and that `git status --porcelain` is empty.
4. If ungated commits landed, reset to the last gated commit and land them again.

## 4. Lint surfaces only at the gate

Symptom: a lane's package tests pass, and the landing gate fails on complexity, shadowed variables or format.

Fix: let each lane run the project's linter on only its changed packages before it commits, and state the limits in the brief. The parent re-runs that linter per lane before queueing the commits. Two linter runs at once can fail with "parallel golangci-lint is running"; rerun it.

## 5. Before the serial landing

1. Replay each lane's fail-first evidence yourself: check out the parent version of the production files, run the new tests, expect red, restore.
2. Cherry-pick the whole queue with the hook off in a throwaway `preview` worktree. This finds cross-lane conflicts and build breaks before any gate time is spent.
3. A gate failure in a test the commit does not touch, on a loaded host, gets one retry. Record the first failure in a log file; do not retry silently.
4. Keep the queue (row, step, commit, worktree, evidence, open deviations) in a file under the repository's ignored scratch directory, not only in chat.
