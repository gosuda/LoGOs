---
name: differential-workspace-check-after-rebase
description: 'Use when proving a rebased branch introduces no compile or link regression after upstream moved far ahead: symmetric baseline-vs-branch workspace checks, cargo false-green detection, and the tmpfs inode-exhaustion trap that fakes ENOSPC and linker SIGABRT. Not for classifying one flaky test failure: use classify-flaky-suite-failure.'
---

# Prove a rebase with a differential workspace check

Per-crate checks do not prove a rebase is safe, because git auto-merges textually and still yields type or link breakage in sibling crates. Check the whole workspace, and compare against a baseline under identical conditions.

## Procedure

1. Build a baseline worktree at the exact upstream tip the branch now targets with `git worktree add --detach <path> <upstream-tip>`.
2. Apply the same local patches to every tree, base and branch: host unblocks, compile stubs, and build-prerequisite commits the base cannot compile without. A baseline that lacks a patch the branch has produces a false delta. If the baseline cannot compile at all without a prerequisite commit from the branch, cherry-pick that commit into base with `--no-commit` first. Clean up afterward with `git restore --staged --worktree`.
3. Run the same command on each tree and diff the error sets, not the exit codes. Only errors absent from base are branch-caused.
4. Run both depths, because `--all-targets` catches test and example code the lib check skips:
   ```sh
   cargo check --workspace --locked
   cargo check --workspace --all-targets --locked
   ```
5. Detect a cargo false green before believing a fast `Finished` line. Read raw output with `| tail -25` rather than grepping for `Finished`, then check where artifacts actually went, because `CARGO_BUILD_BUILD_DIR` sends intermediates elsewhere regardless of `CARGO_TARGET_DIR`:
   ```sh
   env | grep -iE '^CARGO|RUSTC_WRAPPER'
   cargo metadata --format-version 1 --no-deps | jq -r .target_directory
   ```
   Warnings replayed from real crates in the output are evidence work happened. An empty target dir alone is not evidence it did not.
6. Diagnose space errors with the inode view, not the byte view:
   ```sh
   df -i /tmp     # IUse% 100%, IFree 4  <- the real cause
   df -h /tmp     # shows 111G free      <- the misleading one
   ```
   A large shared cache on the tmpfs eats the `nr_inodes` cap, and all these symptoms share one root cause. The symptoms are `No space left on device (os error 28)` while `df -h` shows plenty free, `error: couldn't create a temp dir`, linker `signal: 6 (SIGABRT)` from temp files, and sccache failures dismissed as transient.
7. Check for other users before touching a shared cache (`pgrep -a cargo-nextest` first) and never purge a cache another user's jobs are using. Redirect the build off the tmpfs instead, setting all three variables since each covers a different writer:
   ```sh
   export CARGO_BUILD_BUILD_DIR=/path/on/real/fs/.wsbuild   # intermediates
   export CARGO_TARGET_DIR=/path/on/real/fs/.wscheck-target # final artifacts
   export TMPDIR=/path/on/real/fs/.tmp                      # cc/linker temps
   ```
   Omitting `TMPDIR` is what leaves the linker aborting with SIGABRT after the cargo dirs are already moved.
8. Re-run a suspected environmental failure with `TMPDIR` on a filesystem with free inodes before filing it as host noise. If it still fails, the environment was never the cause. Tests using `tempfile::tempdir()` inherit `TMPDIR`, so this cleanly separates the two.
9. Clean up so local stubs and scaffolding do not outlive the check, since each adds a `git checkout -- <paths>` exclusion burden to every later commit and push. Delimit stubs with a grep-able marker (`// ==== LOCAL-ONLY ... ====`) and strip from the marker to end of file. Remove regenerable scaffolding dirs and restore the baseline worktree to pristine. Leave the main checkout's uncommitted user WIP untouched, and verify per tree that `git status --porcelain | grep -v <known-unblock-paths>` is empty.

## Rules

- State the differential conclusion, which holds: "no branch introduces a regression. The only failures are present identically on base."
- Do not state the absolute conclusion when it does not hold. When the check needed a local stub, the workspace does not compile on this host. The crates behind that wall are verified only by CI. Name which platform is authoritative for them.

## Verify

The error-set diff between base and branch is empty, `cargo metadata --format-version 1 --no-deps | jq -r .target_directory` points at the real filesystem, and `df -i` on the tmpfs shows free inodes after cleanup.
