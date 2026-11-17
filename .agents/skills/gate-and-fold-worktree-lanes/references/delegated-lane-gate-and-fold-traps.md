---
name: delegated-lane-gate-and-fold-traps
description: "Use when gating, folding, or publishing subagent-implemented Rust lanes in per-target git worktrees (multi-lane campaigns, stacked-PR waves): the eight harness traps that fake or lose work, the fold choreography that keeps atomic commits, and the lint-conformance fixes that the kernel-free clippy profile demands."
---

# Delegated lane gates and folds

Every trap here has faked or lost real work in a live multi-lane campaign. The gate is the truth; the worker's report is a claim.

## The eight traps

1. **Session-root path resolution.** The edit/write tools resolve RELATIVE paths at the session root (the main checkout), not the worker's worktree, regardless of any bash `cd`. Workers MUST use absolute paths and verify each edit with `git -C <worktree> diff --no-ext-diff --stat`. The main checkout's end state is its known baseline (e.g. exactly one user file modified); re-check it after every wave (Gate B).
2. **Shared CARGO_TARGET_DIR fakes red/green.** Two checkouts sharing one target dir produce the SAME test-binary filename (cargo's metadata hash excludes the workspace path), so a base-red proof can silently execute the fix-built binary. One target dir per checkout, SINGLE-USE for failing-first evidence.
3. **Broken `cd` hook.** A bare `cd` in a bash command can fail with `__zsh_like_cd: command not found` and silently leave the command running in the wrong directory (often the main checkout). Use the bash tool's `cwd` parameter, `git -C`, and absolute paths. Attribute every result by content, not assumption.
4. **Synthetic-scaffolding leaks through conflict hunks.** When cherry-picking or rebasing a lane built on a stub base, the diff3 parent block (`|||||||`) can contain surface the stub replicated but the real base never had. Taking "theirs" wholesale imports it (an extra call in the wrong order breaks a recovery path). Audit every conflict hunk against the real base's file: `git show <base-sha>:<path>`. Attribute first: run the failing test at the base tip before blaming the lane.
5. **Interceptor artifacts in source.** An edit can leave a harness artifact like `__omp_shell("...")` where an `assert!` belongs. Scan changed files for `__omp_` and similar markers before yielding a lane; a call-site audit does not see inside string literals.
6. **fmt residue blocks every rebase.** A gate's `cargo fmt` reformats the whole worktree; the residue blocks the next rebase ("Please commit or stash them"). Fold choreography below.
7. **Yield-writers.** A worker keeps writing after its yield; its "final status" message can describe a branch state its writes never reached. Trust `git log` over reported SHAs. After any worker settles: audit `git log` + `git status`, DIFF any stray file before reverting (it may be fmt-order or a needed repair), then fold or discard deliberately.
8. **Fixups spanning two owners.** A fixup that touches files from two commits fails the autosquash with conflicts. Recovery without losing work: `git rebase --abort`, `git reset --soft HEAD~1`, `git restore --staged .`, re-split one fixup per owning commit, autosquash again.

## Fold choreography (binding)

1. `cargo fmt` FIRST (its output is part of the change).
2. Stage EVERY touched path explicitly (fmt residue included). Never `git add -A`.
3. `git commit --fixup=<owning-commit>` — one fixup per owning commit.
4. `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>` — the tree must be clean before this runs.
5. `cargo fmt` again: must be a NO-OP (zero files changed).
6. Gate. Prove the final tree.

## Gate evidence

- Every gate command runs under `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR`: the sccache wrapper intermittently breaks clippy's rustc output parsing ("failed to parse process output: sccache ..."). CLIPPY_RC=1 with that cause means nothing ran.
- Read denials correctly: clippy lint errors print WITHOUT an error-code bracket (`error: this argument ...`); `--message-format=short` prefixes lines with `path:line:col: error:`; the full format starts lines with `error[E....]`. The robust capture: `./scripts/ci-pr.sh clippy > /tmp/x.log` then `sed -n '/error/,$p' /tmp/x.log`.
- Feature-dependent errors are real: `cargo check` (default features) can pass while the kernel-free clippy profile fails (cfg-gated imports, test-seam gates) and vice versa. The failing profile's log is the evidence.
- CI-honesty tiers: name which applies — suite ran and passed / compiled but the binary could not link / nothing ran. A missing pinned reference binary (`No such file or directory` on a fixture path) is tier 2 environment: run the fixture provisioning script, not a fixer.
- A test failure can be the fixer's own blind-written pin (workers under edit-only contracts never run tests). Read the pin's scenario against the implementation's semantics before touching either.

## Kernel-free clippy conformance (the recurring denials)

- `clippy::needless_pass_by_value`: take `&T` per the crate's existing convention; update every call site.
- `clippy::expect_used` / `unwrap_used`: match + `panic!` keeps behavior without the method.
- `clippy::as_conversions`: `Arc::clone(&x) as _` fails lint AND often fails to coerce. The working forms: `x.clone()` (method call result coerces at the binding/field/param annotation) or a plain move when the source dies after the call (then `redundant_clone` applies). `Arc::new(x)` wrapping an already-`Arc` constructor creates `Arc<Arc<..>>` — check the constructor's return type first.
- `unfulfilled_lint_expectations`: a refactor that SHORTENS a function makes its `#[expect(clippy::too_many_lines)]` unfulfilled (an error under -D warnings). Delete the expect.
- `clippy::redundant_clone` in tests: judge per site — keep the clone only when the concrete handle is genuinely used after (quote that use in the report); otherwise move.
