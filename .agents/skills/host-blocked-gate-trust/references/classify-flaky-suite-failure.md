---
name: classify-flaky-suite-failure
description: 'Use when a flaky or load-sensitive suite fails in areas the change never touched, or a subagent claims a failure is pre-existing. Run the failing file alone on both trees with a raised timeout and read the four-cell verdict. Not for order-dependent flakes that pass in isolation. Use diagnose-module-cache-test-pollution.'
---

# Classify a flaky suite failure

A full-suite run on a loaded machine is not a baseline. Diffing two flaky runs produces a list of new failures that is mostly noise, and it also hides real ones. Classify per test, in isolation, against a pristine tree.

## Procedure

1. Locate the failing test file. For example:

```bash
grep -rl "<exact describe or test name>" <test-dir>/
```

2. Prepare a separate checkout at the branch merge-base. An existing sibling worktree already sitting at the pre-change commit is ideal.
   In a stacked chain, the next PR up is often the previous state. Otherwise use `git worktree add <dir> <merge-base>`.
   Never use a working-tree stash as the comparison baseline. A stash mutates the tree under validation and risks losing delegated work.
3. Run the failing file alone on both trees with a raised timeout. Parallel load is what trips timeouts, so isolation distinguishes too slow under load from actually broken.
   Give each tree its own `TMPDIR` so concurrent runs cannot collide. Example runner commands:

```bash
# branch
cd <worktree> && TMPDIR=<own-tmp> bun test --timeout 30000 <file>
# pristine baseline at the branch merge-base
cd <baseline> && TMPDIR=<own-tmp> bun test --timeout 30000 <file>
```

4. Read the verdict from the table.
5. Check the error shape. A duration near the timeout boundary, such as `5001ms`, with no assertion output is a timeout.
   A named assertion diff is a logic failure. Never dismiss it as a flake regardless of counts.

## Verdicts

| Branch | Baseline | Verdict |
|---|---|---|
| pass | pass | Starvation under load, not a regression |
| fail | fail | Pre-existing failure |
| fail | pass | Real regression, fix it |
| pass | fail | Incidental fix, say so |

## Traps

- Whole-suite set differences produce false positives, because each flaky run can draw different failures.
- A single flaky baseline can miss a pre-existing failure and falsely label it a regression.
- Never conclude from one pair of full-suite runs. Never accept a subagent's `verified pre-existing` claim without redoing the isolated comparison.

## Verify

The report carries both commands, their timeouts, isolated results, the four-cell verdict for each contested test, and the count of pre-existing failures left unisolated.
