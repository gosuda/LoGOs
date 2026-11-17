---
name: tmp-inode-exhaustion-rip-graveyard
description: "Use when builds, commits, kani, gh helper scripts, or mktemp fail with ENOSPC on /tmp although df -h shows free space."
---

# /tmp inode exhaustion from the rip graveyard

## Symptom

- `No space left on device` from `mktemp`, `git checkout-index`, `go build`, `cargo`, `cargo kani`, `lake`, or a helper script under `/tmp`.
- `df -h /tmp` shows many GiB free.
- Cargo errors name `/tmp/cargo_cache/...`: the session sets `CARGO_BUILD_BUILD_DIR` to a path under `/tmp`.

## Diagnose

1. Run `df -i /tmp`. `IUse% 100%` means the tmpfs has no free inodes (the limit here is 1,048,576). Run it as an async job: under high host load it can take over a minute.
2. List the graveyard: `ls /tmp/graveyard-$USER/tmp`. `rip -f` moves files there, so buried build caches keep their inodes.
3. Do not run `du` on `/tmp/cargo_cache` or `df` on `/home` in the same command; they can take minutes and time out.

## Work around without deleting anything

Point every tool at a directory on `/home` instead of `/tmp`:

- Cargo and Kani: `CARGO_BUILD_BUILD_DIR=<dir> CARGO_TARGET_DIR=<dir> TMPDIR=<dir>` (an existing `TMPDIR`; a missing one makes tests fail with `PathError ... No such file or directory`).
- GitHub helper scripts (`reply-to-pr-thread`, `resolve-pr-thread`, `get-pr-comments`) call `mktemp` under `${TMPDIR:-/tmp}`: export `TMPDIR=<dir>` first.

## Fix

1. Delete only buried, regenerable scratch that this job created (Go caches, cargo target and build dirs, `.lake` dirs, exported trees, `tmp.*`): `rm -rf -- /tmp/graveyard-$USER/tmp/<entry>` per entry or per name pattern.
2. Leave `/tmp/graveyard-$USER/home` and entries of unknown origin alone.
3. Confirm with `df -i /tmp`.

## Prevent

- Remove your own build caches and scratch build trees under `/tmp` with plain `rm -rf <exact path>`. They are regenerable. Keep `rip -f` for everything else.
- Tell every subagent the same rule in its brief. Give each one cache dir per tool (`GOCACHE`, `CARGO_TARGET_DIR`, `CARGO_BUILD_BUILD_DIR`, `TMPDIR`) and require removal at the end.
- A pre-commit hook that exports the index to `/tmp` must export only the files it checks (for example `git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix=...`) and must delete the copy with `rm -rf`, not `rip`.
- When many workers build at once, expect transient ENOSPC; workers can use a private `TMPDIR` under `/dev/shm` as a fallback.
