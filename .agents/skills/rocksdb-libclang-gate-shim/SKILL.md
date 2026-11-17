---
name: rocksdb-libclang-gate-shim
description: "Use when the task is one of the Rust language and build tooling procedures: Procedure applies Rust language, cargo, async, unsafe, FFI, or build practice outside repo playbooks. Read the matching references/<slug>.md for the situation detail."
---

# Rebuild stale RocksDB Clang linkage

Use when a Cargo gate cannot launch the RocksDB build script because its cached ELF requires an unavailable libclang SONAME.

## Safety rule

NEVER link `libclang.so.13` to Clang 21/22 or another ABI. A successful launch does not establish ABI compatibility. Do not suppress the storage lane or modify system libraries to hide the failure.

## Procedure

1. Inspect the failing helper's `DT_NEEDED` and version requirements with `readelf`. Identify the genuine installed library and its SONAME. Distinguish a stale cached executable from an absent compiler capability.
2. Read the installed `clang-sys` discovery code and feature selection. In the observed clang-sys 1.9.1 compile-time dynamic-link mode, `LIBCLANG_PATH` names a directory searched for `libclang.so` or `libclang-*.so`; a full path ending in `.so.21` is not accepted by that search.
3. Prefer an installed development library. If only the genuine runtime library is installed, create a private canonical development link named `libclang.so` pointing to that same library. This lets the linker record the library's actual SONAME. It is not an alias of an older SONAME. Keep the link in regenerable execution scratch, not a production library directory.
4. Rebuild with both a fresh `CARGO_BUILD_BUILD_DIR` and a fresh `CARGO_TARGET_DIR`, plus the private directory as `LIBCLANG_PATH`. A changed target directory alone may leave the separate shared build directory in use. On this harness, unset `RUSTC_WRAPPER`: its persistent compiler cache can fail to write dependency `.d` files even in a writable private build directory. Serialize Cargo invocations.
5. Run the exact previously blocked native lane. Inspect the newly built helper at its concrete path and verify that `DT_NEEDED` names the real installed ABI. Avoid a broad glob that also selects missing output-side build-script aliases.
6. Record the environment, exact command, native result, and linkage. If headers, symbols, or a real development package are still missing, report that prerequisite. Do not substitute another ABI or install system packages without authority.

## Verified btcrs instance

The stale helper required `libclang.so.13`. The host had `/usr/lib/x86_64-linux-gnu/libclang-21.so.21`. A private `libclang.so` link to that genuine library, fresh `.outline/gates/clang21-build` and `.outline/gates/clang21-target` directories, and `LIBCLANG_PATH=.outline/gates/libclang21-dev` allowed `./scripts/ci-pr.sh test-binary` to pass: 127 tests passed, 2 skipped. The rebuilt `rust-librocksdb-sys-9890845bcbd4ffd1/build-script-build` required `libclang-21.so.21`.

A subsequent RPC reference-generation command failed with EACCES creating three dependency `.d` files. The private directory was writable and the files did not exist. Unsetting only `RUSTC_WRAPPER`, while retaining these private build/target directories and genuine Clang path, made the same command pass. Do not discard a verified private build directory merely because a generic recipe unsets the default shared build directory.

This proves the build-environment repair and that tested tree only. A gate overlapping source writers does not certify their final source. Re-run affected gates after writers finish.

## Absorbed situations

- skill://rocksdb-libclang-gate-shim/references/ast-edit-struct-literal-traps.md (references/ast-edit-struct-literal-traps.md): Use when an ast_edit codemod rewrites struct literals, adds fields to struct types, or stages a rewrite whose preview shows unexpected sites. Covers the trailin
- skill://rocksdb-libclang-gate-shim/references/cargo-build-dir-full-tmp.md (references/cargo-build-dir-full-tmp.md): Cargo \"No space left on device\", LLVM IO failure, or ld SIGBUS while CARGO_TARGET_DIR points elsewhere: CARGO_BUILD_BUILD_DIR keeps artifacts on full /tmp."
-
- skill://rocksdb-libclang-gate-shim/references/comment-purge-rust-workspace.md (references/comment-purge-rust-workspace.md): Use when removing comments or rustdoc from a Rust workspace in one or many crates, proving each edit is comment-only and keeping the clippy, fmt, deny, and test
- skill://rocksdb-libclang-gate-shim/references/diagnose-flaky-socket-fixture.md (references/diagnose-flaky-socket-fixture.md): Use when a Rust test with a TCP/socket fixture fails intermittently under load: reproduce, read the real panic, fix the fixture's assumptions, prove with before
- skill://rocksdb-libclang-gate-shim/references/differential-workspace-check-after-rebase.md (references/differential-workspace-check-after-rebase.md): Use when proving a rebased branch introduces no compile or link regression after upstream moved far ahead: symmetric baseline-vs-branch workspace checks, cargo 
- skill://rocksdb-libclang-gate-shim/references/nextest-flake-evidence-integrity.md (references/nextest-flake-evidence-integrity.md): When whole-workspace cargo-nextest runs produce shifting, unreproducible failures in a shared-cache Rust workspace, validate the environment and preserve eviden
- skill://rocksdb-libclang-gate-shim/references/productionize-test-only-reference-impl.md (references/productionize-test-only-reference-impl.md): Use when productionizing a test-gated Fake*Ctx into a context, driver, or adapter, including a netstack3-core BindingsContext that panics at startup or cannot s
- skill://rocksdb-libclang-gate-shim/references/sonic-rs-lazyvalue-tagged-enum.md (references/sonic-rs-lazyvalue-tagged-enum.md): Diagnose and fix \"invalid type: newtype struct, expected any valid JSON value\" when RawJson/LazyValue members sit inside serde tagged enums"
---

## Symptom


- skill://rocksdb-libclang-gate-shim/references/sonic-rs-lossless-value-boundaries.md (references/sonic-rs-lossless-value-boundaries.md): Use when sonic-rs Value conversions round large integers or expose LazyValue placeholder objects; not for serde tagged-enum decode failures.
---

# Preserve opa
- skill://rocksdb-libclang-gate-shim/references/test-harness-sanitizer-and-exec-races.md (references/test-harness-sanitizer-and-exec-races.md): Detect sanitizer-instrumented builds inside Rust integration tests (RUSTFLAGS -Zsanitizer and *SAN_OPTIONS channels) and fix exec-of-copied-binary ETXTBSY races
