---
name: prove-no-new-clippy-warnings
description: 'Use when new clippy warnings on touched Rust code are blocking while CI never runs with -D warnings and hundreds of warnings already exist. Diff the touched-file warning set against a pre-change baseline, matching text not line numbers. Not for test failures that need a pre-existing verdict. Use classify-flaky-suite-failure.'
---

# Prove no new clippy warnings with a differential baseline

A repo whose rule is that clippy warnings on touched code are blocking, while CI never passes `-D warnings`, accumulates hundreds of warnings. A raw clippy run cannot separate new warnings from the existing pile. Reading the tail of the output silently hides warnings in the middle.

## Procedure

1. Enumerate the touched files from `git status --short` and build one regex alternation over their basenames or path fragments.
2. Capture the current warning set, scoped to those files:

```bash
cargo clippy --workspace --all-targets --all-features --message-format short 2>&1   | grep -E '<touched-file-alternation>' | sort -u
```

   `--message-format short` gives one `file:line:col: warning: text` per finding, which greps and sorts cleanly.
3. Capture the baseline. Add a separate checkout at the pre-change commit. Run the identical grep there.

```bash
git worktree add --detach <baseline-dir> <base-commit>
cd <baseline-dir> && cargo clippy --workspace --all-targets --all-features --message-format short 2>&1   | grep -E '<same-alternation>' | sort -u > clippy-baseline.txt
git worktree remove --force <baseline-dir>
```

   The baseline is a separate checkout, never a stash of the working tree. A stash mutates the tree under validation.
   If the clippy run can abort the shell, stranded work in the stash is worse than the original warning pile.
4. Diff the two sets. Only warnings absent from the baseline are new.

## Rules

- Compare text, not `file:line`. The diff shifts line numbers, so match on `(file, warning text)` and ignore line and column.
  A warning that moved two lines is the same warning.
- Run both lanes when the project runs two: local strict (`--all-features`) and the PR gate (`--profile dev`, default features).
  Feature-gated code only warns in one of them.
- Carry project-specific env into both lanes identically. A lane without it measures a different build.

## Traps

- A tail-of-output check can report clean while these are new. Real examples:
  - `significant_drop_tightening` in newly added tests holding a lock guard across an `assert!`. Fix by scoping the lock to a block that yields the values and asserting outside it.
  - `too_many_lines (101/100)` on a test function that grew past the threshold, fixed by extracting the setup into a helper.

## Verify

The diff of the two sorted sets is either empty, or every remaining warning has a fix. Both lanes ran with identical env. The report shows the counts from each set.
