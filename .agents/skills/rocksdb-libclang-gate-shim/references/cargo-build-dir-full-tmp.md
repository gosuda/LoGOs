---
name: cargo-build-dir-full-tmp
description: "Cargo \"No space left on device\", LLVM IO failure, or ld SIGBUS while CARGO_TARGET_DIR points elsewhere: CARGO_BUILD_BUILD_DIR keeps artifacts on full /tmp."
---

# Cargo build dir on a full /tmp

## Symptom
- `No space left on device`, `rustc-LLVM ERROR: IO failure on output stream`, `ld terminated with signal 7 [Bus error]`, or test binaries dying with SIGBUS.
- Setting `CARGO_TARGET_DIR` to a roomy disk does not help.
- Paths in errors show `/tmp/cargo_cache/<hash>/...`.

## Cause
The harness environment exports `CARGO_BUILD_BUILD_DIR=/tmp/cargo_cache/{workspace-path-hash}`. Cargo's build dir holds intermediate artifacts and test binaries; it is independent of the target dir. `/tmp` is a shared tmpfs that other users' long-running processes can fill.

## Fix
1. `env | grep -E '^CARGO'` to confirm the variable.
2. Prefix every cargo command with all four overrides:
   `RUSTC_WRAPPER= TMPDIR=$HOME/.cache/<name>-tmp CARGO_TARGET_DIR=$HOME/.cache/<name>-target CARGO_BUILD_BUILD_DIR=$HOME/.cache/<name>-build`
   - `RUSTC_WRAPPER=` because the sccache server keeps the TMPDIR it started with.
   - `mkdir -p` the TMPDIR first.
3. Free only build caches you created (your own `/tmp/cargo_cache/<hash>`). Never delete other users' data in `/tmp`; check owners with `procs` first.
4. Treat gate failures from the full-disk period as environmental and rerun them.

## Notes
- `df` on a full tmpfs can hang; use `stat -f -c '%T avail=%a' <path>`.
- Tell subagent lanes the same overrides; they inherit the environment.
