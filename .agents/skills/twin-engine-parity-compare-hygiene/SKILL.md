---
name: twin-engine-parity-compare-hygiene
description: Use when comparing two implementations (e.g. Go vs Rust CLI) byte for byte over a corpus while other workers edit the same tree; avoids false diffs and false greens.
---

# Twin-engine parity comparison hygiene

Use this when a parent or worker compares two engines (Go and Rust, CLI and wasm, engine and Lean reference) byte for byte over a corpus, on a host where other agents edit the same working tree.

## Build isolation
- Check `env | grep CARGO_BUILD_BUILD_DIR`. If it points to a shared path such as `/tmp/cargo_cache/{workspace-path-hash}`, every agent shares one build dir. Tests that use `env!("CARGO_BIN_EXE_*")` then run whatever binary another agent built last. Symptom: a burst of unrelated CLI test failures that pass when the binary is run directly.
- Fix: set both `CARGO_TARGET_DIR` and `CARGO_BUILD_BUILD_DIR` to a private directory for every verification command. Rerun before blaming code.
- Prebuilt binaries in the repo (`bin/`) go stale. Compare against fresh builds, and record the build time when you cite a result.

## Shared-tree breakage
- When workers edit a shared lib in place, the lib stops compiling between their saves, and every other agent is blocked.
- Require writers to develop in a private rsync snapshot (exclude `.git`, `target`, `node_modules`, `.lake`), and copy back only their own files after `cargo check --all-targets` or `go build ./...` passes. Before copying back, re-sync the files they do not own.
- New modules stay unregistered (not in `mod.rs`) until they compile.

## Comparison mechanics
- Compare stdout, stderr and exit code as separate values. Never compare `cmd 2>&1` output: stdout/stderr interleaving is nondeterministic and creates false diffs.
- Write probe inputs with `printf '%b' "..."` or a heredoc. Plain `printf "...%% c..."` turns `%%` into `%`, so the probe silently tests the wrong input.
- A unit test that calls a parser directly must feed the same preprocessing outputs as the real pipeline (for example removed comment spans). Otherwise it fails or passes for reasons the CLI never sees. Cross-check one case through the CLI.

## Probing equivalence classes
- When a fix makes "comment line == blank line" (or similar), do not test only the reported case. Inject the variant across the whole corpus (for example a `%% c` line after every line) and compare both engines. Then hand-probe each grammar rule that allows whitespace across newlines (keywords followed by arguments, links, subgraph headers), with and without the variant.
- Confirm the expected behaviour from upstream source before choosing which engine is right. Cite the file and line.

## Reporting
- Report per kind: files compared and differences. Put the command next to each number.
- Mark worker-reported numbers as not re-run until you run them yourself.
