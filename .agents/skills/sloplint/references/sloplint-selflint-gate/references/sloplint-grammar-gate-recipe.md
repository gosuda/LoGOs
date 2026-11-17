---
name: sloplint-grammar-gate-recipe
description: "Run sloplint vendored-grammar verification: raw-tree verdict, sanitizer recipe, corpus differential, and the repo's env traps"
---

# sloplint grammar gate recipe

Use when re-gating vendored grammars, proving parse-clean claims, or running sanitizer lanes in `/home/alpha/lint/complexity-linter`.

## Raw-tree verdict (mandatory for any "clean" claim)

`first_error_pos` cannot see tree-sitter MISSING recovery nodes: they are hidden from `children()` and cursor iteration. A clean claim built on `analyze`'s `parse_error.is_none()` or `first_error_pos` alone false-greens (this defect caused the Kotlin false-green). Every clean claim MUST assert:

1. `root.has_error() == false` on a direct raw parse.
2. `to_sexp` output contains no `MISSING` and no `ERROR`.

Merged-tree `analyze` is honest via the `root_end_pos` fallback (routing commit), but raw per-language trees are not. Suite-wide hardening lives in `b50d0e5`/`4d68a3c` (`tests/grammar_gaps/*`).

## Corpus differential

Tool: `.outline/tools/grammar-diff` (built via its `make-diff-tool.sh`/`lib.sh`; orig crates under `orig/`). Run `run-all` per language; reports land in `out/<lang>.{files,json,txt}`. Judgment rules:

- `clean -> error` rows are the only regression candidates. Triage every one by path before calling the run green.
- Reference corpora embed negative testcases (`parserErrorRecovery_*`, `typescript-errors`, `error_recovery`, `fail/` dirs, `compiler` cases with spec-invalid syntax like `def\u0061ult:`). A vendored grammar rejecting those is tightened over-acceptance, not a regression. Verify each flagged file's validity individually before claiming zero regressions.
- `lib.sh` `LANGS` covers ~12 languages; extend it for wave-3 langs (kotlin, swift, dart, csharp, scala, php, objc).

## Sanitizer lanes

Recipe (nightly `b6eeb93c9`):
```
rustup run nightly env RUSTFLAGS="-Zsanitizer=thread" \
  CARGO_TARGET_DIR=/tmp/tsan-target \
  cargo test -Zbuild-std --target x86_64-unknown-linux-gnu \
  -p sloplint --test pipeline_remaining
```
- A `-Zsanitizer` build exports NO `*SAN_OPTIONS`; tests that must detect sanitization must read `RUSTFLAGS`/`RUSTDOCFLAGS` too (see `d103678`).
- `ulimit -v` wrappers break sanitizer children (`setrlimit` fails); keep the cap only on plain builds (`regular_inputs.rs` pattern).
- ASan/LSan needs ptrace; `kernel.yama.ptrace_scope=1` makes LSan die a fatal error. Environment-bound, not a leak.
- `ETXTBSY (os error 26)` when exec'ing a just-copied binary: copy to `.tmp`, chmod, then `rename` (see `4fc6246`).

## Env traps in this workspace

- `cd` is a silent no-op in the bash tool: always `env -C <dir>`.
- The `edit` tool can corrupt Rust sources on structural edits; prefer `eval` byte-exact `str.replace` or `write`.
- `git checkout <sha> -- <file>` STAGES the file (difftastic config); conflicts need take+add+continue.
- `difft` external diff hides whitespace-only diffs ("No syntactic changes"); fmt residue looks invisible. Check `git status --porcelain`, not the diff renderer.
- Unconfigured `tree-sitter` CLI can bind a stale `.so`; never trust its clean verdict alone.
- `cargo test` in `pipeline_remaining`: target name is `pipeline_remaining`, module paths like `regular_inputs::a_character_device_config_is_refused_without_reading_it`.
- Selflint warnings do not fail the gate: check exit code (`deny` count), not just the summary line.

## Warm-run cache

`sloplint`'s run cache stores only analyzed files; the store is the only prune. If skipping the store on all-hit runs (perf), keep a size check (`analyzed.len() != cached.len()`) so deleted files' entries still get pruned (`4fc6246`).
