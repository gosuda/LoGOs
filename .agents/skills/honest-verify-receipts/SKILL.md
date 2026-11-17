---
name: honest-verify-receipts
description: "Run backgrounded verify or gate commands so the service exit code is the gate's own status, and prove receipts against the exact verified tree."
---

# Honest verify receipts for backgrounded gates

A backgrounded `just verify` (or any gate command) whose service "exited with exit code 0" has NOT passed unless the wrapper propagates the gate's own exit status. Two failure shapes to prevent:

## Wrapper that lies

```
cd tree && env ... just verify > verify.log 2>&1; echo "rc=$?"; tail -3 verify.log
```

The service exit code is the LAST command's (`tail` or `echo`), always 0. This shape produced false-green receipts twice in one session: a lint-failed verify and a recipe-failed live-check both reported "exit code 0".

## Wrapper that tells the truth

```
cd tree && env TMPDIR=$(mktemp -d) GOMAXPROCS=4 GOFLAGS=-p=4 just verify > verify.log 2>&1; rc=$?; echo "VERIFY_RC=$rc"; tail -3 verify.log; exit $rc
```

Rules:
- Capture `rc=$?` on the line immediately after the gate command, before any other command runs.
- End the wrapper with `exit $rc` so the service exit code IS the gate's code.
- Never trust the completion notice alone: before declaring a gate green, also read the log tail and require zero `error: recipe` lines (grep exits 1 on zero matches).
- A receipt names the exact tree: the receipt is only valid if the verified bytes are the committed bytes (byte-compare worktree files against the commit when in doubt).

## Companion rules from the same failures

- Red/green proofs in shared trees: never `git stash` (a concurrent agent's stash can be popped instead of yours). Use file swaps: `cp file /tmp/fixed`, `git show HEAD:path > path`, run the red test, `cp /tmp/fixed path`.
- `git reset --soft <sha>` in a git-branchless worktree may be wrapped by branchless hooks that also sync the working tree; after any reset, re-check `git status` and re-copy lane files before committing.
- `git diff` output may be routed through an external diff driver; use `git diff --no-ext-diff` when the output must be a valid patch for `git apply`.
