---
name: review-isolated-task-merge-commits
description: "Use when dispatching omp task subagents with isolated: true: the harness commits and merges each worker's branch itself, so the parent must review and reword those commits instead of staging changes."
---

# Review isolated task merge commits

An omp `task` run with `isolated: true` does not hand back an uncommitted diff. When the worker finishes, the harness commits its work on a branch `omp/task/<Name>` and merges it onto the parent's HEAD. The result carries a `<merge-summary>` line. This happens even when the brief says "do not commit".

## What to expect

- The parent tree stays clean while workers run. `git worktree list` does not show the workers' trees. Check isolation with `git status --short` on the parent, not with the worktree list.
- A finished isolated agent cannot be messaged or resumed. Send every extra constraint while it is still running (`write agent://<Name>`).
- Uncommitted parent edits are not in the worker's tree. Commit prerequisites before dispatch.
- One slice lands as one commit. Per-concern commits inside a slice are not available this way; size the slices to one concern, or accept one commit per slice.

## After each merge

1. `git --no-pager log -1 --format='%an <%ae>%n%cn <%ce>%n%B' HEAD`: confirm the global identity and no agent trailer.
2. `git --no-pager show --stat --format= HEAD`: confirm only the slice's owned paths changed.
3. Spot-check the worker's factual claims against the tree before trusting the report.
4. Reword the subject and body to the repository convention with `git commit --amend -F -` while the commit is still HEAD and unpublished. Later slice merges stack on top without conflict.

## Brief wording

Tell workers "the harness commits your tree when you finish; leave the tree in its final state and do not create commits yourself". Do not promise the parent will stage their changes.
