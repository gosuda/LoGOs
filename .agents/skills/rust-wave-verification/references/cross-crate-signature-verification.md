---
name: cross-crate-signature-verification
description: 'Use when a Rust change alters a public signature (return type, enum shape, error type, or moved method) and missed cross-crate callers must be caught before commit.'
---

# Cross-crate signature verification

When a Rust change alters a public signature (return type, enum shape, error type, moved method), package-scoped checks lie. Apply this gate before commit.

1. Enumerate reverse dependencies: `lsp references` on the changed symbol plus `grep` for the type name across `crates/`. Include test and `cfg(unix)` callers; they compile on this host.
2. Migrate every caller in the same change: re-type bindings, fix trait bounds (`Serialize`, `Send`), keep wire payloads byte-identical via `Display`/`to_string()` where the old type was a string.
3. Verify with the workspace gate (`just check` or `cargo check --workspace --locked`), never only `cargo check -p <owner>`. A green owner-crate check with a red workspace is a breach, not a pass.
4. If a reviewer finds a missed caller, fix all sites in one commit, re-run the workspace gate, and demand a confirm-only re-review scoped to the fix diff.
5. Pin the invariant with a `const _` size assert or existing round-trip test where the type has a layout or wire contract.
