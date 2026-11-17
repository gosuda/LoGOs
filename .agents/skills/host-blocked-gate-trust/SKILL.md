---
name: host-blocked-gate-trust
description: "Use when the task is one of the CI repair and failure classification procedures: Procedure repairs or classifies CI failures: billing blocks, workflow jobs, cascading gates, or host-blocked checks. Read the matching references/<slug>.md for the situation detail. Also covers fixing a codexify.service bad unit from a generator over-quoted WorkingDirectory."
---

# Host-blocked gate trust

This machine is not the CI host. Diagnose from the host environment rather than the diff, repair the environment, re-run the same failing gate, and state which tier actually ran. Do not report a suite the host cannot run as green.

## Procedure

1. Before any `cargo`/`nextest`/`clippy`/`cargo build`/`just check-pkg`/`just apidiff` in an omp2 worktree, unset the quota env. The same unsets must wrap `cargo clippy`, `cargo build`, and `just apidiff` because `apidiff.sh` calls cargo:

```sh
unset CARGO_BUILD_BUILD_DIR RUSTC_WRAPPER
export CARGO_TARGET_DIR="$HOME/.cache/omp2-<worktree-id>"
export TMPDIR="$HOME/.cache"
```

For a one-shot gate, use the equivalent per-invocation form:

```sh
env -u CARGO_BUILD_BUILD_DIR -u RUSTC_WRAPPER \
  CARGO_TARGET_DIR="$HOME/.cache/omp2-<worktree-id>" TMPDIR="$HOME/.cache" \
  cargo nextest run --workspace
```

The default env sets `CARGO_BUILD_BUILD_DIR=/tmp/cargo_cache/{workspace-path-hash}` and `RUSTC_WRAPPER=sccache`. `/tmp` is tmpfs and hits `Disk quota exceeded (os error 122)` or inode exhaustion (fake ENOSPC, linker SIGABRT). The `RUSTC_WRAPPER=sccache` wrapper writes `.d` files as `Permission denied (os error 13)` even under `/home`; free space in `/tmp` or `/home` does not help, because build-time env redirects and wraps every cargo run. Read the full linker and compiler tail and check the artifact path under the harness cargo cache before blaming the toolchain: `rustc-LLVM ERROR: IO failure on output stream` and GNU `ld` dying on signal 7 (SIGBUS) are the same quota symptom when artifacts sit there. Only run a small compile probe when the error lacks the quota line; the failure tail must name the harness cache path or the probe confirm quota exhaustion. Once the quota is proven, stop: `CARGO_TARGET_DIR`, tarpaulin `--target-dir`, or an absolute cargo path can all still be redirected; retrying those variants wastes the run. Report without touching source: `Coverage unverified: the harness cargo cache quota blocked compilation before instrumentation or tests ran.`, keep it separate from normal test/clippy/deny evidence, record tarpaulin as a weekly rather than per-PR gate, and rerun only after the quota is cleared outside the task.

2. mode worktree: a gate failing inside a fresh or suspicious worktree is environmental until proven otherwise. Establish the tree before diagnosing any source file:

   - Create it with `git worktree add --detach <path> <ref>`; confirm `git -C <worktree> status --short` is empty and a known source file exists before installing anything. Deletions in a just-created detached tree are an interrupted checkout; `git checkout --force HEAD` only when that tree carries no work. Trailing `branchless:` hook chatter does not prove checkout completion.
   - Run `bun install --frozen-lockfile` and compare its reported package count with a complete install of the same workspace. Installing against truncated content can under-install and exit 0; a small package count reveals it. Repair the checkout before reinstalling. Missing or partial dependencies surface as `Entry point of type library 'bun' specified in compilerOptions`.
   - `Failed to load pi_natives native addon for <platform>` means the gitignored addon is missing. Read the required version from this checkout (`grep '"version"' packages/natives/package.json`), fetch the matching published platform package into a scratch directory, and copy the `.node` file into `packages/natives/native/`. The main `@oh-my-pi/pi-natives` tarball contains only JS loaders; native files live in the platform optional dependencies (`-linux-x64`, `-linux-arm64`, `-darwin-x64`, `-darwin-arm64`, `-win32-x64`). Copy an addon from another checkout only when `omp --version` matches exactly (`loader-state.js` checks the version symbol and rejects another release); otherwise install `bun add @bazel/bazelisk` in scratch and build through a PATH-prefixed bazel; expect a long first build, and prefer the published addon when bazel is absent. `cargo build --release -p pi-natives` is a dead end on this host: it links non-PIC `celt.o` from `audiopus_sys` and ignores `CFLAGS`/`CXXFLAGS=-fPIC` even after `cargo clean`. Rerun the failing command; the loader probes `modern`, then `baseline`.
   - Use the tool's `cwd` field or `git -C` instead of chained `cd`, which can fail with `command not found: __zsh_like_cd` or leave commands in the original directory.
   - Only now run `bun check` or tests.

