---
name: tmpfs-inode-exhaustion-from-rip-graveyard
description: "Use when builds, commits, or mktemp fail with ENOSPC (\"No space left on device\") while df -h shows free space on /tmp."
---

# tmpfs inode exhaustion from the rip graveyard

## Symptom

- `No space left on device` from `mktemp`, `git checkout-index`, `go build`, `cargo`, or `lake build`.
- `df -h /tmp` shows many gigabytes free.
- Many parallel subagents build in `/tmp` and remove scratch with `rip -f`.

## Cause

`/tmp` is a tmpfs with a fixed inode count (about 1,048,576 on this host). `rip -f` moves a path into the graveyard `/tmp/graveyard-$USER`, which is on the same tmpfs. A buried Go cache, cargo target, or `.lake` directory keeps every inode. Bytes stay free while inodes reach 100%.

## Diagnose

1. Run `df -i /tmp`. `IUse%` at 100% confirms it. Do not include `/home` in the same `df` call when `/home` is slow; the call can time out.
2. List the graveyard: `ls /tmp/graveyard-$USER/tmp`. Entries mirror the original absolute paths.
3. Count inodes of a candidate: `find <dir> -xdev | wc -l`.

## Fix

1. Delete only buried, regenerable build artefacts that this job made, with plain `rm -rf` on exact paths below `/tmp/graveyard-$USER/tmp/` (for example `*-gocache`, `*-target`, scratch workspace copies, `tmp.*` exports). Leave `/tmp/graveyard-$USER/home` and entries of unknown origin.
2. Run `df -i /tmp` again and confirm free inodes.
3. Tell every running worker to retry the failed command.

## Prevent

- Worker contract: remove your own build caches and scratch build trees under `/tmp` with `rm -rf <exact path>`. They are regenerable. Keep `rip -f` for everything else.
- One cache directory per worker (`GOCACHE`, `CARGO_TARGET_DIR`, `CARGO_BUILD_BUILD_DIR`), removed at the end. A global `CARGO_BUILD_BUILD_DIR` overrides `CARGO_TARGET_DIR` for intermediates, so set both.
- A pre-commit hook that exports the index to a temporary directory must export only the files it checks (`git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix="$dir/"`) and must delete the export with `rm -rf` in an `EXIT` trap.
- `/dev/shm` is a usable fallback for a worker's `TMPDIR` and `GOCACHE` while `/tmp` is full.
