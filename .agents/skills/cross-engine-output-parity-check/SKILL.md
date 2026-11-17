---
name: cross-engine-output-parity-check
description: "Use when comparing two implementations' CLI outputs (Go vs Rust, wasm vs native) byte for byte over a corpus, especially on a shared host with parallel workers."
---

# Cross-engine output parity check

Byte-parity runs give false results in both directions. Run these checks before you believe a difference count.

## Build fresh, privately
- Rebuild both binaries from the current tree. A checked-in `bin/` binary is often stale. Check its mtime against the latest edits. A stale oracle gives both false matches and false differences.
- Rust: export a private `CARGO_BUILD_BUILD_DIR` and `CARGO_TARGET_DIR`, for example under `~/.cache/<task>/`. If the environment sets a shared `CARGO_BUILD_BUILD_DIR` such as `/tmp/cargo_cache/{workspace-path-hash}`, parallel workers overwrite each other's artifacts. Tests that use `env!("CARGO_BIN_EXE_*")` then fail on a binary that another worker is rebuilding. A rerun with a private build dir separates a real failure from this collision.
- Give workers the same instruction. Also tell them the parent re-verifies with a private build dir.

## Compare streams separately
- Never compare `cmd 2>&1` outputs. The order in which stdout and stderr interleave is not deterministic, so identical runs can differ. Compare stdout, stderr, and the exit code as three separate values.

## Attribute every difference
- For each differing file, run all four binaries: fresh A, fresh B, old A, old B. Hash stdout to see which side changed.
- To find whether a bug is pre-existing, build HEAD from `git archive HEAD | tar -x -C <dir>` in a scratch directory. This makes no git writes. Package names can differ at HEAD, so read its Cargo.toml.
- Minimize a parser failure with small `printf` inputs, and test the neighbouring variant (blank line versus comment line, header swapped). A worker's claim that "the minimal repro does not reproduce" is often wrong. Check it before you blame an in-flight edit.
- If the old binaries "accept" a file only because they do not parse that kind yet, the acceptance proves nothing about the parser.

## Report
- Write each result as `compared N, differences D (F files)` next to the command that produced it.
