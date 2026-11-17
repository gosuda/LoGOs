---
name: tmpfs-enospc-with-free-bytes
description: "Use when builds, commits, or mktemp fail with \"No space left on device\" on /tmp while df shows free bytes, or when gates on a scratch export fail with vanishing files."
---

# ENOSPC on /tmp with free bytes

## Symptom

- `mktemp`, `git checkout-index`, `cargo`, `go build`, or `lake build` fail with `No space left on device` under `/tmp`.
- `df -h /tmp` shows many free gigabytes.

## Cause

`/tmp` is a tmpfs with a fixed inode count. `rip -f` moves files into a graveyard under `/tmp` (`/tmp/graveyard-<user>/`), so buried build caches keep their inodes. Many workers that bury Go caches, cargo target dirs, and `.lake` dirs fill the inode table.

## Check

1. Run `df -i /tmp`. `IUse%` at 100 confirms it.
2. List `/tmp/graveyard-<user>/tmp/`. Buried `*-gocache`, `*-target`, scratch workspaces are the usual bulk.

## Fix

1. Delete only buried regenerable build caches with plain `rm -rf` on exact paths inside the graveyard's `tmp/` subtree. Leave `graveyard/home/` and unknown entries alone.
2. Tell running workers to retry.

## Prevention

- Remove regenerable build caches and scratch build trees under `/tmp` with plain `rm -rf <exact path>`. Keep `rip -f` for everything else.
- One cache dir per worker (`GOCACHE`, `CARGO_TARGET_DIR`, `CARGO_BUILD_BUILD_DIR`), removed at the end.
- A pre-commit hook that exports the index must export only the files it checks, and must delete its export with `rm -rf`, not `rip`.

## Related trap: parallel tool calls race

Tool calls in one response can run at the same time. If one call rebuilds a scratch export (`rm -rf`, `git checkout-index`) and another call in the same response runs a gate in that export, the gate sees missing files (`failed to resolve mod`, `Could not locate working directory`, odd format diffs). Put the export and the gate in one command, or in separate responses.
