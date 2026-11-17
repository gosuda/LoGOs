---
name: diagnose-musl-tree-sitter-allocation-contention
description: Use when a Rust tree-sitter CLI on static musl shows futex contention despite a Rust mimalloc global allocator.
---

# Diagnose split Rust/C allocator contention

## Scope
Diagnose first. An allocator recommendation does not authorize implementation. Do not assume every futex is an allocator lock or a deadlock.

## Procedure
1. Inspect actual allocator wiring. Rust `#[global_allocator]` does not by itself redirect C `malloc` calls. Check tree-sitter allocator callbacks, mimalloc feature flags, and installed dependency source.
2. Reuse existing profiles. High-loss captures and unresolved kernel addresses cannot support precise attribution. Do not repeatedly scan huge perf files when kernel symbols are inaccessible.
3. For a stripped ELF, map perf's file-relative address through the matching executable LOAD segment: `virtual_address = file_offset + segment_vaddr - segment_offset`. Verify with program headers and disassembly; never assume perf always reports file offsets.
4. Break at the identified userspace lock slow path. Record the lock argument, caller return address, and allocation caller. Skip startup hits to distinguish thread creation from sustained parsing. Stripped C frames may not unwind; raw stack words are candidates, not a complete backtrace.
5. Corroborate function identity against installed sources and distinctive strings. Tree-sitter's default malloc wrapper calls malloc, checks failure for nonzero requests, prints `tree-sitter failed to allocate %zu bytes`, then aborts. Its calloc/realloc siblings differ. A matching allocation caller distinguishes this lock from stdout or Rayon parking.
6. Resume the diagnostic process and observe its exit. A completed run plus repeated heap-lock contention is not a demonstrated deadlock or a stable owner TID.
7. Measure explicitly cache-disabled runs at low, medium, and high worker counts. Keep corpus, output sink, revision, and build settings controlled. Report wall time and aggregate system CPU separately. Single observations are diagnostic, not percentile benchmarks; old GNU/musl binaries are not a same-build allocator A/B.

## Recommendation discipline
- First evaluate covering C allocations with the already-installed scalable allocator, rather than changing only Rust's allocator.
- Inspect the current mimalloc crate's `override` support and native build source. For a standalone static-musl executable, a supported standard-C-symbol override can preserve tree-sitter's default failure wrappers and cover scanner calls outside its callback table without adding workspace unsafe code.
- Static interposition is a final-link property. Prove providers for malloc/calloc/realloc/free with an unstripped binary, linker map, or equivalent runtime evidence. `MIMALLOC_VERBOSE` only proves mimalloc is loaded, which the Rust allocator already ensures.
- Explicit tree-sitter callbacks are an alternative, not automatically the safer or simpler choice. Read the installed API contract: one allocator family, alignment, initialization before any tree-sitter API, no concurrent installation or switching with live objects, and non-null results for nonzero requests where required.
- Raw mimalloc callbacks can violate tree-sitter's non-null contract. Preserve fail-fast OOM behavior. Check calloc multiplication overflow. Verify whether `mi_calloc` requires an optional sys feature; do not assume it exists in base bindings.
- Custom callbacks may require a narrowly approved unsafe exception and must cover library callers, not only CLI main. They do not automatically cover grammar scanners calling plain libc allocation functions.
- Ground Rust wrapper, sys crate, and bundled native allocator versions separately; latest wrapper can bundle older native source. Do not combine a coverage experiment with an unrelated native-version upgrade.
- Before adopting: prove symbol binding, same-build performance and output parity, peak memory, allocation edge contracts, and both supported musl architectures. Never claim a replacement speedup before measurement.
