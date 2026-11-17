---
name: rust-lane-fold-and-gate
description: "Use when verifying, repairing, or folding commits in a delegated Rust lane worktree before publishing: the gate command shape, the lint-denial root fixes, the fold choreography with its fixup-ownership rules, and the harness trap catalog (fmt residue, synthetic scaffolding, shared target dirs, yield-writers, interceptor artifacts)."
---

# Rust lane fold-and-gate procedure

Use when verifying, repairing, or folding commits in a delegated Rust lane (a worktree branch one concern per commit) in this harness, especially before publishing a stacked PR.

## Gate command shape

Every cargo/clippy/nextest invocation runs with `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR`. The host's sccache wrapper intermittently breaks clippy's rustc output parsing ("failed to parse process output: sccache ..." means nothing ran, not a lint failure). Never bare `cd` in commands: this harness's cd hook (`__zsh_like_cd`) silently retargets to the session root. Use the bash tool's cwd parameter or `git -C <dir>` and absolute paths.

## Diagnosing failures

- clippy lint denials print WITHOUT an error-code bracket; `error[E0308]`-style compile errors have one. Read a failing lane's log with `sed -n '/error/,$p' /tmp/x.log` — `grep ': error:'` misses the short format and lint denials.
- Run the diagnostic under the SAME profile as the failing gate (kernel-free workspace vs `native,fjall` vs feature sets differ); `cargo check --all-targets` alone hides feature-gated errors.
- Attribute before blaming: run the failing test at the lane's BASE tip first. A red at base is pre-existing; a green at base makes the lane's diff the cause.

## Root fixes for the common denials (never `#[allow]`)

- `expect_used` / `unwrap_used`: `match`-panic or `unwrap_or_else(|| panic!(...))`.
- `as_conversions` on `Arc::clone(&x) as _` (dyn coercion): the associated call pins `Self` from the argument, so no unsized coercion applies inside it. Use `x.clone()` (the method's result coerces at the binding annotation or field type), or move `x` when its source dies. Do NOT wrap a constructor that already returns `Arc<Self>` in another `Arc::new` — that yields `Arc<Arc<_>>`.
- `needless_pass_by_value`: take `&T` per the crate convention and update every call site.
- `unfulfilled-lint-expectations`: the refactor made the `#[expect]` unnecessary — delete the attribute.
- `many_single_char_names`: rename bindings AND their references; never run an identifier regex over comments (it mangles prose).
- `doc_markdown`: backtick the bare term at every doc site.
- `dead_code` after a deletion sweep: delete the orphaned item and migrate its remaining callers (check for a second caller before assuming one).

## Fold choreography (the fmt-residue trap)

A gate's `cargo fmt` reformats the whole worktree; its output blocks the next rebase ("Please commit or stash them"). Correct order:

1. `cargo fmt` FIRST.
2. Stage EVERY touched path explicitly (fmt residue included). Never `git add -A`/`-u`.
3. `git commit --fixup=<owning-commit>` — one fixup per owning commit; a change spanning two owners becomes two fixups.
4. `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`.
5. `cargo fmt` again — it must be a no-op (zero files changed).
6. The full gate.

Ownership rules learned by failure:
- Tree containment: a fixup targets the commit whose tree CONTAINS the lines it changes. A fixup whose hunks reference code a later commit adds will conflict at the earlier stage.
- Series-wide fmt output belongs to the LAST commit (the only stage whose tree has every line it reformats).
- If a fixup conflicts on tip-only hunks anyway: keep the stage's HEAD (`git checkout --ours`), continue the replay, then regenerate the delta at the tip and fold it into the right owner.
- Recovery from a mis-split: `git rebase --abort`, `git reset --soft HEAD~1`, `git restore --staged .`, then re-split per owner.

## Conflict-hunk audits (restacks and cherry-picks)

- A diff3 parent block (|||||||) can contain synthetic-base scaffolding — surface a stub base replicated but the real base never had. Taking "theirs" wholesale imports it. Audit every hunk against `git show <real-base>:<path>`; keep only the lane's own change.
- Never blanket `--ours`/`--theirs`; the two sides often carry different concerns in one file.
- After any worker settles (it can keep writing past its yield), audit `git log` and `git status` in its worktree; diff stray files before reverting (they may be fmt-order or a needed repair); trust the ref over the worker's reported SHAs.

## Evidence discipline

- One `CARGO_TARGET_DIR` per checkout, single-use for red/green proofs: two workspaces sharing one produce the same test-binary name (the metadata hash excludes the workspace path), so a base run silently executes the fix-built binary.
- Scan changed files for `__omp_shell` artifacts (an edit tool can leave one where a call belongs).
- A "suite compiled but the reference binary is missing" failure is environment (tier 2), not code: provision the fixture and re-run before dispatching any fixer.
