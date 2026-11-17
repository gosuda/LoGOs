---
name: sloplint-cross-platform-runtime-traps
description: Use when sloplint CI fails on macOS or Windows despite Linux tests and cross-target Clippy passing.
---

# Runtime traps verified in sloplint PR #3

Cross-target Clippy proves compilation, not runtime behavior. Read exact failed-job logs before editing; do not rerun CI merely to confirm an observed failure.

## Canonical baseline paths

Baseline resolution returns canonical paths. Expected temporary paths must also be canonicalized when comparing error paths. macOS `/var/...` can canonicalize to `/private/var/...`; Windows short names and verbatim prefixes also differ. Canonicalize the existing expected file rather than stripping prefixes or weakening error-kind/limit assertions.

## Unix socket opens

Linux source socket opens fail with `ENXIO`; macOS CI produced `EOPNOTSUPP` (102). Classify either as a special-file refusal only when `symlink_metadata(path).file_type().is_socket()` confirms the current path is a socket. Never swallow unsupported-operation errors on regular files. Import Unix `FileTypeExt` where used. Gate socket-only unit-test modules with `#[cfg(all(test, unix))]`, including imports, to avoid Windows `-D warnings` failures.

## Windows global-ignore fixtures

The ignore crate uses `std::env::home_dir()`, which reads `USERPROFILE` on Windows rather than `HOME`. Set both in isolated child environments. Neutralize `GIT_CONFIG_GLOBAL` and `GIT_CONFIG_SYSTEM` so runner config cannot override the fixture. Preserve the test that proves global excludes actually apply; a negation-only test can pass vacuously when the global config is never loaded.

## Atomic Windows nofollow

A path metadata check followed by `File::open` races. Use Windows `OpenOptionsExt::custom_flags(FILE_FLAG_OPEN_REPARSE_POINT)` for the final component and reject reparse metadata from the opened handle. This does not forbid traversal through intermediate symlinks, matching Unix `O_NOFOLLOW` scope. Do not claim generic following config reads cannot block on Windows named pipes.

## Broken compiler cache

If sccache fails its own response decoding without a Rust diagnostic, preserve the failure output and rerun the affected gate with `RUSTC_WRAPPER=`. This bypasses broken infrastructure; it does not justify a source workaround.
