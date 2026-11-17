---
name: pin-rust-sanitizer-toolchain-during-long-runs
description: Use when a long Rust sanitizer run passes tests but doc tests fail with E0514 after the shared nightly toolchain changes.
---

# Stabilize a long Rust sanitizer gate

## Trigger

A full sanitizer run passes its test binaries but rustdoc fails with E0514, and diagnostics show different compiler revisions for compiled libraries and rustdoc. Do not assume this cause from E0514 alone.

## Procedure

1. Preserve the failed run and its complete output. Record the compiler revisions named in the error. A run with failed doc-test checks is a failed gate even when every test binary passed.
2. Check the installed compiler and rustdoc versions. Establish whether the shared toolchain changed during the run before changing source or blaming caches.
3. If concurrent toolchain replacement is established, copy the complete currently installed toolchain into an ignored, run-owned directory. Include `rust-src` when using `-Zbuild-std`. On a compatible filesystem, `cp -a --reflink=auto` avoids unnecessary physical copying. Do not update or replace the shared toolchain.
4. Verify the copied `bin/rustc -Vv`, `bin/rustdoc -Vv`, and `bin/rustc --print sysroot`. Compiler revisions must match, and the sysroot must point into the snapshot.
5. Run the copied `bin/cargo` directly. Set `RUSTC` and `RUSTDOC` to absolute paths inside the snapshot. Merely setting these variables while invoking `cargo +nightly` leaves Cargo dependent on the mutable shared installation.
6. Preserve the required sanitizer flags, native C/C++ instrumentation, rebuilt standard library, leak detection, and full workspace/doc-test selection. Use a run-specific target directory. Check ambient `CARGO_BUILD_BUILD_DIR`: it can place intermediate artifacts and test binaries outside `CARGO_TARGET_DIR`. Do not clean shared caches to address compiler drift.
7. Run the complete failed gate with the fixed toolchain. Read the full output and exit status. Do not replace the full gate with only the previously failing doc-test step when full-suite proof is required.
8. Record the failed run, the matched snapshot revision, the successful command, and its result. Distinguish compiler/sanitizer warnings from expected application diagnostics in negative tests. State when doc-test targets contain zero examples.

## Boundaries

- Never classify a real sanitizer warning as toolchain drift without evidence.
- Never disable detection or introduce suppressions to obtain a pass.
- Successful earlier gates on unchanged source remain valid; do not rerun them merely because another gate needed toolchain isolation.
- If the snapshot run fails differently, diagnose that new failure rather than repeating the toolchain explanation.

## Verified case

A full TSan run passed 136 tests but failed doc-test compilation after the shared nightly changed from `5d8fec066` to `b6eeb93c9`. Copying the complete installed toolchain and invoking its Cargo, rustc, and rustdoc produced a full passing run, including all three doc-test targets, without source changes or sanitizer suppressions.
