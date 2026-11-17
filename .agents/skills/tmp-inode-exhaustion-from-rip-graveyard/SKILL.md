---
name: tmp-inode-exhaustion-from-rip-graveyard
description: "Use when builds, mktemp, or commits fail with \"No space left on device\" on /tmp while df -h shows free space."
---

# /tmp inode exhaustion caused by the rip graveyard

## Symptom

- `mktemp`, `cargo`, `go build`, `lake build`, or a git hook fails with `No space left on device` (ENOSPC) on a path under `/tmp`.
- `df -h /tmp` shows many gigabytes free.

## Diagnosis

1. Run `df -i /tmp`. `IUse% 100` means the tmpfs has no free inodes (the limit here is about 1,048,576).
2. Do not run `df` on `/home` in the same command when `/home` is slow; it can time out and hide the result.
3. List `/tmp/graveyard-$USER/tmp`. `rip -f` moves files there, so every buried build cache keeps its inodes. Buried Go caches, cargo target directories, `.lake` directories, and index exports are the usual consumers.

## Fix

1. Delete only buried, regenerable build artifacts with plain `rm -rf`, by explicit pattern, for example `/tmp/graveyard-$USER/tmp/*-gocache`, `*-target`, `tmp.*`, and scratch workspace names of the current campaign.
2. Leave `/tmp/graveyard-$USER/home` and any buried entry you cannot identify.
3. Confirm with `df -i /tmp`.

## Prevention in a multi-worker campaign

- Tell workers to remove their own build caches and scratch build trees under `/tmp` with `rm -rf <exact path>`; they are regenerable. Keep `rip -f` for everything else.
- Give each worker one cache directory and set `GOCACHE`, `CARGO_TARGET_DIR`, and `CARGO_BUILD_BUILD_DIR` to it. A global `CARGO_BUILD_BUILD_DIR` overrides `CARGO_TARGET_DIR` for intermediate files.
- A commit hook that exports the index must export only the files it checks (`git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix=DIR/`) and must delete its copy with `rm -rf` in an EXIT trap. Exporting a large corpus on every commit and burying it with `rip` fills the inode table.
- `/dev/shm` is a working fallback for `TMPDIR` and `GOCACHE` while `/tmp` is full.
