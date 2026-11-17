---
name: sloplint-selflint-gate
description: "Sloplint linter engineering, verification, and release playbook: local release selflint CI gate reproduction, tests-into-src traps, fixture wave adapter defect fixes, tree-sitter adapter gap debugging, AST schema dumps, cross-platform CI runtime traps on macOS and Windows, TSan and ASan sanitizer recipes, c4 performance verdicts, vendored grammar verification, local cross-target clippy and actionlint gates, byte-identical output preservation proofs for optimizations, multi-remote publish topology, sanitizer host exclusions, selflint delta comparisons, warm run phase profiling, and parallel-worker worktree traps."
---

Use when the sloplint CI `test` jobs fail on every platform while lint/deny/Analyze pass, or before pushing any change that moves tests or edits assertions in `crates/sloplint/src`.

## The gate

`ci.yml` runs, inside every `test` job after the workspace tests:

```
cargo build --release --locked
./target/release/sloplint check crates --format agent --strictness standard --mode threshold --fail-on deny
```

The repo lints its own source at deny level. Reproduce locally with exactly that command before pushing; exit 0 with zero `deny:` lines is the pass condition.

## The exemption boundary

Assertions under `crates/*/tests/` are exempt from `agent/informative-assertions`; assertions inside `#[cfg(test)]` modules under `src/` are NOT. Moving a test from `tests/` into a `src/` unit module without adding failure messages to every bare `assert!`/`assert_eq!` turns the self-lint red on all six platforms while the workspace tests stay green locally. Give each moved assertion a short message naming the broken expectation, in the file's existing lowercase-clause style.

## Traps seen

- A fix agent may report "deny-neutral vs HEAD" — irrelevant: the gate is a hard pass, not a delta against a baseline.
- The release binary analyzing the source does not need rebuilding when only the analyzed source changed; rebuild when the linter's own rule code changed.
- `--fail-on deny` means medium/low self-lint findings do not fail CI; only fix denies, do not gold-plate.
- Cache shards are `blake3(payload) ++ postcard payload` (cache VERSION 4). A test that plants bytes in a shard must edit only bytes after offset 32 and rewrite the digest, or the shard is rejected and recomputed. This applies to planted-link refusal tests too: an unsigned forgery hides a read-through regression.
- `git diff` on this host runs difftastic as an external driver; pass `--no-ext-diff` when the output feeds `git apply` or a patch file.
- `cargo fmt` fails in a worktree nested under the repo (vendor crates resolve to the outer workspace). Put gate worktrees under `/tmp`; `cargo build --manifest-path` still works from a nested worktree.
- Parallel workers told to edit an isolated worktree still write to the main checkout when their edit tool resolves relative paths against the main cwd. Give absolute worktree paths in every brief, and diff main vs worktree before transplanting.
- `cargo-zigbuild` and `cargo xwin` cross builds can leave untracked `vendor/tree-sitter-*/a.o` files; remove them before checking `git status`.
- Smoke runs need `XDG_CACHE_HOME` outside the project root; a cache home inside it is refused with a warning, so the "warm" run is cold.
- `.outline/audit/` holds 11 git-tracked files from an earlier workflow audit, although `~/.gitignore` ignores `.outline/`. Never move or archive them; put a new audit campaign in its own subdirectory (for example `.outline/audit/campaign-<name>/`).
- The release binary is about 61 MiB and the cache key hashes all of it; `config_key` streams it through `blake3::Hasher::update_reader`. Never shorten what is hashed (a sampled key reuses stale findings across rebuilds).
- Gate evidence in PR bodies must name the revision each check ran on; rerun cross clippy, deny, and sanitizers after any production change.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://sloplint/references/sloplint-selflint-gate/references/fixture-wave-adapter-defect-pass.md` | When parallel fixture workers report adapter-impossible skips, the real fixes are small adapter unwraps (child_by_fie... | [skill://sloplint/references/sloplint-selflint-gate/references/fixture-wave-adapter-defect-pass.md](references/fixture-wave-adapter-defect-pass.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-adapter-gap-debug.md` | Debug silently-inert rules in the sloplint tree-sitter adapters: schema check, AST dump, wrapper-node unwrap | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-adapter-gap-debug.md](references/sloplint-adapter-gap-debug.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-ci-and-publish-facts.md` | Verified sloplint CI/publish facts: remote topology, xwin/zigbuild clippy gates, fmt-vendor and APFS/cfg(unix) traps,... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-ci-and-publish-facts.md](references/sloplint-ci-and-publish-facts.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-cross-platform-runtime-traps.md` | Use when sloplint CI fails on macOS or Windows despite Linux tests and cross-target Clippy passing. | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-cross-platform-runtime-traps.md](references/sloplint-cross-platform-runtime-traps.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-final-gate-recipes.md` | Re-run sloplint final evidence gates: TSan/ASan sanitizer recipes, c4 perf harness, CLI acceptance runner, and the ho... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-final-gate-recipes.md](references/sloplint-final-gate-recipes.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-grammar-gate-recipe.md` | Run sloplint vendored-grammar verification: raw-tree verdict, sanitizer recipe, corpus differential, and the repo's e... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-grammar-gate-recipe.md](references/sloplint-grammar-gate-recipe.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-local-cross-gates.md` | Run cross-target clippy and actionlint gates locally for the sloplint repo; traps for CARGO_BUILD_BUILD_DIR, cargo-xw... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-local-cross-gates.md](references/sloplint-local-cross-gates.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-output-preserving-perf-change-proof.md` | Use when landing a sloplint performance change that must keep output byte-identical: clean baseline worktree build, l... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-output-preserving-perf-change-proof.md](references/sloplint-output-preserving-perf-change-proof.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-publish-topology.md` | Publish sloplint branches: push to upstream GitHub, PR same-repo; origin is the GitLab mirror | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-publish-topology.md](references/sloplint-publish-topology.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-sanitizer-host-exclusions.md` | Use when running TSan/ASan gates on sloplint at /home/alpha/lint/complexity-linter; two tests are host-incompatible w... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-sanitizer-host-exclusions.md](references/sloplint-sanitizer-host-exclusions.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-selflint-delta.md` | Use when reporting how a sloplint change moved selflint findings: measure like-for-like with one binary across a base... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-selflint-delta.md](references/sloplint-selflint-delta.md) |
| `skill://sloplint/references/sloplint-selflint-gate/references/sloplint-warm-run-phase-profile.md` | Use when a sloplint warm or cold run is slow, a perf finding names a stage, or c4 ratios need attribution: phase-time... | [skill://sloplint/references/sloplint-selflint-gate/references/sloplint-warm-run-phase-profile.md](references/sloplint-warm-run-phase-profile.md) |
