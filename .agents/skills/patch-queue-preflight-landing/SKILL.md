---
name: patch-queue-preflight-landing
description: "Use when landing many worker-built patch files one commit at a time through a pre-commit hook that runs full gates (fmt, vet, lint, tests); prevents serial landing stalls."
---

# Patch queue preflight before serial landing

Workers that build patches without the full gate cause serial landing chains to stop on every patch. Each stop costs a re-run of the queue. Preflight the queue first.

## Rules for patch builders
- Use `git diff --no-ext-diff --src-prefix=a/ --dst-prefix=b/` every time. A configured external diff (difftastic) silently writes non-applicable patches.
- Add new files with `git add -N` before diffing.
- Build each patch as the diff between two real consecutive tree states, never by hand-editing hunks.
- Put the test and the spec change in the same patch as the fix. The hook runs the whole suite at every commit, so every patch must build and pass ALONE at its position.
- Workers pass absolute `/tmp/<worker>/...` paths to edit tools. Relative paths can land in the shared root tree.
- Workers never run `git reset`, `git clean`, or `git checkout` with the shared root as cwd; pass `-C <own worktree>`.

## Preflight procedure
1. Fresh worktree at the target branch tip.
2. Apply queue entries in order. After each: `gofmt -l`, `go build ./... && go vet ./...`, the repo linter scoped to the touched packages (with `--allow-parallel-runners`), and the tests of the touched packages. For web or deploy entries, run the matching just recipe (web-check, cf-check with frozen lockfile).
3. On failure, fix inside that patch's intent (no nolint) and regenerate it and every later patch whose context shifts.
4. Prove: plain `git apply` of the whole queue in order on a fresh worktree.
5. Watch for concern bleed: a resplit can move a helper into a later patch, so an earlier patch fails `vet` with undefined symbols. Check each step builds alone.

## Landing
- Keep queue files of `patch <msgname> <patchfile> <paths>` lines and messages at `/tmp/msgs/<msgname>.txt`; a chain script stops at the first failure.
- On a stop, check `git log` for what landed, reset the land worktree, and resume from the failing entry only.
- A failure in a package the patch did not touch is usually a load flake. Rerun it with `-count` under load to confirm, then fix the real race separately; do not loosen the test.
- Check `df -i /tmp` as well as `df -h`. Go build caches exhaust tmpfs inodes and break worktree creation with "No space left on device".

## Outward writes
An approval prompt that times out and auto-selects is not consent. Hold pushes and PR replies until the user answers in chat.
