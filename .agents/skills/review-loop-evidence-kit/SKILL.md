---
name: review-loop-evidence-kit
description: "Use when a PR review-fix loop spans several pushes and cleanup runs between rounds: keep probe programs, corpus scripts, and configs in the durable record directory so every round can rerun the evidence at the new head."
---

# Review-loop evidence kit

Use this when a review-fix loop spans more than one push and a reviewer (bot or human) comments again after each push.

## Rule

The loop has no known last round. Evidence inputs must outlive every cleanup, also a cleanup that the user asks for between rounds.

## Procedure

1. At the start, sort every path that the loop creates into two classes.
   - Regenerable: build caches, binaries, gate worktrees, fetched modules that have a recorded fetch command.
   - Evidence kit: probe programs, reviewer reproduction programs, corpus runner scripts, package lists, tool config files, expected-result tables.
2. Write the evidence kit under the durable record directory of the job (for example `.outline/rfl/kit/`). Do not write it under `/tmp` or under a cache directory.
3. Make each kit script take the binary path and the cache path as arguments. Then the script does not depend on a scratch path.
4. For a fetched corpus, record the fetch command and the exact versions in the kit. Then the corpus is regenerable.
5. On a cleanup, remove only the regenerable class. Before each removal command, check that no path in the command is in the kit.
6. After each new commit, rerun the kit at the new head. If an item cannot rerun, label that evidence with the commit where it last ran. Do not move the label to the new head.
7. Keep the local copy of the PR description equal to the live body. Write the next version to a separate file until the user approves the edit.

## Signs of the failure

- A probe fails with `open /tmp/...: no such file or directory` after a cleanup.
- A validation list names one commit, but some items were measured at an older commit.
- A check silently returns an error tuple instead of a result, and the output is read as a pass. Read the exit status and the first line of every probe before you quote it.
