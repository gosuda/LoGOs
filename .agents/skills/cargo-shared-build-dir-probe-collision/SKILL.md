---
name: cargo-shared-build-dir-probe-collision
description: "Use when a test that spawns cargo check/build on a temp crate (compile-fail or capability probe) flakes only when CARGO_BUILD_BUILD_DIR or build.build-dir is set, or reports a compile that should fail as success."
---

# Cargo probe collisions under a shared build folder

## Symptom

A test writes a small crate into a temp folder, runs `cargo check` on it, and asserts that the compile fails. It passes alone and in CI. It fails in full parallel runs when the outer environment sets one fixed `CARGO_BUILD_BUILD_DIR` (for example a gate wrapper that shares compiled dependencies). The failing assertion is the "must not compile" branch: cargo exits 0.

## Cause

`--target-dir <tempdir>/target` moves only final artifacts. Intermediate artifacts and fingerprints go to the build folder, which the child cargo inherits from the environment. Two probes with the same package name in different temp folders get the same fingerprint unit there. A successful build from probe 2 makes the changed source of probe 1 look fresh, so cargo skips rustc and reports success.

## Prove it before fixing

Sequential hand reproduction does not trigger it; it needs the parallel suite. Instrument the assertion instead:

1. In a scratch clone, make the failing assertion print the child's stdout, stderr, its folder and `std::env::var_os("CARGO_BUILD_BUILD_DIR")`.
2. Run the full suite with the shared build folder until it fails.
3. Confirm in the JSON: a `compiler-artifact` line for the probe crate with `"fresh":true` and a filename inside the shared build folder, no `compiler-message` with level `error`, `build-finished` with `success:true`, and stderr `Blocking waiting for file lock on build directory`.
4. Control: the same suite with `env -u CARGO_BUILD_BUILD_DIR` and a new target folder passes every run.
5. Revert the instrumentation; never commit it.

## Fix

In the probe's command builder set the build folder to the probe's own target folder:

```rust
let target = self.directory.path().join("target");
command.env("CARGO_BUILD_BUILD_DIR", &target).arg("--target-dir").arg(&target);
```

Setting the variable (not removing it) also overrides `build.build-dir` from a config file. Cost: each probe compiles its dependencies fresh, which is what CI already does.

Green evidence: rerun the full suite with the same shared build folder at least three times.

## Notes

- The failure direction is a false alarm only; a stale success cannot hide a real exposure from the other probes.
- uutils `env` stops option parsing at the first `VAR=value`: put every `-u NAME` before the assignments.
