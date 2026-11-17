---
name: cargo-worktree-build-dir-isolation
description: "Use when running cargo gates (clippy, nextest, check) in more than one git worktree of the same Rust workspace, or when a gate result in a sibling worktree looks impossible, stale, or contaminated."
---

# Isolate cargo build and target dirs per git worktree

## Rule
Give every worktree its own `CARGO_TARGET_DIR` and `CARGO_BUILD_BUILD_DIR`. Never point two worktrees of one workspace at the same pair, even when the worktrees sit at different paths.

## Why
Cargo hashes workspace member units from package-relative paths. A sibling worktree with different sources can reuse the other tree's fresh-looking artifacts. Observed symptom: `Checking` lines skipped the `wire` and `storage` crates, and `node` failed with "missing trait items" that exist only in the other worktree's `wire`. The gate result describes the wrong sources.

## Procedure
1. Build the env per tree: `<gates>/<tag>-build` and `<gates>/<tag>-target`, plus a separate pair for proof runs (Kani, extract_lean).
2. A temporary worktree used to check an intermediate commit gets its own pair. Delete the pair and `git worktree remove --force` the tree afterwards.
3. Treat any gate run in a shared pair as unproven. Rerun it in an isolated pair before you quote it.
4. Check disk first: each pair is about 17 GB for this workspace.

## Companion checks
- A prefix-filtered gate (one test selector per change) is not a full-suite run. Run the whole package suites before you commit: here eight projection tests failed that the filtered gates never ran.
- Prove an "unrelated failure" by running the same test on the base commit plus only the unrelated change, and quote the identical error.
- Reproduce a suspicious full-suite failure in the old tree before you assign a cause.
