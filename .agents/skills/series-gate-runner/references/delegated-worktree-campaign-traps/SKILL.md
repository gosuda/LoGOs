---
name: delegated-worktree-campaign-traps
description: "Operational traps when orchestrating multi-worktree campaigns: session-root paths, shared target dirs, cd hook races, synthetic scaffolding, interceptor artifacts, sccache environments, and gate conventions."
---

# Delegated worktree campaign traps

Seven ways this harness fakes, corrupts, or loses delegated work. Each was
caught live in one campaign; each rule below is load-bearing.

## 1. Session-root path resolution
The edit/write tools resolve RELATIVE paths against the session root (the
main checkout), not the worker's `.outline/pr-wt/<id>` worktree, regardless
of any bash `cd`. Hand edits with relative paths land in the main checkout.
RULE: every brief states "ABSOLUTE paths for every read and write"; every
worker verifies each edit with `git -C <worktree> diff --no-ext-diff --stat`.
Recovery: copy the leaked file into the worker's worktree first, then
`git -C <main> checkout -- <file>`. The main checkout's end state is a named
baseline (e.g. exactly one user-modified file); check it after every wave.

## 2. Shared CARGO_TARGET_DIR fakes red/green
Two checkouts sharing one target dir produce the SAME test-binary filename
(cargo's metadata hash excludes the workspace path), so a base-red proof run
silently executes the fix-built binary and reports false green.
RULE: one target dir (and TMPDIR) per checkout, single-use for any
failing-first proof, including temporary base worktrees. A pass claimed from
a shared or previously-used target dir is unearned; wipe to virgin and re-run.

## 3. Broken cd silently retargets the shell
A shell hook can shadow `cd` (e.g. `__zsh_like_cd` not found), leaving every
following command in the PREVIOUS cwd — a "base" proof then runs in the fix
worktree. RULE: prefer `git -C <dir>` and tool `cwd` params; when a pipeline
behaves impossibly, verify WHICH directory ran by content (e.g. `rev-parse
HEAD`), never by assumption.

## 4. Synthetic-scaffolding leak through conflict hunks
A cherry-pick conflict's diff3 parent block (|||||||) can contain
synthetic-base scaffolding — surface a stub base replicated but the real
base never had. Taking "theirs" wholesale imports it (an early
`reconcile_at_boot` once broke a recovery path).
RULE: audit every conflict hunk against the REAL base's content
(`git show <base>:<path>`); keep only the lane's own change.
Attribution discipline: run the failing test at the base tip before blaming
the lane; green at base proves the lane at fault.

## 5. Interceptor artifacts in source
An edit can leave `__omp_shell("...")` or similar markers in code where a
call belongs. It surfaces as odd compile errors (E0425 plus a syntax error).
RULE: scan changed files for `__omp_shell`, `__omp_`, `MUTATION`, `TODO`,
`FIXME`, `unimplemented!`, `todo!(`, `XXX` before yielding a lane. A
paren-aware call-site audit does not see inside string literals.

## 6. Gate environment
The sccache wrapper intermittently breaks clippy's rustc output parsing
("failed to parse process output: sccache ..."); CLIPPY_RC=1 with that cause
means nothing ran. RULE: every gate command runs under
`env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR`, with a per-worktree
CARGO_TARGET_DIR. Classify three tiers honestly: suite ran and passed /
compiled but the binary could not link / nothing ran.

## 7. Feature-dependent imports mask plain-lib breakage
A `#[cfg(test)]`-gated import covers every test build while the plain lib
build fails; the worker's `--all-targets` check passes. A hoisted import
that ADDS without removing the old one then trips E0252 (duplicate name) in
another profile. RULE: the orchestrator's gate runs clippy's workspace
profile plus the crate profiles; when hoisting an import, move it (delete
the original). Read full diagnostics: clippy lint denials print WITHOUT
error-code brackets, so grep unanchored (`grep -E ': error:|error\['`) or
dump the log; a first-error-only read hides the rest.

## Gate discipline
- Fixups fold into their owning commit (`git commit --fixup=<sha>` +
  `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`); the gate
  proves the final tree.
- Stage explicit paths only, never `git add -A`.
- After any delegated wave: re-run the main-checkout baseline, and hash each
  worktree's whole diff twice (about 90 seconds apart) before trusting a
  settled tree (write-after-yield).
- Never blanket-revert a worktree file that holds delegated uncommitted work;
  snapshot with `cp` and restore only the mutated file.
- A report's gate claims are evidence, not truth: re-run the gate
  independently before publishing any delegated lane.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `worktree-campaign-harness-traps` | Use when orchestrating delegated implementer lanes across git worktrees in this harness... | [worktree-campaign-harness-traps.md](references/worktree-campaign-harness-traps.md) |

