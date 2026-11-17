---
name: rust-wave-verification
description: "Use when the task is one of the Rust verification and lint gates procedures: Procedure verifies Rust across targets or crates: clippy denial, cfg gates, signatures, sanitizers, or target isolation. Read the matching references/<slug>.md for the situation detail."
---

# Rust wave verification and failure attribution

Use after landing a batch of Rust commits and before declaring any crate green.

## Gates (in order)
1. `just check` (workspace typecheck). A per-package `cargo check -p` is not enough when a change re-types a public API: it misses reverse-dependency breakage in other crates.
2. `cargo clippy` over the full touched-crate set, twice. A first-run non-zero exit with no `error[` line can be transient (taskkill/OOM); a deterministic rerun with `--message-format short` to a log file is the oracle.
3. `cargo nextest run` over the touched crates, plus `cargo test --doc` (nextest never runs doctests).
4. For any signature or return-type change: grep all callers tree-wide (`lsp references` or `grep`) including other crates. Crate-scoped check+test passing does not prove the workspace surface.

## Failure attribution (before touching code)
1. Check dirtiness of failure-adjacent files (`git status --short`). Sibling-owned dirty files in the failing paths attribute the failure to the in-flight batch.
2. Diff the lock file base..HEAD for backend movement (`git`, `git2`, `libgit2-sys`, `gix`). Record the delta; a backend bump explains parity-test failures.
3. Base oracle: `git worktree add --detach /tmp/<name>-base <base-sha>` (never checkout in place), run the single failing test there, then `git worktree remove --force` + `prune`. Fails at base = pre-existing/environmental; passes at base = session regression, keep hunting.
4. Record the verdict with evidence (base exit code, lock delta, git version) in the ledger or a debt file. Never report "environmental, pre-existing" from reasoning alone.

## Review discipline
- One concern per commit; `review-package BASE HEAD` per commit; fresh reviewer per diff citing `file:line`.
- `rustfmt --check` on every touched file before review (CI `cargo fmt --all -- --check` gates on import order and blank lines).
- Fix-up commits amend into the finding's commit only when the scope is identical; otherwise separate commits.

## Absorbed situations

- skill://rust-wave-verification/references/cfg-gated-rust-verification.md (references/cfg-gated-rust-verification.md): Verify cfg-gated Rust files on their real target before claiming gates pass
---

# CFG-Gated Rust Verification

When you edit a Rust file, prove the gate actual
- skill://rust-wave-verification/references/converge-strict-clippy-gate.md (references/converge-strict-clippy-gate.md): Converge a repo's strict clippy gate when each fix unmasks the next crate's lints; covers the exact-gate loop, sccache bypass, expect versus allow, and paired c
- skill://rust-wave-verification/references/cross-crate-signature-verification.md (references/cross-crate-signature-verification.md): Use when a Rust change alters a public signature (return type, enum shape, error type, or moved method) and missed cross-crate callers must be caught before com
- skill://rust-wave-verification/references/cross-target-clippy-and-workflow-lint-locally.md (references/cross-target-clippy-and-workflow-lint-locally.md): Use before adding per-target clippy to CI or editing GitHub workflows: run clippy for macOS/Windows targets locally via cargo-zigbuild, and lint workflow YAML w
- skill://rust-wave-verification/references/msvc-clippy-via-cargo-xwin.md (references/msvc-clippy-via-cargo-xwin.md): Run windows-msvc clippy gates on a Linux host with cargo xwin, including license acceptance and the redirected build-dir trap"
---

# MSVC clippy via cargo xwin
- skill://rust-wave-verification/references/pin-rust-sanitizer-toolchain-during-long-runs.md (references/pin-rust-sanitizer-toolchain-during-long-runs.md): Use when a long Rust sanitizer run passes tests but doc tests fail with E0514 after the shared nightly toolchain changes.
---

# Stabilize a long Rust sanitizer
- skill://rust-wave-verification/references/prove-no-new-clippy-warnings.md (references/prove-no-new-clippy-warnings.md): Use when new clippy warnings on touched Rust code are blocking while CI never runs with -D warnings and hundreds of warnings already exist. Diff the touched-fil
- skill://rust-wave-verification/references/rust-multi-target-ci-traps.md (references/rust-multi-target-ci-traps.md): Use when a Rust repo's CI fails on one platform while local Linux runs are green: vendored fmt walks, cfg-gated dead code under msvc clippy, APFS non-UTF-8 fixt
