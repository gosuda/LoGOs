---
name: rust-multi-target-ci-traps
description: "Use when a Rust repo's CI fails on one platform while local Linux runs are green: vendored fmt walks, cfg-gated dead code under msvc clippy, APFS non-UTF-8 fixture names, and local MSVC clippy via cargo xwin."
---

# Rust multi-target CI traps

Four fault classes seen when Linux-local gates are green but platform CI is red.

## cargo fmt --all formats vendored path dependencies

`cargo fmt --all` walks local path dependencies even when `[workspace] exclude = [...]` lists them, so vendored crates fail the fmt gate. `rustfmt.toml` `ignore = [...]` is nightly-only and is silently dropped on stable. Either format the vendored files once, or rescope the CI gate to workspace members only. Reproduce locally with `cargo fmt --all --check` before pushing.

## Ungated cfg(unix) test helpers fail Windows clippy

A test helper used only by `#[cfg(unix)]` tests is dead code on Windows; `cargo clippy -- -D warnings` for `*-pc-windows-msvc` fails. Gate the helper at its definition with `#[cfg(unix)]`, not just its call sites.

## APFS rejects non-UTF-8 file names

Tests that create fixtures with invalid-UTF-8 names panic on macOS with `Illegal byte sequence (os error 92)` (EILSEQ). Wrap each creation site: on EILSEQ return early (the fixture is unrepresentable there); any other error still fails the test. Linux exercises the full assertions. Cover every site in the suite before pushing; CI only surfaces them one test binary at a time.

## Local MSVC clippy without a Windows host

`cargo xwin clippy --workspace --all-targets --locked --target <triple> -- -D warnings` for both `x86_64-pc-windows-msvc` and `aarch64-pc-windows-msvc`. License acceptance is the env var `XWIN_ACCEPT_LICENSE=1` (no CLI flag; get the owner's consent first); the Windows SDK/CRT caches under `~/.cache/cargo-xwin`. Verify outputs landed under the build dir for the triple; a global `CARGO_BUILD_BUILD_DIR` can relocate them away from the repo's `target/`.

## Diagnosis order

`gh pr checks` → `gh run view --repo <slug> --log-failed <run>` for panic text and failing step names → reproduce locally → fix at root → one push per fix round → `gh run watch <run> --exit-status` to conclusion before reporting green.
