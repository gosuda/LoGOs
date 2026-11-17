---
name: delegated-lane-gate-traps
description: "Use when gating, folding, or publishing subagent-implemented Rust lanes in per-target git worktrees: the seven harness traps that fake or lose work, the fmt-residue fold choreography, the kernel-free clippy denial classes, and the push/reply discipline. Not for single-checkout inline edits."
---

# Delegated lane gate discipline (bitcoin-rs / Rust worktree lanes)

Verification loop for work produced by subagent lanes in per-target git worktrees, as used by the decomplexify campaign (gosuda/bitcoin-rs). Each rule came from a real failure that faked or lost work.

## The trap classes (each caught by a gate, never by luck)

1. **Target-dir collision.** Two worktrees sharing one `CARGO_TARGET_DIR` produce the same test-binary filename (cargo's metadata hash excludes the workspace path), so a base-red proof run executes the fix-built binary and reports false green. Rule: one `CARGO_TARGET_DIR` (and `TMPDIR`) per checkout — single-use for red/green proofs. A pass from a shared target dir is unearned.
2. **Session-root path resolution.** The `edit`/`write` tools resolve RELATIVE paths at the session root (the main checkout), not the worker's worktree, regardless of bash `cd`. Rule: ABSOLUTE paths for every read/write; verify each edit with `git -C <worktree> diff --no-ext-diff --stat`; the main checkout must end at exactly its baseline (e.g. ` M AGENTS.md`).
3. **Broken `cd` hook.** A body `cd` can fail with `error: command not found: __zsh_like_cd`, silently leaving the command in the wrong directory. Rule: never bare `cd`; use the bash tool's `cwd` parameter or `git -C`/absolute paths.
4. **Synthetic-scaffolding leak.** A cherry-pick conflict's diff3 parent block (`|||||||`) can contain stub-base surface the real base never had; taking "theirs" wholesale imports it. Rule: audit every conflict hunk against `git show <real-base>:<path>`; keep only the lane's own change. Attribution first: run the failing test at the base tip before blaming the lane.
5. **Interceptor artifacts.** An edit can leave `__omp_shell("...")` in Rust source where an `assert!` belongs (E0425 + syntax error). Rule: scan changed test files for `__omp_shell`, `__omp_`, and similar markers; a paren-aware call-site audit does not see inside string literals.
6. **Yield-writer rule.** A worker keeps writing after its yield; its "final" report can describe a ref its writes never reached. Rule: after any worker settles, audit `git log` + `git status`, diff any stray file before reverting (it may be fmt-order or a needed repair), fold or discard deliberately, and trust the ref over the reported SHAs.
7. **Blind pins.** An edit-only subagent writes failing-first tests it never runs; the pin can encode intent rather than the real scenario (e.g. claiming a strict-older removal when a same-stamp sibling makes it a tie). Rule: the orchestrator's gate runs every pin; a failing new pin is repaired at its scenario root, not weakened.

## Fold choreography (the fmt-residue trap)

A gate's `cargo fmt` reformats the whole worktree and leaves residue that blocks the next rebase ("Please commit or stash them"). Correct order:

1. `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR cargo fmt` FIRST.
2. Stage EVERY touched path explicitly (fmt residue included). Never `git add -A`/`-u`.
3. `git commit --fixup=<owning-commit>` (the commit whose concern the fix extends; split fixups per owning commit).
4. `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`.
5. `cargo fmt` again — must be a NO-OP.
6. Gate. If the rebase conflicts, `git rebase --abort`, `git reset --soft HEAD~N`, unstage, and re-split the fixups cleanly.

## Gate command set

Every command runs under `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR` (the sccache wrapper intermittently breaks clippy's rustc output parsing — "failed to parse process output: sccache ..." means nothing ran, not a lint).

- `cargo fmt` (then prove no-op), `./scripts/ci-pr.sh clippy` (all four profiles), `cargo nextest run` over the touched crates.
- `./scripts/ci-pr.sh deny` when any `Cargo.toml`/`Cargo.lock` changed.
- Read clippy denials with `./scripts/ci-pr.sh clippy > /tmp/x.log` then `sed -n '/error/,$p' /tmp/x.log` — lint denials print WITHOUT an error-code bracket, and `--message-format=short` lines start with `path:line:col: error:` (so `grep '^error'` misses them).

## Kernel-free profile denial classes seen under `-D warnings`

`clippy::needless_pass_by_value` (take `&` per the crate convention and migrate every call site), `clippy::expect_used` / `unwrap_used` (use `match` + `panic!`), `clippy::as_conversions` (drop ` as _`; the annotation coerces, or move the already-`Arc` value), `clippy::redundant_clone` (move where the source dies; clone only for genuine two-view duplication), `unfulfilled-lint-expectations` (a refactor that shortens a function makes its `#[expect(too_many_lines)]` an error — delete the attribute), `unused_imports` after a sweep, and feature-dependent imports (a `#[cfg(test)] use` with unconditional callers fails the plain lib build — hoist or de-gate the import).

## Publishing discipline

- Verify subagent gate claims independently before pushing; rebase onto the fresh base tip first, then re-gate (same-block races give stale results).
- Push with `--force-with-lease=<branch>:<old-remote-sha>`; a commit added on top needs no force but keep the lease.
- A PR whose parent MERGED strands its fix: route it to a small follow-up PR with the merge-guard disclosure, never force onto the deleted branch.
- Never blanket-revert a worktree file holding delegated work: diff first; `git checkout --` can destroy uncommitted edits.
