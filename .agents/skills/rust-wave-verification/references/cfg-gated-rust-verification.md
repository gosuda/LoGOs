---
name: cfg-gated-rust-verification
description: Verify cfg-gated Rust files on their real target before claiming gates pass
---

# CFG-Gated Rust Verification

When you edit a Rust file, prove the gate actually compiled it.

1. Read the top of the file for `#![cfg(...)]` or `#[cfg(...)]` module gating.
2. If gated (e.g. `#![cfg(windows)]` in `conpty.rs`), a host `cargo check` / `cargo test` is VACUOUS for that file — do not claim verified.
3. Run the real gate: `cargo check -p <crate> --features <feat> --target <target> --locked` (e.g. `x86_64-pc-windows-msvc` for Windows-only code). Confirm exit 0 and zero diagnostics on the edited file.
4. In thread replies, cite the target explicitly; if you cannot run it, state CI is the only gate.
