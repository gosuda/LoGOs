---
name: gate-and-fold-worktree-lanes
description: "Use when the task is one of the Lane gate and fold procedures: Procedure gates, folds, or publishes a delegated lane's commits: fixup ownership, fmt residue, or red/green proof. Read the matching references/<slug>.md for the situation detail."
---

Use when gating, repairing, folding, or publishing a delegated implementer or fixer lane in a per-target git worktree (multi-lane campaigns, stacked-PR waves). Covers the harness traps that fake or lose work, the fold choreography that keeps atomic commits, and the gate conventions.

## Fold choreography (binding)
A gate's `cargo fmt` reformats the whole worktree and leaves residue that blocks the next rebase ("Please commit or stash them"). Correct order: `cargo fmt` FIRST -> stage EVERY touched path explicitly (fmt residue included) -> `git commit --fixup=<owning-commit>` -> `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>` -> `cargo fmt` again (must be a no-op) -> gate. Stage explicit paths only (never `git add -A`/`-u` in a lane holding delegated work).

## Fixup-split rule
One fixup per owning commit. If a change spans files written by different commits, split it: each file's fixup targets the commit that shaped that file. A fixup whose hunks reference regions added by LATER commits conflicts at its stage. Recovery: `git rebase --abort`, `git reset --soft HEAD~1`, `git restore --staged .`, re-split per owner, autosquash again. If tip-only hunks still conflict: `git checkout --ours <file>`, `git add`, `git rebase --continue`, then re-run `cargo fmt` at the tip (deterministic regeneration) and fold that into the last owner.

## The trap classes
1. TARGET-DIR COLLISION: two worktrees sharing one CARGO_TARGET_DIR serve each other's test binaries (cargo's metadata hash excludes the workspace path). A base-red proof then silently runs the fix-built binary. RULE: one CARGO_TARGET_DIR (and TMPDIR) per checkout, single-use for red/green proofs. A pass claimed from a shared target dir is unearned.
2. SESSION-ROOT PATH RESOLUTION: the edit/write tools resolve RELATIVE paths at the session root (the main checkout), not the worker's worktree, regardless of any bash `cd`. RULE: absolute paths for every read/write; verify each edit with `git -C <worktree> diff --no-ext-diff --stat`; after every agent wave re-check the main checkout baseline (expected: exactly the user's own dirty file(s)).
3. WRONG-DIRECTORY `cd`: a broken shell hook can shadow `cd` and silently retarget commands to the main checkout (or fail with "command not found: __zsh_like_cd"). RULE: never bare `cd`; use the bash `cwd` parameter or `git -C`/absolute paths.
4. SYNTHETIC-SCAFFOLDING IN CONFLICT HUNKS: a cherry-pick/rebase conflict's diff3 parent block (|||||||) can contain stub-base scaffolding the real base never had. Taking "theirs" wholesale imports it and can reorder lifecycle calls (e.g. a reconcile before a checkpoint config). RULE: audit every hunk against the real base's file (`git show <base-sha>:<path>`); keep only the lane's own change.
5. INTERCEPTOR ARTIFACTS IN SOURCE: an edit can leave `__omp_shell("...")` or similar harness markers where a call or assert belongs (compiles as E0425 + a syntax error). RULE: scan changed test files for `__omp_shell`/`__omp_` before yielding a lane; a paren-aware call-site audit does not see inside strings.
6. YIELD-WRITER DRIFT: a worker can keep writing after its yield; its "final status" message may describe a branch state its writes never reached. RULE: after any worker settles, audit `git log` + `git status` in its worktree, diff any stray file before reverting (it may be fmt-order or a needed repair), fold or discard deliberately, and trust the ref over the worker's reported SHAs.
7. SCCACHE ENV: the wrapper intermittently breaks clippy's rustc output parsing ("failed to parse process output: sccache ..."). That RC=1 is the environment; nothing ran. RULE: prefix every gate command with `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR`.

## Gate conventions
Run gates under the env prefix above. Distinguish the CI-honesty tiers: suite ran and passed | compiled but the test binary could not link | nothing ran (missing fixture, e.g. a pinned reference binary absent -> provision it and rerun; that red is environment, not code). Clippy lints print WITHOUT an error-code bracket and short-format errors are prefixed `path:line:col: error:` — dump the log and read its `/error/` region rather than grepping `^error`. Denials under `-D warnings` get root fixes (a reference param, a moved value instead of a clone, a deleted dead item, a split long function), never `#[allow]`. When a fixer's blind-written pin fails, read the pin's scenario against the implementation's semantics before changing either — the pin often encodes intent, not the real state sequence.

## Attribution before repair
When a gate is red on a restacked or repaired lane, run the failing test at the base tip first (in its own target dir). Green at base proves the lane at fault; red at base means pre-existing (quote the baseline signature, do not fix inside the lane).


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `rust-lane-fold-and-gate` | Use when verifying, repairing, or folding commits in a delegated Rust lane worktree bef... | [rust-lane-fold-and-gate.md](references/rust-lane-fold-and-gate.md) |
| `rust-lane-fold-and-gate-discipline` | Use when folding fixes into delegated Rust-lane commits, proving red/green evidence, or... | [rust-lane-fold-and-gate-discipline.md](references/rust-lane-fold-and-gate-discipline.md) |
| `fold-and-gate-rust-lanes` | Use when landing, folding, or gate-verifying delegated Rust lanes in per-target git wor... | [fold-and-gate-rust-lanes.md](references/fold-and-gate-rust-lanes.md) |
| `worktree-lane-fold-and-gate` | Use when folding fixes into a delegated worktree lane's commits and gate-verifying it b... | [worktree-lane-fold-and-gate.md](references/worktree-lane-fold-and-gate.md) |
| `delegated-lane-gate-and-fold-traps` | Use when gating, folding, or publishing subagent-implemented Rust lanes in per-target g... | [delegated-lane-gate-and-fold-traps.md](references/delegated-lane-gate-and-fold-traps.md) |
| `delegated-lane-gate-traps` | Use when gating, folding, or publishing subagent-implemented Rust lanes in per-target g... | [delegated-lane-gate-traps.md](references/delegated-lane-gate-traps.md) |

## Absorbed situations

- skill://gate-and-fold-worktree-lanes/references/verify-delegated-rust-lane-before-publish.md (references/verify-delegated-rust-lane-before-publish.md): Use when gating and publishing a subagent-implemented Rust lane: independent gate re-verification, red/green attribution, conflict-hunk audits, and the five har
