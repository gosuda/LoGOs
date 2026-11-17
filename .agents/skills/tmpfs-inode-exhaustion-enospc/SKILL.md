---
name: tmpfs-inode-exhaustion-enospc
description: "Use when builds, commits, or mktemp fail with \"No space left on device\" while df -h shows free space on /tmp."
---

# ENOSPC with free bytes: tmpfs inode exhaustion

## Symptom

- `mktemp`, `git checkout-index`, `go build`, `cargo`, or `lake` fail with `No space left on device`.
- `df -h /tmp` shows many free gigabytes.

## Diagnose

1. Run `df -i /tmp`. `IUse% 100%` confirms inode exhaustion, not byte exhaustion.
2. Find inode-heavy directories: `find <dir> -xdev | wc -l` per candidate (build caches, graveyards, exports).

## Usual cause in orchestrated work

- `rip -f` moves files into a graveyard under `/tmp` (`/tmp/graveyard-$USER`). Buried build caches and scratch trees keep their inodes.
- Many subagents each bury a Go cache, a cargo target dir, or a `.lake` dir. A hook that exports the whole index on every commit adds thousands more.

## Fix

1. Delete buried regenerable build caches from the graveyard with plain `rm -rf` (only entries that are caches or scratch exports of this job; leave other entries).
2. Tell every running worker: remove own build caches and scratch build trees under `/tmp` with `rm -rf <exact path>`; keep `rip -f` for anything not regenerable.
3. Shrink per-commit exports to the files the check needs (for example `git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix=...`) and delete the export with `rm -rf` in the trap.
4. Re-run `df -i /tmp` and retry the failed command.

## Related traps seen in the same session

- Tool calls issued in one parallel batch can run concurrently. Never put "rebuild the export directory" and "run the gate in that directory" in the same batch; chain them in one command.
- `grep -c` exits 1 on a zero count. In a chained shell command this can end the command early or hide later output. Put the commit or the next step in a separate command, and check `git log` or `git status` afterwards.
