---
name: gate-on-head-export-while-workers-edit
description: "Use when an orchestrator verifies and commits subagent slices while other subagents still write to the same checkout, or when /tmp reports ENOSPC with free bytes."
---

# Gate on a HEAD export while workers edit the live tree

Use this when you verify and commit worker slices in a checkout that other workers are still editing.

## Rules

1. **Never gate on the live tree while a worker writes there.** Its half-written files break builds and lint for unrelated packages. Build a clean export and overlay only the slice under test:
   - `git archive HEAD | tar -x -C /tmp/<gate>` for Go.
   - `git ls-files -z -- <paths> | git checkout-index -z --stdin --prefix=/tmp/<stage>/` plus `cp` of the new files for Rust.
2. **Commit the bytes you gated.** If a later worker may already be editing the same file, stage the gated copy, not the working file:
   `h=$(git hash-object -w /tmp/<stage>/<path>); git update-index --add --cacheinfo 100644,$h,<path>`.
3. **Put export and gate in one command.** Tool calls in one response can run in parallel. An export step and a gate step in separate calls of the same batch race: the gate sees a half-written tree and reports "file does not exist" or a spurious format diff. The same applies to an edit followed by a test.
4. **Keep a shared oracle for workers.** Maintain `/tmp/<proj>-head/` (clean export) and a binary built from it. Replace them atomically (`build to .new`, then `mv`). Tell workers the commit id after each refresh.
5. **A schema change that needs regeneration must not land piecemeal.** A worker that adds a field to a data row schema must not copy dependent code into the repository before the parent regenerates. Otherwise the live tree stops compiling for every other worker. Have it leave dependent files in a handoff directory.
6. **Park dead-worker packages outside the build.** Untracked, non-compiling packages from lost workers break whole-tree `gofmt`, `go vet`, and lint. Move them under a dot directory (for example `.outline/wip/`), which `go list ./...` ignores.
7. **Read the real exit code.** `cmd | tail; echo $?` prints the exit code of `tail`. Use `${PIPESTATUS[0]}` or redirect to a log file first.
8. **Rerun every gate the step names after a late change.** A parser change after the last fuzz run needs a new fuzz run before the step closes, not only unit tests and lint.

## ENOSPC on /tmp with free bytes

`df -h /tmp` shows free space but writes fail: check `df -i /tmp`. A tmpfs has an inode limit.

- `rip -f` moves files into a graveyard under `/tmp`, so buried build caches keep their inodes. Remove regenerable caches (Go build cache, cargo target and build dirs, `.lake`) with plain `rm -rf <exact path>`.
- A pre-commit hook that exports the whole index into `/tmp` on every commit burns inodes. Export only the file types the hook checks, and delete the copy with `rm -rf`.
- To recover, delete graveyard entries that are build caches: `/tmp/graveyard-<user>/tmp/*-gocache`, `*-target`, scratch workspaces. Leave entries you cannot identify.
- For cargo, a global `CARGO_BUILD_BUILD_DIR` overrides `CARGO_TARGET_DIR`; give each worker its own value for both.
