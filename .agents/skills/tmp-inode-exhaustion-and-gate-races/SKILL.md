---
name: tmp-inode-exhaustion-and-gate-races
description: "Use when builds or commits fail with \"No space left on device\" while df shows free bytes, or when an orchestrator's own gate runs give phantom \"file does not exist\" failures."
---

# /tmp inode exhaustion and self-inflicted gate races

Two failure modes seen while orchestrating many build workers on a shared host. Both look like flaky tooling and are not.

## 1. ENOSPC with free bytes: inodes, not space

Symptom: `mktemp`, `cargo`, `go build`, `lake`, or a git hook fails with `No space left on device`, but `df -h /tmp` shows many GiB free.

Check first:

```
df -i /tmp
```

`IUse% 100` means the tmpfs inode table is full.

Usual cause in this setup: `rip -f` buries targets in a graveyard that lives under `/tmp` (`/tmp/graveyard-$USER`). Burying build caches (Go build cache, cargo target dirs, `.lake`, exported trees) keeps every inode alive. A fleet of workers that each "cleans up" with `rip` fills the inode table in hours.

Fix:

1. List the graveyard: `ls /tmp/graveyard-$USER/tmp`.
2. Delete only buried entries that are regenerable build output from this campaign (caches, target dirs, scratch exports) with plain `rm -rf <exact path>`. Leave anything unrecognised, and leave `graveyard-*/home`.
3. Re-check `df -i /tmp`.

Prevention, put it in the worker contract:

- Build caches and scratch build trees under `/tmp` are regenerable: remove them with plain `rm -rf <exact path under /tmp>`.
- Keep `rip -f` for everything else (untracked work, data, anything not rebuildable).
- One cache dir per worker, removed at the end. For cargo also set `CARGO_BUILD_BUILD_DIR`, because a global build-dir setting overrides `CARGO_TARGET_DIR`.
- A hook that exports the git index should export only the file types it checks, not the whole tree, and delete its copy with `rm -rf`.

## 2. Phantom gate failures from parallel tool calls

Symptom: a gate run reports `file does not exist`, `Could not locate working directory`, or a format diff at line 1, and a rerun passes.

Cause: the step that rebuilds a scratch export (`rm -rf dir; git archive | tar -x`) and the step that runs the gate in that export were issued as two tool calls in one batch. Independent calls in one batch can run concurrently, so the gate saw a half-written tree. The same applies to an edit and the command that tests it.

Rule: export and gate in ONE command, or in separate turns. Never batch a call with another call that consumes its output.

Related traps:

- Gating in the live tree while workers are mid-edit gives false reds. Gate on `git archive HEAD` plus the exact files under review, then commit those exact bytes (`git hash-object -w` + `git update-index --cacheinfo`) if the live file has moved on.
- Keep a clean export of HEAD and a binary built from it (for example `/tmp/<proj>-head/`, `/tmp/<proj>-head-bin/`) for workers to use as an oracle; refresh both after each commit that changes behaviour, and tell workers the commit id.
- A worker change that compiles only after the parent regenerates tables must not be copied into the live tree piecemeal; it breaks every other worker's build.
- `cmd | tail; echo exit=$?` reports the exit of `tail`. Use `${PIPESTATUS[0]}` or write to a log and grep it.
- A check command that exits non-zero (for example `grep -c` with zero matches) can abort a chained command line before the commit in the same line runs. Verify with `git log` that the commit landed.
