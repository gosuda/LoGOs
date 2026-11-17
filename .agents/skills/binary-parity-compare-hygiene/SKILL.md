---
name: binary-parity-compare-hygiene
description: "Use when comparing two implementations' CLI outputs over a corpus (Go vs Rust, wasm vs native) or verifying a subagent's parity or test claim on a shared host."
---

# Binary parity compare hygiene

False differences and false greens in cross-implementation parity checks come from the harness, not the code. Rule them out before you route a "regression".

## Rules

1. Compare stdout and stderr as separate streams. Never `cmp <(a 2>&1) <(b 2>&1)`: the interleave order of the two streams is nondeterministic, so identical programs can differ. Compare `2>/dev/null` stdout, then `2>&1 >/dev/null` stderr, plus the exit code.
2. Build both binaries fresh from the current tree. Checked-in or earlier `bin/` binaries go stale as peers edit; a stale baseline shows spurious differences or hides a real one. Record the build time of any baseline you keep.
3. Cargo on a shared host: if `CARGO_BUILD_BUILD_DIR` is set to a shared path (for example `/tmp/cargo_cache/{workspace-path-hash}`), every worker builds into it. Tests that run `env!("CARGO_BIN_EXE_<name>")` then execute a binary another worker is rebuilding, which gives random failures. Verify with a private `CARGO_BUILD_BUILD_DIR` and `CARGO_TARGET_DIR`.
4. Before blaming an in-flight edit, run the minimal repro on the old binary too. If the old binary fails the same way, the defect is pre-existing; check that the old binary even parses the construct (an unimplemented kind can accept everything).
5. Clippy and compile output on a tree that peers are editing changes between runs and can stop at the first crate error. Do not report a clippy file list as final until the writers stop; run it twice when you must quote it.
6. Verify a worker's "N passed" claim by rerunning its exact command in your private build dir and quoting the summary line.
