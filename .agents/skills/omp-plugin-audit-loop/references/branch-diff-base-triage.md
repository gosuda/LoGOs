---
name: branch-diff-base-triage
description: 'Use when triaging review findings or reports that a branch removes or downgrades something, to separate branch-introduced changes from behind-main artifacts with `git merge-tree` or a three-dot diff before writing a fix. Not for pull request base and compare range checks. Use verify-pr-base-and-range.'
---

# Triage branch diff base

Determine whether a reported defect, regression, or violation was introduced by the feature branch or is a behind-main artifact. Do this before accepting a finding or writing a fix.

Many reviewers, CI diff tools, and LLMs compare branch tip against base tip with `git diff <base> HEAD`. When the branch is behind, that surfaces the base's own forward progress as if the branch removed it. The comparison is a false positive: a standard three-way merge keeps the base's version for any file the branch never modified.

## Decision rule

- A defect is branch-introduced, real and in scope to fix, only when a commit in `git log <base>..HEAD` actually changed the relevant code.
- Otherwise it is a behind-main artifact: not a branch defect, and nothing to fix on the branch. At most, rebase or merge the base in.

## Procedure

1. Set `<base>` to the actual merge target, for example `origin/main`.
2. Run the triage commands:
   ```sh
   # 1. What did the branch change? (three-dot = merge-base..HEAD)
   git diff --name-only <base>...HEAD                 # branch's own change-set
   git diff <base>...HEAD -- <path>                    # branch's own edits to a file (empty => untouched)

   # 2. Did the branch commit this file at all? (two-dot, HEAD-only)
   git log --oneline <base>..HEAD -- <path>           # empty => branch never touched it => cannot be a branch defect

   # 3. Which side added the commits people are arguing about?
   git log --oneline HEAD..<base> -- <path>           # base-only commits (branch predates these)
   git log --oneline <base>..HEAD -- <path>           # branch-only commits

   # 4. Prove byte-identity to the merge-base (branch didn't change it)
   MB=$(git merge-base <base> HEAD)
   [ "$(git rev-parse HEAD:<path>)" = "$(git rev-parse $MB:<path>)" ] && echo IDENTICAL-TO-MERGE-BASE

   # 5. Simulate the real merge result (proves no downgrade/loss on merge)
   T=$(git merge-tree --write-tree <base> HEAD)
   git show $T:<path> | grep -i version                # e.g. confirm version is the NEW one, not a downgrade
   ```
3. Read the results as verdicts:
   - False positive, a behind-main artifact: step 1 or 2 shows the branch never committed the file. Alternatively, step 4 shows byte-identity to the merge base, or step 5 shows the merged result keeps the base's version. No fix. Optionally merge or rebase the base in, because the branch is stale.
   - Real and branch-introduced: a commit in `git log <base>..HEAD` changed the file. Investigate and fix normally.

## Traps

- `A...B` three-dot diff is `merge-base(A,B)..B` only on B's side, while `A..B` two-dot log is commits reachable from B and not from A.
- Use the actual merge target as `<base>`, because fork versus upstream matters. Find the default with `git rev-parse --abbrev-ref origin/HEAD`.
- `git merge-tree --write-tree`, git 2.38 and later, is the ground truth for what a merge would produce. It outperforms manual reasoning.

## Verify

The verdict names which command produced its evidence, and a branch-introduced verdict cites the exact commit in `git log <base>..HEAD` that changed the file.
