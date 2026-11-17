---
name: worktree-conflict-scan
description: "Use when the task is one of the PR merge-conflict clearing procedures: Procedure clears merge conflicts across open or stacked PRs, including concurrent writers and stale mergeability. Read the matching references/<slug>.md for the situation detail."
---

Scan every registered worktree for conflict state before claiming "no conflicts". A multi-worktree stack (stacked PRs, per-target checkouts) can hold a conflict-stop in exactly one checkout while the rest look clean.

## The trap

`git worktree list` lines are `<sha> <path> [(description)]`. A `while read -r wt` loop captures the SHA as part of the path, every `git -C "$wt"` fails silently (stderr suppressed), and the scan reports "all clean" while having checked nothing. Always parse the porcelain form:

```
git -C <repo> worktree list --porcelain | sed -n 's/^worktree //p'
```

Verify the scan can detect a positive: a run whose per-worktree lines print each path is mandatory evidence; a run that prints only a summary line proved nothing.

## The scan

For each porcelain `worktree <path>`:

1. `gd=$(git -C "$wt" rev-parse --git-dir)` — the per-worktree git dir (a worktree has a `.git` file, not a directory).
2. Integration state: `rebase-merge/` or `rebase-apply/` under $gd = rebase stopped; `CHERRY_PICK_HEAD` = cherry-pick stopped; `MERGE_HEAD` = merge in progress. A `rebase-merge` dir with `stopped-sha` marks a conflict-stop inside a rebase.
3. Unmerged paths: `git -C "$wt" diff --name-only --diff-filter=U` (count and list each as `UU`-class evidence).

Output one line per worktree (`WT <path> state=... unmerged=N`), and list the unmerged files for any non-clean one.

## Reading the result

- Zero unmerged paths and no integration markers anywhere: the resolve-merge-conflicts trigger is NOT met; say so with the scan as evidence and stop.
- One worktree mid-rebase/merge with unmerged paths: that is the target; resolve per resolve-merge-conflicts (three-way context via `git show :1/:2/:3:<file>`, both sides' intents from their commit messages, per-hunk resolutions, `--continue`).
- A restack agent or subagent may own the integration: if the conflicted checkout belongs to a running worker, it is that worker's resolution to make; report the state rather than taking over mid-operation.

## Gotchas

- `git -C "$wt" rev-parse --git-dir` returns an absolute path or a path relative to the worktree; test marker files under that exact value.
- Worktrees created after the scan started are not covered; re-scan if workers spawn checkouts concurrently.
- A worktree whose branch was deleted externally shows stale refs but no conflict state; conflict scanning does not detect that class.

## Absorbed situations

- skill://worktree-conflict-scan/references/churn-resilient-pr-conflict-clearing/SKILL.md (references/churn-resilient-pr-conflict-clearing/SKILL.md): Resolving merge conflicts across GitHub PRs while concurrent writers churn branches: single-snapshot survey counting, merge-tree reproduce-first at exact OIDs, 
- skill://worktree-conflict-scan/references/delegated-merge-wave-parent-verification.md (references/delegated-merge-wave-parent-verification.md): Use after fanning out subagents to merge upstream main into multiple PR branches: parent-owned gates, conflict-survival audit, identity guard, and duplicate-def
- skill://worktree-conflict-scan/references/merge-stale-branch-past-deleted-subsystems.md (references/merge-stale-branch-past-deleted-subsystems.md): Use when merging a long-lived branch or PR whose base deleted whole crates, modules, or subsystems after the branch was cut, producing many modify/delete confli
- skill://worktree-conflict-scan/references/merge-two-reviewed-rewrites.md (references/merge-two-reviewed-rewrites.md): Resolve a merge where both branches independently rewrote the same subsystem under separate review; keep one side's reviewed shapes, port the other's intents, a
- skill://worktree-conflict-scan/references/pr-conflict-campaign-orchestration/SKILL.md (references/pr-conflict-campaign-orchestration/SKILL.md): Clearing merge conflicts across multiple open PRs concurrently (stacked chains, concurrent merges, workpool workers). Absorbs multi-PR conflict clearing campaig
- skill://worktree-conflict-scan/references/pr-stale-mergeability-recovery.md (references/pr-stale-mergeability-recovery.md): Use when a GitHub PR reports mergeable=CONFLICTING/DIRTY or UNKNOWN but the conflict state is doubted, when a survey contradicts a verified local merge proof, o
- skill://worktree-conflict-scan/references/pr-unknown-mergeability-local-proof.md (references/pr-unknown-mergeability-local-proof.md): Use when GitHub reports mergeable=UNKNOWN on a PR (stuck or delayed recompute) and a conflict verdict is needed before closing a conflict-clearing task: settle 
- skill://worktree-conflict-scan/references/reclassify-resolution-against-rebuilt-head.md (references/reclassify-resolution-against-rebuilt-head.md): Use when a concurrent writer rebuilds a PR branch under a completed local conflict-resolution (new head merges newer main or a new model), so the local resoluti
- skill://worktree-conflict-scan/references/resolve-pr-conflicts-under-concurrent-merges.md (references/resolve-pr-conflicts-under-concurrent-merges.md): Use when resolving merge conflicts across many stacked PRs while another tool or person concurrently merges and deletes branches: chain-ordered wave dispatch, l
- skill://worktree-conflict-scan/references/resolve-rename-modify-delete-conflict.md (references/resolve-rename-modify-delete-conflict.md): Use when a merge stops on a modify/delete conflict where the branch renamed a file and upstream edited the old path. Resolve by deleting the old path, then deci
- skill://worktree-conflict-scan/references/stacked-conflict-wave-live-reconcile.md (references/stacked-conflict-wave-live-reconcile.md): Use when clearing merge conflicts across stacked PRs while a concurrent writer pushes to the same branches: the two push classes with their guards, the classify
