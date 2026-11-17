---
name: merge-parallel-agent-branches
description: 'Use when merging or cherry-picking parallel worktree or background agent branches whose agents amend their commit after first sighting: wait for the final hash, then reconcile a stale merge by applying the computed tip delta with `git apply --index`. Not for resolving review threads across many PRs.'
---

# Merge parallel agent branches only at the verified final hash

Worktree-isolated background agents typically produce one commit and then amend it after the fact to fold in review fixes. The commit count stays 1 while content and hash change, so merging at first sighting ships the pre-amend content and loses the fixes.

## Procedure

1. Do not merge on first commit sighting. Seeing a commit count past base is not a completion signal, because the tip content may still change via amend.
2. Wait for the agent's completion notification. That payload reports the final commit hash plus a summary, and merging happens only after it arrives.
3. When no notification arrives, such as an agent parked, a lost notification, or a branch gone quiet, never merge on silence. Obtain the final hash another way from the agent's status or transcript (`history://<id>`, `agent://<id>`) or by asking the agent over the coordination channel. Proceed only once a verifiable final hash is held.
4. Verify before trusting: confirm the branch tip's hash equals the final hash before merging.
5. Reconcile an already-made early merge by recomputing the delta between the two agent tips, not between the early pick and the branch:
   - Preconditions: the integrator `HEAD` is still the early merge commit and the index and worktree are clean. If not, stop and reconcile by hand, because otherwise unrelated staged or committed work folds into the amend or the wrong tip gets rewritten.
   - `git diff <stale-agent-tip> <final-agent-tip>` gives the exact delta the amend added. Diffing the pick against the branch tip can include unrelated target-branch or other-agent changes and would wrongly drop them.
   - `git apply --index <patch>` then `git commit --amend`. The `--index` is required. A plain `git apply` updates only the working tree, so a following `git commit --amend` reuses the old index and silently omits the recovered delta.
6. Prefer `git apply --index` of a computed delta over reset or checkout repair. A write-guard layer commonly blocks `git reset --hard`, `git checkout <ref> -- <path>`, and `git worktree remove --force` on a clean tree. Reset-based fixups fail, while applying a computed patch does not trip those guards.

## Traps

- Merge looks successful but ships stale: the commit is there and tests may pass against the old content, while the amend's fixes are missing. The completion notification or a verified final hash is the only reliable final marker.
- Recovery omits the delta: `git apply` without `--index` leaves the old index in place and the amend reuses it, reproducing exactly the looks-done-ships-stale failure.

## Verify

`git rev-parse <branch-tip>` equals the final reported hash before merging, and after reconciliation `git diff <final-agent-tip> HEAD` is empty for the agent's files.
