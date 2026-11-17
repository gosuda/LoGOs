---
name: worktree-lane-gate-traps
description: "Use before trusting any delegated worktree lane's gate, red/green proof, or restack in a multi-worktree campaign: the seven harness traps (shared CARGO_TARGET_DIR false greens, session-root edit-path leaks, wrong-directory cd, synthetic-scaffolding conflict hunks, interceptor artifacts in source, sccache gate environment, error-output capture) and their recovery rules."
---

# Worktree lane gate traps

Before trusting any delegated lane's gate, red/green proof, or restack in a
multi-worktree campaign (Rust/cargo especially), run this checklist. Each
item is a demonstrated way a green result fakes itself or real work vanishes.

## 1. Target-dir single-use (red/green proofs)

Two worktrees sharing one `CARGO_TARGET_DIR` produce the SAME test-binary
filename: cargo's metadata hash excludes the workspace path. A base-red run
then silently executes the fix-built binary and reports false green.

- RULE: one `CARGO_TARGET_DIR` and `TMPDIR` per checkout, including every
  temporary/base worktree used for failing-first evidence. A target dir that
  another checkout has already built into proves nothing: wipe to virgin or
  use a fresh one.
- Symptom: a "base" run passes in ~0.5s where the expected failure blocks
  for tens of seconds, or a patch "does not apply" while tests still run.

## 2. Absolute paths in edit/write tools

The edit/write tools resolve RELATIVE paths at the SESSION ROOT (the main
checkout), not the agent's worktree, regardless of any `cd`. Delegated edits
land in the wrong tree.

- RULE: brief every worker to use ABSOLUTE paths and to verify each edit
  with `git -C <worktree> diff --no-ext-diff --stat` (plain `difft` hides
  +/- lines; pass `--no-ext-diff` to git).
- Recovery: copy the leaked version into the worker's worktree FIRST, then
  `git checkout -- <file>` in the main checkout. Snapshot with `cp` before
  any restore; never blanket-revert a worktree holding uncommitted work.
- Keep a main-checkout baseline (`git status --porcelain` expected set) and
  re-check after every agent wave.

## 3. Wrong-directory execution

A broken shell function can shadow `cd` (`command not found: __zsh_like_cd`)
so a `cd && ...` chain runs in the PREVIOUS directory. Attribution by
content, not assumption: every command in a proof run names its target with
an absolute path or `git -C`; `cargo --manifest-path <abs>/Cargo.toml`.

## 4. Synthetic-scaffolding leaks in conflict hunks

When cherry-picking or rebasing a lane built on a synthetic/stub base, the
conflict's diff3 parent block (|||||||) can contain lines the STUB replicated
but the real base never had. Taking "theirs" wholesale imports them and
breaks base behavior (observed: an early `reconcile_at_boot` smuggled ahead
of `configure_checkpointing`, failing a recovery test).

- RULE: audit every conflict hunk against the REAL base's file content
  (`git show <base-sha>:<path>`); keep only the lane's own change.
- Attribution: run the failing test at the base tip first. Green at base
  proves the lane's change at fault; red at base makes it pre-existing.

## 5. Interceptor artifacts in source

An edit can leave a harness artifact such as `__omp_shell("...")` in code
where a function call belongs. It compiles as an unknown-name error plus a
syntax error. Scan changed files for `__omp_shell`, `__omp_`, and similar
markers before yielding a lane; a call-site audit does not see inside
string literals.

## 6. Gate environment

Run every gate command under `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR`
(plus a per-checkout `CARGO_TARGET_DIR`/`TMPDIR` as in item 1). The sccache
wrapper intermittently breaks clippy's rustc output parsing: the string
"failed to parse process output: sccache ..." means the environment failed,
NOT a lint — nothing ran.

## 7. Error-output capture

`cargo --message-format=short` prints errors as `path:line:col: error: msg`
— a grep anchored at `^error` misses them. Clippy lint denials render as
`error: <sentence>` with no `[E0xxx]`. Pattern: `grep -E ': error:|error\[E|^error'`,
and always capture the tail of a failing lane plus its exit code unmasked
(no pipes around the command whose RC you report).

## Discipline summary

Lanes edit and commit; the orchestrator gates, attributes, and publishes.
Re-verify every subagent's gate independently before publication. Fixups
fold into their owning commit; the gate proves the final tree. Lease-push
against fetched remote SHAs. Record traps in the campaign ledger as they are
found and broadcast the rule to all live workers immediately.
