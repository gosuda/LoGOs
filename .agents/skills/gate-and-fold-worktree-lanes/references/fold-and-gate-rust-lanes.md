---
name: fold-and-gate-rust-lanes
description: "Use when landing, folding, or gate-verifying delegated Rust lanes in per-target git worktrees: the fixup-fold choreography with its three ownership rules, the deny-by-default clippy classes and their root fixes, the seven harness traps, and the gate command set. Not for the multi-PR review-fix loop or worktree creation."
---

# Fold-and-gate recipe for delegated Rust lanes

Use when landing, repairing, or finishing a subagent's committed Rust work in a git worktree: the fixup-fold choreography, the lint-denial classes the kernel-free clippy profile raises, and the harness traps that fake or lose work.

## Fold choreography (binding)

A gate's `cargo fmt` reformats the whole worktree and leaves residue that blocks the next rebase ("Please commit or stash them"). Correct order:

1. `cargo fmt` FIRST.
2. Stage EVERY touched path explicitly (fmt residue included). Never `git add -A`/`-u`.
3. `git commit --fixup=<owning-commit-sha>`.
4. `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`.
5. `cargo fmt` again — must be a no-op (this is the fmt-stability proof).
6. Gate.

### Fixup ownership rules (learned by gate; each rule fixes a real conflict)

- **Per-owner split**: a fix spanning files from two owning commits needs TWO fixups. One mixed fixup conflicts on replay.
- **Keep-HEAD-then-regenerate**: when a fixup's hunks exist only at the tip (they touch a later commit's lines), keep the HEAD side at the conflicting stage (`git checkout --ours <file> && git add <file> && git rebase --continue`), then re-run `cargo fmt` at the tip and fold the regenerated output.
- **Series-wide fmt output belongs to the LAST commit** — the only stage whose tree contains every line it reformats.
- Recovery from a bad split: `git rebase --abort`, `git reset --soft HEAD~1`, `git restore --staged .`, re-split by explicit path, retry.

## Gate command set

Every gate command runs under `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR` (the sccache wrapper intermittently breaks clippy's rustc output parsing — "failed to parse process output: sccache ..." is the environment, not a lint; a CLIPPY_RC=1 with that cause means nothing ran).

- `./scripts/ci-pr.sh clippy` (all profiles) + `cargo nextest run` over the touched crates + `./scripts/ci-pr.sh deny` when any Cargo.toml/Cargo.lock changed.
- Error extraction: clippy lint denials print WITHOUT an error-code bracket and short-format lines start with `path:line:col: error:`. Robust form: `./scripts/ci-pr.sh clippy > /tmp/x.log 2>&1; sed -n '/error/,$p' /tmp/x.log | head -45`.
- `--no-fail-fast` on diagnostic runs to see every failure; the plain run gives the final RC.
- Feature-dependent errors: a plain `cargo check` can pass while the kernel-free or `native,fjall` profile fails. Diagnose with the same profile the gate runs.
- CI-honesty tiers: a missing pinned reference binary (os error 2) is tier-2 environment — provision the fixture (`scripts/provision-ci-reference-fixtures.sh core`), do not send a fixer after code.

## Lint-denial classes (deny-by-default repo; fix at the root, never allow)

- `needless_pass_by_value`: take `&T` per the crate's existing convention; update every call site.
- `expect_used`/`unwrap_used`: `match` + `panic!`, or restructure the type.
- `unfulfilled_lint_expectations`: the refactor made the `#[expect]` unnecessary — delete the attribute.
- `as_conversions` on `Arc::clone(&x) as _` for a trait-object coercion: the method form `x.clone()` coerces at the let/field annotation (`Arc::clone` pins Self from the argument, so no unsized coercion applies inside the associated call). If the constructor already returns `Arc<Self>`, do NOT wrap in `Arc::new` (that yields `Arc<Arc<..>>`).
- `redundant_clone`: MOVE when the source dies after the call; keep the clone only when the concrete handle is genuinely used afterwards (quote the later use).
- `many_single_char_names`: rename identifiers across EVERY scope in the function; a regex rename must never run over comments (it mangles prose into identifiers).
- `doc_markdown`: backtick technical tokens (`DoS`) in doc comments.
- `too_many_lines`: extract a named helper (a real unit), never suppress.

## Harness traps (each faked or lost real work)

1. **Session-root path resolution**: edit/write tools resolve relative paths at the session root (the main checkout), not the worker's worktree. Always absolute paths; verify with `git -C <wt> diff --no-ext-diff --stat`.
2. **Shared CARGO_TARGET_DIR**: two checkouts share one test-binary name (the metadata hash excludes the workspace path), so a base-red proof runs the fix-built binary. One target dir per checkout; single-use for red/green.
3. **Broken `cd` hook**: bare `cd` in commands silently retargets to the main checkout ("__zsh_like_cd" not found). Use the bash tool's `cwd` param or `git -C`.
4. **Synthetic-scaffolding leak**: a cherry-pick conflict's diff3 parent block (|||||||) can hold stub-base lines the real base never had. Audit every hunk against `git show <base>:<path>`.
5. **Interceptor artifacts**: edits can leave `__omp_shell("...")` in source where a call belongs. Scan changed files before yielding a lane.
6. **Yield-writer**: a worker keeps writing after its yield; its "final status" can describe a branch state its writes never reached. Trust `git log` over reported SHAs; diff stray files before reverting (they may be fmt order or a needed repair).
7. **Wrong attribution**: always run the failing test at the base tip before blaming the lane; base-green proves the lane at fault.

## Verification discipline

- Re-verify every subagent's gate independently before publishing.
- A blind-written test (edit-only contract) can encode intent rather than scenario; the gate is what separates them. Mutation-check pins where the fix is behavioral.
- Fixups fold into owning commits; the gate proves the final tree.
