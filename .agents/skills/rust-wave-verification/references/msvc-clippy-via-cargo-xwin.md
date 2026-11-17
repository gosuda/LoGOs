---
name: msvc-clippy-via-cargo-xwin
description: "Run windows-msvc clippy gates on a Linux host with cargo xwin, including license acceptance and the redirected build-dir trap"
---

# MSVC clippy via cargo xwin (Linux host)

Closes `x86_64-pc-windows-msvc` / `aarch64-pc-windows-msvc` clippy gates when no Windows runner exists.

## Procedure

1. `rustup target add x86_64-pc-windows-msvc aarch64-pc-windows-msvc`
2. Confirm tools: `cargo xwin --version` plus `clang-cl` and `lld-link` on PATH.
3. Get owner acceptance for the Microsoft SDK/CRT license first. No `--accept-license` flag exists; pass the environment variable:
   `XWIN_ACCEPT_LICENSE=1 cargo xwin clippy --workspace --all-targets --locked --target <triple> -- -D warnings`
4. First run downloads the SDK to `~/.cache/cargo-xwin`; later runs are offline.
5. Record exit status as the gate proof. Nothing else.

## Traps

- `cd` wrappers can fail in harness shells; run with `env -C <repo>` so the gate cannot land on the wrong project.
- A global `CARGO_BUILD_BUILD_DIR` (e.g. `/tmp/cargo_cache/...`) redirects all output: the repo's `target/<triple>/debug` trees stay empty shells. To name a compiled file, look under the redirected dir: `find /tmp/cargo_cache -path "*<triple>*" -name "lib<crate>*.rmeta"`.
- Cargo output never echoes the target triple; count of `Checking` lines differs per triple.
- clang-cl warnings from vendored C sources (tree-sitter) are accepted noise; the `-D warnings` gate governs Rust lints only. Say "passed", not "warning-free logs".
