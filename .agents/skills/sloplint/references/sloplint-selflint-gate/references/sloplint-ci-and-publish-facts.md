---
name: sloplint-ci-and-publish-facts
description: "Verified sloplint CI/publish facts: remote topology, xwin/zigbuild clippy gates, fmt-vendor and APFS/cfg(unix) traps, debt register state"
---

# sloplint CI and publish facts

Durable, verified facts for /home/alpha/lint/complexity-linter. Grounded 2026-10-21.

## Remotes and publishing

- `origin` = GitLab metaphorics/sloplint (glab, authed as metaphorics). Kept untouched unless the user says otherwise.
- `upstream` = GitHub gosuda/sloplint (gh, authed as greptile, ADMIN). The PR/merge channel.
- Publishing flow: push `audit-integration` (or the current topic branch) to `upstream`, open PR to `main`, merge with `--merge` (merge commits allowed; `deleteBranchOnMerge` false — keep the branch). GitLab and GitHub main tips matched at bf96ca8 before PR #1; upstream/main is now ahead after the 2026-10-21 merge (3b4bea6).
- Outward writes still need the user's ask per turn; pushes have been gated one round at a time.

## Cross-target clippy locally (all six CI targets)

- Linux x86_64 + aarch64, apple x86_64 + aarch64: `cargo-zigbuild clippy --workspace --all-targets --locked --target <T> -- -D warnings`.
- Both `*-pc-windows-msvc`: `XWIN_ACCEPT_LICENSE=1 cargo xwin clippy ...` (license acceptance recorded by the user 2026-10-21; SDK cached in ~/.cache/cargo-xwin).
- Output goes to `CARGO_BUILD_BUILD_DIR=/tmp/cargo_cache/{workspace-path-hash}`, NOT the repo's `target/` — the repo's `target/<triple>/debug` trees are empty shells. Gate proof is the exit status; compiled outputs live under /tmp/cargo-cache.
- rustup targets for zigbuild are installed; msvc targets were added via `rustup +1.99.1 target add`.

## Platform traps that CI caught locally-invisible

- `cargo fmt --all` formats vendored path dependencies (vendor/tree-sitter-*) even with `[workspace] exclude = ["vendor"]`. rustfmt.toml `ignore` is nightly-only (stable warns and ignores it). Decision: format the vendored files (`cargo fmt --all`); CONTRIBUTING keeps `cargo fmt --all --check`.
- `#[cfg(unix)]` test helpers must be gated with their callers: an ungated helper used only by unix tests is dead code on Windows and fails the Windows clippy `-D warnings` job (happened twice: fixed in 056465a, regressed and refixed in d9f2fed).
- macOS (APFS) rejects file/dir names that are not valid UTF-8 with EILSEQ (os error 92). Tests creating such fixtures must treat that error as "unrepresentable, skip" and fail on any other error. Pattern in crates/sloplint/tests (adversarial_boundaries.rs, pipeline_remaining/skipped_names.rs).

## Debt register state (as of merge 3b4bea6)

- Resolved: vendored scanner deserialize bounds (cpp+bash), Cx query-method narrowing, cache Loaded/per-shard key ownership (no cloned key map, format VERSION 2 unchanged).
- Remaining with triggers: homonym_definitions perf (c4-go corpus absent — unmeasurable here), write_agent threading (no consumer asked).
- Deferred verification: c4-go corpus absent; LSan unestablished (stable toolchain has no -Zsanitizer; valgrind not run).
