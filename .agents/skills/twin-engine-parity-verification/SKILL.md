---
name: twin-engine-parity-verification
description: "Use when verifying that two implementations (e.g. Go and Rust CLIs, or a Lean reference) produce byte-identical output over a corpus while parallel workers edit a shared tree."
---

# Twin-engine parity verification

Use this when two engines must agree byte for byte (Go vs Rust CLI, CLI vs WebAssembly, native vs Lean reference) and several workers edit the same checkout.

## Build isolation
- Check `env | grep CARGO_BUILD_BUILD_DIR`. A host-wide value such as `/tmp/cargo_cache/{workspace-path-hash}` is shared by every worker. Tests that use `CARGO_BIN_EXE_*` then run another worker's binary and fail at random.
- Verify with a private `CARGO_BUILD_BUILD_DIR` and `CARGO_TARGET_DIR` under `~/.cache/<name>/`. Build Go binaries to a private path (`go build -o ~/.cache/<name>/emd-go ./cmd/emd`).
- Never trust checked-in `bin/` binaries as an oracle without checking their mtime against the latest edits.

## Comparison rules
- Compare stdout and stderr as separate streams, plus the exit code. `2>&1` merges the streams in a nondeterministic order and gives false differences.
- Shell probes with `%%` lines: use `printf '%b'` or a heredoc. Plain `printf` turns `%%` into `%`.
- Report `files N, differences D` per command. Re-run any worker's claim with fresh builds before you mark it done.
- Comment and whitespace parity: inject `  %% c` after every line of every corpus file and compare. Also probe keyword-then-comment-then-arguments cases (`click`, `style`, `classDef`).
- Span bugs: truncate every corpus file at 10 cut points and compare `check` json. This finds spans past EOF.

## Shared-tree discipline for workers
- Workers develop in an rsync snapshot (exclude `.git`, `target`, `node_modules`, `.lake`). They copy back only their own files after `cargo check --all-targets` or `go build ./...` and their tests pass.
- When the shared tree stops compiling, find the owner from the error paths and route the error list to that owner at once.
- A module that blocks the build (for example an unfinished Lean file) can leave the import graph while work continues in a snapshot. Restore the import when it compiles.

## Corpus-wide tests
- A test that iterates the whole corpus must be limited to kinds in the family registry (`layout.Families` / `FAMILIES`). Otherwise it fails on every kind that is not yet implemented and hides real failures.
