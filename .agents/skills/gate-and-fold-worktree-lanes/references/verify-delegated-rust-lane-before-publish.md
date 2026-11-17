---
name: verify-delegated-rust-lane-before-publish
description: "Use when gating and publishing a subagent-implemented Rust lane: independent gate re-verification, red/green attribution, conflict-hunk audits, and the five harness traps that fake or lose delegated work."
---

Use when a subagent-implemented Rust lane (a branch in its own worktree) must be gated and published as a PR. The orchestrator re-verifies before any push.

# Gate procedure

1. **Attribution first.** If the gate is red, run the failing test at the BASE tip before blaming the lane (the base's own worktree is a clean baseline checkout). Base green + lane red = the lane's fault; base red = pre-existing (quote the baseline signature and publish the lane on its own merits).
2. **One build directory per checkout.** Cargo's test-binary metadata hash excludes the workspace path, so two worktrees sharing one `CARGO_TARGET_DIR` serve each other's binaries and a base-red proof silently runs the fix-built binary (false green). Every checkout — including throwaway base/proof worktrees — gets its own `CARGO_TARGET_DIR` and `TMPDIR`. A proof run's build dir is single-use once another checkout built into it; wipe and rebuild rather than reuse.
3. **Run cwd-independent commands.** A broken shell `cd` hook (e.g. `__zsh_like_cd` not found) makes `cd` fail silently and later lines run in the wrong directory. Prefer `git -C <path>`, `cargo --manifest-path <path>/Cargo.toml`, and tool `cwd` fields. Attribute every result by content (the SHA printed at run time), not by assumption.
4. **Scan for interceptor artifacts.** Grep every changed source/test file for `__omp_shell`, `__omp_`, and similar harness markers before yielding a lane. An edit can leave `__omp_shell("...")` in Rust source where an `assert!` belongs; it compiles as E0425 plus a syntax error, and a call-site audit does not see inside string literals.

# Restack / cherry-pick procedure

5. **Audit each conflict hunk against the real base.** A diff3 parent block (`|||||||`) can hold synthetic-base scaffolding — surface a stub base replicated but the real base never had. Taking "theirs" wholesale imports it (e.g. a `reconcile_at_boot` call placed before `configure_checkpointing`, breaking boot recovery). For every hunk, `git show <base-sha>:<path>` and keep only the lane's own change; synthetic-base lines go away.
6. **Fold repairs into the owning commit.** Find the commit that introduced the code (`git log -S` over the lane range), `git commit --fixup=<sha>`, then `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`. Each commit must leave the tree building.
7. **Gate after every restack**, never before: same-block races between `cargo fmt` and edits give stale green.

# Publish procedure

8. Verify the subagent's claimed gate numbers by re-running them yourself (fmt RC, `./scripts/ci-pr.sh clippy` RC across profiles, scoped `cargo nextest` counts). Unmasked exit codes only — never trust a piped RC.
9. Push with a lease; PR base is the target's plan-named stack parent, not the tree the lane happened to build on. PR body states the behavior change, the deletion manifest, the pinning tests, and the independently re-verified gate numbers.
10. A public accessor or surface the lane's spec never named for deletion is NOT deleted in that lane — hand it to the owning residue sweep in writing instead. A boundary cut nobody ordered is worse than a leftover.

# Red flags that mean stop and diagnose

- A proof "passes" at ~0.5s where the fixer reported 20s: stale or cross-checkout binary.
- `git apply`/`git show` output that does not match the expected repo: the wrong directory.
- A test red only in the full suite: run the file alone, then the module, before concluding.
- A merge that changes call ORDER (e.g. recovery vs checkpoint configuration): scaffolding leak.
