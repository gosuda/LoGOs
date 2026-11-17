---
name: ghidra-fde-seeded-decompile
description: "Use when the task is one of the Reverse engineering procedures: Procedure analyzes binaries, firmware, ELF, Ghidra, or decompilation. Read the matching references/<slug>.md for the situation detail."
---

# FDE-seeded Ghidra decompile for stripped Rust binaries

When Ghidra's auto-analysis finds implausibly few functions in a large stripped Rust binary (e.g. 1,500 functions in 113 MB of `.text`), flow analysis has merged megabytes into mega-functions. Rust binaries carry complete function boundaries in `.eh_frame` FDEs, so seed them before analysis.

## Diagnosis

- Compare Ghidra's function count (`functions.tsv` rows) against FDE count: parse `.eh_frame_hdr` (version 1, table_enc 0x3b); each 8-byte entry's first int32 is a signed offset from the table base to the function start.
- Signature of the failure: exported functions span a tiny address window at the start of `.text`, and "functions" contain pcode/errors at addresses megabytes away (one FUN_* spanned 0x59b0d0→0xad4c53d).

## Procedure

1. Dump sorted FDE starts to a file, one hex vaddr per line (raw ELF vaddrs).
2. PreScript `DefineFunctionsFromFile.java` (kept at `devin-reverse-output/decompiled/ghidra/scripts/`): reads the file, calls `toAddr(imageBase + vaddr)`, `createFunction(addr, null)` per line; prints `DONE: created=N existing=N failed=N`.
3. **Image-base trap**: Ghidra rebases PIE images by the first LOAD segment's p_vaddr delta (measured +0x100000 on `.references/devin`: ELF `.init` 0x444000 → Ghidra `_DT_INIT` 0x544000). Always translate `ghidra_addr = imageBase + vaddr` via `currentProgram.getImageBase().getOffset()`; never hardcode the delta.
4. Probe first: 5-6 addresses with `-noanalysis`, require `existing>=1` on a known symbol (e.g. `_DT_INIT`) and `failed=0` before the full run.
5. Launch: `analyzeHeadless <projdir> <name> -import <bin> -scriptPath "<export-script-dir>;<seed-script-dir>" -preScript DefineFunctionsFromFile.java <starts-file> -postScript ExportRustPseudocode.java <outdir> 0 60 -analysisTimeoutPerFile 21600`. Raise the analysis timeout: the default 1800 truncates reference analysis on 100 MB+ `.text`. Set `GHIDRA_HEADLESS_MAXMEM=48G` (default 2G will thrash). Project dir path elements must not start with `.` (GhidraURL rejects them).
6. Liveness: `println` progress is block-buffered on piped stdout; mid-run proof is log mtime + CPU, not progress lines. `STATE: completed` in `status.txt` ends the export.

## Static call graph + crate propagation (companion)

- Parse `call 0x<hex>` lines from objdump output with `call\s+(?:0x)?([0-9a-f]+)`; a bare `[0-9a-f]+` pattern captures only the `0` of `0x` prefixes (produces "1 unique callee" garbage).
- Bucket call sites to functions via bisect over FDE starts; ~99.5% of direct calls land on FDE starts.
- Propagate crate labels: seed from panic/tracing location-struct attribution, then majority/unanimous vote among call neighbors to fixpoint (~5 rounds took 19%→82% coverage).

## musl vs glibc on static-pie Rust

- 0 IRELATIVE + all-RELATIVE `.rela.dyn` + `x86_64-unknown-linux-musl` build-path strings ⇒ musl static-pie, not glibc. Entry `_start` is musl crt1; `main` is the pointer loaded into `%rdi` for `__libc_start_main`/`lang_start`. GOT-indirect calls are musl PIC plumbing, not ifuncs.

## Absorbed situations

- skill://ghidra-fde-seeded-decompile/references/ghidra-headless-on-write-jailed-host.md (references/ghidra-headless-on-write-jailed-host.md): Use when running snap Ghidra analyzeHeadless from the write-jailed omp harness. Covers the XDG_CONFIG_HOME redirect, JDK 21 pin, dot-path and image-base traps, 
