---
name: differential-cli-parity-traps
description: "Use when comparing two CLI implementations (Go vs Rust, old vs new build) byte for byte over a corpus, or verifying worker parity claims in a shared tree."
---

# Differential CLI parity: traps and procedure

## Procedure
1. Build both binaries fresh from the current tree into private paths. Never trust checked-in `bin/` binaries; check their mtime against recent edits first.
2. Rust: export a private `CARGO_TARGET_DIR` and `CARGO_BUILD_BUILD_DIR`. A host-wide `CARGO_BUILD_BUILD_DIR` shared by parallel workers makes `CARGO_BIN_EXE_*` tests run another worker's binary and flake.
3. Compare stdout and stderr as separate streams, plus the exit code: `a=$(A args f 2>/dev/null; echo rc$?)`. Never compare `2>&1` output: interleaving is nondeterministic and gives false differences.
4. Report `files N, differences D` per command, and list the first few differing paths.
5. When a difference appears, attribute it: run the same input on the old build of each side to see which side moved.

## Input generation traps
- `printf "$body"` turns `%%` into `%`. Use `printf '%b' "$body"` for inputs with Mermaid `%%` comments.
- Comment-injection probe: insert a comment line after every line of each corpus file and compare. It finds lexer barrier bugs that blank lines do not.
- Truncation probe: cut every corpus file at 10 points and compare. It finds spans past end of input.

## Shared-tree hygiene for parallel workers
- Require workers to develop in an rsync snapshot and copy back only their own files after build and tests pass there. Direct edits to a shared tree repeatedly break the build for everyone.
- A compile error seen right after a worker reports completion may be a copy-back race; rerun `cargo check` before routing it.
- Tests that call a parser directly must pass the same preprocessing (for example removed comment spans) the CLI passes, or they test an input the real pipeline never produces.
