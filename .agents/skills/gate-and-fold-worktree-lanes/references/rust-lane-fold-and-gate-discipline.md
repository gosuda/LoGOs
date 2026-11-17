---
name: rust-lane-fold-and-gate-discipline
description: "Use when folding fixes into delegated Rust-lane commits, proving red/green evidence, or gating a lane before publication in a multi-worktree campaign: the fold choreography (tree-containment fixups, fmt-no-op proof), gate evidence rules (env, single-use target dirs, clippy denial reading, attribution-first), and the ten host harness traps."
---

Use when folding fixes into delegated Rust-lane commits, proving red/green evidence, or gating a lane before publication in a multi-worktree campaign. Complements the worktree-orchestration skills: this one owns the commit-fold and gate-evidence mechanics.

## Fold choreography (binding)
1. Run `cargo fmt` FIRST (it reformats the whole worktree; its output is part of the change).
2. Stage EVERY touched path explicitly (fmt residue included — never `git add -A`/`-u`).
3. `git commit --fixup=<owning-sha>` — one fixup per owning commit. Tree-containment rule: a fixup's hunks must target the commit whose tree contains the lines they touch; a change spanning two owners becomes two fixups.
4. Series-wide fmt output folds into the LAST commit (the only stage whose tree has every line it reformats). Tip-only hunks that conflict at an earlier stage: keep that stage's HEAD (`git checkout --ours`), finish the rebase, regenerate `cargo fmt` at the tip, fold into the last owner.
5. `GIT_SEQUENCE_EDITOR=true git -c rebase.updateRefs=false git rebase -i --autosquash <base>` (see traps 2).
6. `cargo fmt` again — it must be a NO-OP (zero files changed). Then the gate.

## Gate evidence (the orchestrator's, never a lane's self-report)
- Every gate command runs under `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR` (sccache intermittently breaks clippy's rustc output parsing; "failed to parse process output: sccache" means nothing ran — the RC proves nothing).
- One CARGO_TARGET_DIR per checkout, single-use for red/green proofs: cargo's artifact metadata hash excludes the workspace path, so a shared target dir serves one tree's test binary to another (false greens). Delete a lane's cache dirs after verification so the parent compiles cold.
- Read clippy denials with `sed -n '/error/,$p' <log>`: lint denials print WITHOUT error-code brackets; `--message-format=short` prints `path:line:col: error:` (grep `: error:`, not `^error`). The kernel-free workspace profile is where denied lints (`expect_used`, `as_conversions`, `needless_pass_by_value`, `unfulfilled_lint_expectations`, `doc_markdown`, `or_fun_call`, `redundant_clone`, `too_many_lines`, `many_single_char_names`) bite first.
- Attribution before blaming a lane: run the failing test at the base tip first (green there = the lane's fault). Classify environment vs code: a missing fixture binary, a stale target-dir unit set, or host oversubscription is not a code failure (cold rebuild to see the true error set).
- A red lane's finisher brief says "enumerate every defect in one pass" (the compiler + `--no-fail-fast`) — peeling layer by layer wastes rounds.

## Harness traps (this host)
1. edit/write tools resolve RELATIVE paths at the session root (the main checkout), not a worker's worktree — absolute paths always; verify with `git -C <wt> diff --no-ext-diff --stat` (difft hides +/- lines).
2. `rebase.updateRefs=true` is repo-wide: a detached replay whose range contains a branch tip injects an `update-ref` todo that MOVES the branch ref mid-rebase. Pass `-c rebase.updateRefs=false`; move refs manually at the end.
3. `sed c\` one-liners silently drop their replacement text — use the edit tool.
4. Bare `cd` in a command can silently retarget to the main checkout (broken `__zsh_like_cd` hook) — use the bash tool's `cwd` parameter or `git -C`.
5. The branchless autosquash RESURRECTS abandoned fixups by subject — discard an abandoned fold via `git rebase --abort`, and rename fixup subjects if it will not land.
6. Edits can leave interceptor artifacts (`__omp_shell("...")`) in source where an `assert!` belongs — grep changed files for `__omp` before yielding.
7. A cherry-pick conflict's diff3 parent block (`|||||||`) can hold synthetic-base stub lines the real base never had — audit every hunk against `git show <base>:<path>`; keep only the lane's own change.
8. A worker keeps writing after its yield ("final status" can describe a state its writes never reached) — trust `git log` over reported SHAs; diff any stray file before reverting it (it may be fmt-order or a needed repair).

## Coercion idiom (recurs in test migrations)
`Arc::clone(&x) as _` is denied; the lint-clean form for a concrete `Arc<T>` feeding an `Arc<dyn Trait>` binding is `x.clone()` where `x: Arc<T>` (the method's result coerces at the let/field), NOT `Arc::clone(&x)` (pinned Self blocks the coercion) and NOT a double `Arc::new(...)` wrap when the constructor already returns `Arc`. Keep the clone only where the concrete handle genuinely survives (two-view duplication); otherwise plain move.

## Report discipline
Per fix: file:line, before/after quotes. Per fixup: owner mapping. Final commit list, both gate RCs, and a fmt no-op proof. Dispositions (FIXED / REFUTED-with-quote / non-reproducing-with-evidence) — never fix at a non-root, never suppress a lint.
