---
name: tmp-enospc-inode-and-parallel-call-traps
description: "Use when builds or commits fail with ENOSPC although df shows free bytes, or a gate reads a half-written scratch tree."
---

# /tmp ENOSPC with free bytes, and scratch-tree races

## Symptom 1: "No space left on device" while `df -h /tmp` shows free space

Cause: tmpfs inode limit, not bytes. Check `df -i /tmp` (IUse% 100).

Usual source in orchestrated campaigns: `rip -f` buries files in a graveyard under `/tmp` (`/tmp/graveyard-$USER`). Buried build caches (GOCACHE, cargo target and build dirs, `.lake`, scratch workspace copies) keep all their inodes. Many subagents that each bury a cache fill the inode table.

Fix:
1. `df -i /tmp` to confirm.
2. List `/tmp/graveyard-$USER/tmp`. Delete only entries that are regenerable build caches or scratch trees of this campaign with plain `rm -rf <exact path>`. Leave `graveyard/home` and unknown entries alone.
3. Tell every running worker: remove your own build caches and scratch build trees under `/tmp` with plain `rm -rf <exact path under /tmp>`; keep `rip -f` for everything else. Put this in the shared worker contract.
4. Hooks or recipes that export the git index to a temp dir on every commit: export only the files the check needs (`git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix=...`) and delete the copy with `rm -rf` in the `trap`, not `rip`.
5. A global `CARGO_BUILD_BUILD_DIR` overrides `CARGO_TARGET_DIR` for intermediates: give each worker its own `CARGO_BUILD_BUILD_DIR` too.

## Symptom 2: a gate reports "file does not exist" or a bogus format diff in a scratch export, then passes on rerun

Cause: tool calls in one response block run concurrently. An export step (`rm -rf $d; git checkout-index ...`) and the gate that reads `$d` raced.

Rule: put the export and the gate in ONE bash command (or in separate turns). Never batch a call with another call that depends on its side effects.

Same trap: running a whole-tree gate (`just go-check`, `go vet ./...`, `cargo clippy` on the working tree) while workers write files there. Run done-when gates on an export of HEAD (`git archive HEAD | tar -x -C $d`, then `just --justfile $d/Justfile --working-directory $d <recipe>`), and park dead workers' broken untracked packages under a dot directory (Go ignores it) until a takeover slice claims them.
