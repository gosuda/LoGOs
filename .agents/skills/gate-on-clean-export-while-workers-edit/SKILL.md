---
name: gate-on-clean-export-while-workers-edit
description: Use when an orchestrator verifies or commits subagent slices while other subagents still edit the same live tree.
---

# Gate on a clean export while workers edit the live tree

Use this when you verify and commit worker slices and other workers are still writing in the same checkout.

## Rules

1. **Never gate in the live tree.** Another worker's half-written file breaks the build or lint and gives a false red (or a false green on a moving target). Build a clean export and overlay only the slice under test:
   - `git archive HEAD | tar -x -C "$d"` (or `git ls-files -z -- <paths> | git checkout-index -z --stdin --prefix="$d/"` for a subset).
   - Copy the slice's files on top, then run fmt, lint, and tests there.
   - Tests that read repository data (corpus, goldens, fixtures) need those paths in the export too.
2. **Commit the bytes you gated.** If a later worker already touched a gated file, stage the gated copy, not the working file: `h=$(git hash-object -w "$d/$f"); git update-index --add --cacheinfo 100644,$h,$f`.
3. **Export and gate in ONE command.** Tool calls placed in the same parallel batch run concurrently. An export step and a gate step in one batch race: the gate sees a half-written tree ("file does not exist", odd format diffs). The same holds for an edit followed by a test of that edit.
4. **Give workers a stable oracle.** Keep a clean export of HEAD and a binary built from it at fixed paths (for example `/tmp/<proj>-head/` and `/tmp/<proj>-head-bin/`), refresh them after each commit batch with an atomic `mv`, and tell workers to use them instead of the live tree.
5. **Schema changes that need regeneration must not land piecemeal.** A worker that adds a field to a generated-table schema copies back only the data and generator files; dependent code waits in a handoff directory until the parent regenerates. Otherwise the live tree stops compiling for everyone.
6. **Park dead workers' uncommitted packages.** Untracked packages that do not build or lint break whole-tree gates (`gofmt -l` over all dirs, `golangci-lint ./...`). Move them to an ignored dot-directory until a takeover slice owns them.
7. **Rerun every gate class the change can break.** After a parser change, rerun the fuzz command, not only unit tests and lint. After a shared-data change, run the tests of every language that reads the generated table.
8. **Read exit codes from the right process.** `cmd | tail; echo $?` reports `tail`. Use `${PIPESTATUS[0]}` or capture to a log file. A chained `grep -c` that prints 0 exits 1 and can stop the commit that follows it; verify with `git log` after committing.

## tmpfs inode trap

`rip -f` buries files in a graveyard under `/tmp`. Build caches removed that way keep their inodes, and a tmpfs with a fixed inode limit fills up while `df -h` still shows free bytes (`No space left on device`; confirm with `df -i /tmp`).

- Remove regenerable build caches and scratch build trees under `/tmp` with plain `rm -rf <exact path>`.
- Keep `rip -f` for anything not regenerable.
- To recover, delete the buried caches under the graveyard's `tmp/` subtree, and leave buried files from other origins alone.
- A pre-commit hook that exports the whole index on every commit also burns inodes: export only the file types it checks.
