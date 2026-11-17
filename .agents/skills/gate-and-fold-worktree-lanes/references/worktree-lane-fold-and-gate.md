---
name: worktree-lane-fold-and-gate
description: "Use when folding fixes into a delegated worktree lane's commits and gate-verifying it before publication: the fmt-first fold choreography, the seven harness traps that fake or lose work (target-dir collisions, session-root path leaks, synthetic scaffolding, interceptor artifacts, cd-hook retargeting, yield-writers, fmt residue), base-tip attribution for red gates, and the kernel-free clippy denial fixes."
---

# Worktree lane fold and gate choreography

Run this whenever a delegated lane (a subagent's worktree branch) must have fixes folded into its commits and be gate-verified before publication — the multi-worktree campaign loop: implementer returns, orchestrator repairs, folds, gates, publishes.

## Fold choreography (binding, in order)

1. Run `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR cargo fmt` FIRST. It reformats the whole worktree; its output is part of the change.
2. Read `git status --porcelain`. Stage EVERY file the work touched (fmt residue included) by EXPLICIT path. Never `git add -A` or `-u` — a staged set from an earlier gate gets swept into the wrong commit and the autosquash then conflicts.
3. `git commit --fixup=<owning-commit-sha>` — one fixup per owning commit. Find the owner with `git log -S '<the changed symbol>' --format=%h <base>..HEAD | tail -1`.
4. `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`. The tree must be CLEAN first: an unstaged file blocks the rebase with "Please commit or stash them".
5. Re-run `cargo fmt` — it must be a NO-OP (zero files changed). Then the full gate.
6. Gate: the ci-pr.sh clippy lane (all profiles) + `cargo nextest run` over the touched crates + `./scripts/ci-pr.sh deny` when any Cargo.toml changed. Run clippy's log to a file and read its error region: lint denials print WITHOUT an error-code bracket (`error: this argument is passed by value...`), so `grep error\[E` and `grep ': error:'` both miss them. Use `sed -n '/error/,$p'`.
7. A green gate proves the FINAL TREE; the fixups must already be folded.

## Trap classes (each fakes or loses work; detect before acting)

- TARGET-DIR COLLISION: two worktrees sharing one CARGO_TARGET_DIR serve each other's test binaries (cargo's metadata hash excludes the workspace path). A base-red proof then fake-greens. One target dir per checkout, single-use for red/green proofs; a pass from a shared dir is unearned.
- SESSION-ROOT PATHS: the edit/write tools resolve RELATIVE paths at the session root (the main checkout), not the worker's worktree, regardless of bash cwd. Require ABSOLUTE paths in every brief; verify each edit with `git -C <worktree> diff --no-ext-diff --stat`. A leak leaves the main checkout dirty: snapshot the file (`cp`), check whether the worktree has the same change, then `git checkout -- <file>` on the main checkout only after the work exists in the worktree.
- SYNTHETIC-SCAFFOLDING: a cherry-pick/rebase conflict's diff3 parent block (|||||||) can carry lines a stub base replicated but the real base never had. Taking "theirs" wholesale imports them. Audit every hunk against `git show <real-base-sha>:<path>`; keep only the lane's own change.
- INTERCEPTOR ARTIFACTS: an edit can leave `__omp_shell("...")` (or similar harness markers) in source where a call belongs — it fails as E0425 plus a syntax error. Scan changed files for `__omp_`, `TODO`, `FIXME`, `XXX` before yielding a lane.
- CD-HOOK FAILURE: bare `cd` in a compound bash command can fail (`__zsh_like_cd` not found) and every later line then runs in the WRONG directory, making a base proof run the fix tree. Never use bare `cd`; use the bash tool's cwd parameter or `git -C`/absolute paths. Attribute outputs by content, not by assumption.
- YIELD-WRITER: a worker keeps writing after its yield; its "final" message can describe a branch state its writes never reached. Trust `git log`/the ref over reported SHAs; diff any stray file before reverting (it may be fmt order or a needed repair); fold or discard deliberately.
- FMT RESIDUE: a gate's `cargo fmt` leaves workspace-wide unstaged rewrites that block the next rebase. The fold choreography's fmt-first + full staging is the cure.

## Attribution discipline

A red gate gets attributed before it gets fixed: run the failing test at the BASE tip first (its own target dir). Green at base = the lane's regression (fix in the lane's commits). Red at base = pre-existing (quote the baseline signature; the lane publishes on its own merits).

## Lint-conformance fixes (the kernel-free profile's usual denials)

- `clippy::needless_pass_by_value` -> take `&T` per the crate's existing convention; update EVERY call site (enumerate them in the report).
- `unfulfilled-lint-expectations` -> the refactor shrank the function; DELETE the `#[expect]`.
- `expect_used` -> a `match`/`unwrap_or_else(|| panic!(...))` keeps behavior without the denied method.
- `as_conversions` on `Arc::clone(&x) as _` -> hold one `Arc::new(...)` and derive both the concrete and dyn views via `x.clone()` with the coercion at the let binding. (An `Arc::clone` generic call does NOT coerce through the annotation; the coercion applies to the call result.)
- A name-collision E0252 after hoisting an import: the hoist must MOVE it (delete the old one), not add a second.

## Publication

Force-with-lease only against the fetched old SHA: `git push --force-with-lease=<branch>:<old-sha> origin <branch>`. Adding a commit on top needs no force; keep the lease anyway. A fix whose parent PR MERGED meanwhile is stranded: route it to a small follow-up PR whose body names the merge and what it carries. PR bases follow the campaign's stack index; a missing base branch means waiting, not flattening the stack.
