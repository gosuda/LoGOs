---
name: split-commit-by-hunk
description: "Stage only selected diff hunks for atomic commits when one file holds two concerns or a pre-commit hook's scope must be shrunk by package; includes repos using an external diff tool like difft."
---

## When

A file carries two unrelated concerns that must land in separate commits, or a pre-commit hook tests whole working-tree modules and you need a commit that touches only one package so the hook runs a smaller suite.

## Recipe

1. Get a unified diff, bypassing any configured external diff tool (difft renders custom hunks that `git apply` rejects):
   `GIT_EXTERNAL_DIFF= git diff --no-ext-diff <path> > /tmp/full.patch`
2. Number the hunks (`grep -n '^@@' /tmp/full.patch`) and pick the ones belonging to the concern.
3. Emit the 4-line diff header plus only the kept hunks:
   `head -4 /tmp/full.patch > /tmp/part.patch`
   `awk 'BEGIN{c=0} /^@@/{c++; keep=(c==1||c==3); if(keep) print; next} keep' /tmp/full.patch >> /tmp/part.patch`
   Guard: inside `/^@@/` put `print` behind `if(keep)`. Printing every header while dropping bodies corrupts the patch ("corrupt patch at line N").
4. Verify against the index before staging: `git apply --check --cached /tmp/part.patch`
5. Stage the hunk set, not the file: `git apply --cached /tmp/part.patch`
6. Commit. Repeat with the complementary hunk set for the second concern.

## Hook-scope trick (flats and similar)

The pre-commit hook runs `go vet` + `go test` on every module that has staged changes, but tests the whole working tree of those modules. Restage files of a hot module (`git restore --staged <path>`) so the commit's hook run skips that module's suite. Keep the deferred files modified or staged and retry their commit when the blocking condition (external host load, baseline-identical budget flakes) clears.

## Constraints

- Never `--no-verify`. A hook failure under external load is a scheduling problem, not a gate to bypass; prove the failing tests identical on the unmodified base (`git worktree add /tmp/base origin/main`, run the narrow subset) and retry the commit when the host is quiet.
- Context lines inside a kept hunk must match index state. If an earlier commit changed a hunk's context region, regenerate the patch.
