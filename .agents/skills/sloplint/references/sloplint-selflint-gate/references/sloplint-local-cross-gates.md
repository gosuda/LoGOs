---
name: sloplint-local-cross-gates
description: "Run cross-target clippy and actionlint gates locally for the sloplint repo; traps for CARGO_BUILD_BUILD_DIR, cargo-xwin license, actionlint shellcheck"
---

# Local cross-gate procedure for sloplint

Grounded 2026-10-21 at bd29275; tool versions: cargo-xwin 0.23.1, actionlint 1.7.12, shellcheck 0.11.0.

## Clippy gates (all six CI targets)

Host can run every CI clippy target locally:

- `x86_64-unknown-linux-gnu`, `aarch64-unknown-linux-gnu`, `x86_64-apple-darwin`, `aarch64-apple-darwin`:
  `cargo-zigbuild clippy --workspace --all-targets --locked --target <T> -- -D warnings`
- `x86_64-pc-windows-msvc`, `aarch64-pc-windows-msvc`:
  `XWIN_ACCEPT_LICENSE=1 cargo xwin clippy --workspace --all-targets --locked --target <T> -- -D warnings`

Traps:
- cargo-xwin has NO `--accept-license` flag and does NOT prompt on stdin; the env var `XWIN_ACCEPT_LICENSE=1` is the only switch. Owner granted acceptance 2026-10-21; SDK/CRT cache lives under `~/.cache/cargo-xwin` (present), so later runs need no download.
- rustup targets needed: both `*-pc-windows-msvc` triples must be `rustup target add`ed first.
- Cargo output never echoes the target triple; the gate proof is the exit status. Name a compiled file (e.g. `libsloplint-<hash>.rmeta` under `<triple>/debug/deps`) only after listing it.
- msvc logs carry clang-cl C warnings from vendored tree-sitter C sources; `-D warnings` governs Rust lints only. That noise is accepted.
- Tests cannot run for cross targets on this Linux host; `cargo test` evidence is Linux-host-only.

## Build-dir redirect (evidence trap)

This host sets `CARGO_BUILD_BUILD_DIR=/tmp/cargo_cache/{workspace-path-hash}` (literal dir name). All compiled artifacts go to `/tmp/cargo_cache/<2>/<hash>/...`; the repo's own `target/<triple>/debug` trees are EMPTY SHELLS (CACHEDIR.TAG + empty debug). Never cite repo `target/` paths as build evidence.

## actionlint + shellcheck

- `actionlint -shellcheck=` (empty value) DISABLES the shellcheck rule silently. To enable: `actionlint -shellcheck=<path-to-shellcheck>` with shellcheck 0.11.0 (a uv-cached copy exists) or put shellcheck on PATH.
- Probe workflows must sit inside a `git init`ed dir or actionlint exits 3 ("no project was found") without linting; a known-defect probe (unquoted `$f` in run:) must report SC2086 to prove the rule is live.
- pyflakes rule disabled on this host is expected; shellcheck being disabled is not.