3. Do not rewrite `justfile`, do not add `.cargo/config.toml`, and do not `git clean` untracked tests to green a gate.

## `omp-app` does not compile

- `cargo check -p omp-app --locked` fails in library code, not tests:

```
error[E0425]: cannot find function `retrieve_xattrs` in module `fsxattr`
 --> crates/shell-builtins/src/mv.rs:1232
error[E0425]: cannot find function `apply_xattrs` in module `fsxattr`
 --> crates/shell-builtins/src/mv.rs:1249
error[E0425]: cannot find function `copy_xattrs` in module `fsxattr`
 --> crates/shell-builtins/src/mv.rs:1502
error: could not compile `omp-shell-builtins` (lib)
```

- Those symbols are `cfg`'d off Linux, so `chat_ui.rs` tests (`stale_snapshot_*`, snapshot model refresh) never typecheck here. Proof for an `omp-app` change is source plus rustfmt parse, then CI `macos-15`. State that the tests did not run.

- `omp-driver` and `omp-tool` still compile. Use those for driver and tool review-fix proofs.

## Environment-opening tests (EBADF)

- Any test that opens a real Environment or document authority fails with `Bad file descriptor (os error 9)` on `O_PATH` dirfd `flock`. Identical at base+U0 and on every branch, including `omp-docserver`'s own `workspace_authority_lock_is_exclusive_and_released_on_drop`. Examples: `HeadlessSession::open`, `custom_sessions_dir_continue_latest_opens_selected_session`.

- This is a host wall, not a PR regression. Do not `#[ignore]` it and do not weaken assertions. Quote the EBADF signature and leave CI confirmation to `macos-15`.

## Honesty

- Name which tier applied: suite ran and passed, compiled but tests never executed, or nothing ran. Fork PRs often have empty `statusCheckRollup` (`action_required`), and local worktree runs are then the only evidence.
- A dirty-checkout `--workspace` run is its own gate: it compiles untracked `crates/*/tests/*.rs`, so user-untracked test files can fail compile (`E0599`) while the tracked tree is green. Park the untracked paths, run, restore; never present the tracked-tree result as the dirty-gate result. State which tree a result covers.
- The blocked command must rerun to completion with the unsets; if it still fails identically, the wall is not the quota env.

## Verify

The blocked command reruns to completion with the unsets, and the applicable tier is stated (ran, compiled only, or nothing). A fresh worktree shows clean status, a complete dependency install, and a loading native addon before its gate counts. Cargo runs with the quota env unset and `CARGO_TARGET_DIR` redirected, and no host-blocked suite is reported as green.

For a fresh tree, before gates, prove all three environmental prerequisites before diagnosing a source file:

```sh
git -C <worktree> status --short | wc -l     # expect 0
ls <worktree>/packages/coding-agent/src/discovery/agent-plugin-format.ts
ls <worktree>/packages/natives/native/*.node
```

## Absorbed situations

- codexify-service-unit-fix (references/codexify-service-unit-fix.md): Use when codexify.service shows a bad unit file setting because the generator over-quotes WorkingDirectory=, or when codexify service enable re-breaks the unit after a fix. Repair is one unquote re-verified via codexify doctor, and the regeneration trap forbids re-enabling to confirm.
