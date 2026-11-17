---
name: commit-boundary-verification
description: Use when splitting changes into multiple commits under a pre-commit hook that tests the working tree; each commit must be green on its own staged subset.
---

# Commit-boundary verification

Pre-commit hooks (including flats `.git/hooks/pre-commit`) run `go test` / lint on the **working tree**, not the index. A commit can pass its hook and still be red at its own boundary when the staged subset is not self-contained.

## Rules

- When splitting one working tree into several commits, every test file must land in the same commit as the source change it exercises. Never let a regression test ride an earlier commit than the code it tests.
- Before committing a split, ask of each staged set: does this subset compile and pass alone? If a test needs a file going into a later commit, move the test.
- If a commit lands red (discovered after the fact), fix history immediately while the branch is unpushed: `git reset --soft` back to the last green commit, re-split, recommit. Never leave a red intermediate and "make HEAD green" later — bisection and per-commit review assume every commit builds.
- After `git reset --soft`, the index holds the old file contents; re-`git add` every file before recommitting so freshly edited files are picked up.
- PR descriptions must say "the hook ran on the working tree at commit time," never "each commit passed the suite on its own staged tree," unless a per-commit checkout actually ran.
