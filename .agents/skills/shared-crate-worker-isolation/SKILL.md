---
name: shared-crate-worker-isolation
description: "Use when parallel subagents edit one Rust crate in a shared dirty tree and the lib keeps breaking, tests flake, or Go/Rust parity comparisons show spurious diffs."
---

# Shared crate worker isolation

## Symptoms
- `cargo check` fails in files owned by another active worker; several workers report "blocked: lib does not compile".
- `CARGO_BIN_EXE_*` CLI tests fail at random, but the same binary run directly is correct.
- A parity loop reports differences, but stdout and stderr compared separately are identical.

## Causes
- One worker saves non-compiling code into the shared tree. Every other worker's build then fails.
- The environment sets `CARGO_BUILD_BUILD_DIR=/tmp/cargo_cache/{workspace-path-hash}`. All workers share this build dir, so a test can run a binary that another worker built.
- Comparisons that use `2>&1` interleave the two streams in a different order on each run.

## Procedure
1. Set a private build dir for every verification:
   `CARGO_BUILD_BUILD_DIR=$HOME/.cache/emd-<name>-build CARGO_TARGET_DIR=$HOME/.cache/emd-<name>-rs`.
   Put this in every Rust worker brief.
2. Compare stdout and stderr as separate streams: `cmp <(a 2>/dev/null) <(b 2>/dev/null)`, then compare the streams with stdout discarded the same way. Never merge them with `2>&1`.
3. Find who broke the lib: `cargo check -q -p <crate> --message-format short | grep '^crates/.*error'`. Map each file to its owning worker and send the exact file:line errors to that worker. Tell the blocked workers when the lib compiles again.
4. A worker that breaks the lib a second time must move to a snapshot:
   - rsync the repo to `$HOME/.cache/emd-<name>/tree` (exclude target, .git, node_modules, .lake);
   - develop and test there;
   - before copy-back, re-sync other workers' files into the snapshot, then run `cargo check --all-targets` and its tests there;
   - copy back only files it owns.
5. Keep new modules out of `mod.rs` until they compile.
6. Clippy reports change between runs while workers edit. Clippy can also stop at the first failing file. Run a final clippy pass only after the writers stop, and send each finding to the owner of its file.
7. Before you accept a worker's "N tests passed", re-run the same filter in the private build dir.
