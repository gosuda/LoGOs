---
name: prove-test-fix-not-just-green
description: 'Use when mutation-verifying a regression test or suite fix after removing a global mock, adding a seam, or repairing a vacuous guard. Neuter the guard, capture red, restore, and confirm green. Not for cancellation factory wiring. Use prove-cancellation-guard-and-its-wiring.'
---

# Prove a test fix by mutation

Green alone does not prove a regression guard catches its bug. A suite can pass while the bug remains live.

## Procedure

1. Run the new test against the fixed code and require a pass. Include subagent-authored tests and timing-sensitive tests in this proof.
2. Save a pre-mutation copy of every file that will change.
3. Apply one precise mutation that reintroduces the intended bug. Neuter its guard rather than reverting the whole fix.
4. Run only the intended test, using `-k <name>` or `cargo test -p <crate> <test_name>`. Require the intended assertion to fail.
5. Capture the test name and failure message verbatim. Explain that the nonzero exit is intentional, not an unexpected regression.
6. If the test passes, repair its coverage before trusting it. Another path may reject the input before it reaches the mutated guard.
7. Re-read the changed region before restoration because anchors and line numbers shifted. Restore immediately from the pre-mutation copy, then compare bytes with `sha256sum`.
8. Run the full relevant suite after restoration. A damaged restore can be worse than the original bug.
9. Repeat separately for each suspect guard. One mutation at a time preserves attribution.

## Mutation choices

- Disable an `if` or boundary guard with `if <cond> && false`.
- Invert an error match with `if let Ok(_err) = ...`.
- Wrap an early-return check in `if false { ... }`.
- Delete the exact guard, replace a comparison with an unreachable value, or replace the helper body with its naive form.
- Mark the mutation for restoration. Never leave the tree mutated.
- Avoid `git revert --no-commit <fix>` for this proof. Conflicted hunks produce compilation failures, not evidence that the test catches the defect.
- Apply the equivalent condition mutation in non-Rust suites. The method is not language-specific.

## Failure modes

| Suspected defect | Probe | Required observation |
|---|---|---|
| Decorative dependency-injection seam | Strip the injected argument, changing `f(injected)` to `f()` | Exactly the seam test fails |
| Vacuous guard | Short-circuit registration or construction | Every dependent test fails, including previously silent tests |
| Missing cleanup | Sweep the test-owned artifact prefix, run the suite, count leftovers | Zero leftovers |

## Remove vacuous guards

1. Replace behavior-test loaders that can return nothing with a loader that fails when registration is missing.
2. Keep the optional loader for negative tests that deliberately expect no registration.
3. Remove `if (!x) return;` and `if (x) { ... }` wrappers from behavior tests. They can silently skip the assertions.

```ts
/** Returns undefined when the subject deliberately registered nothing. */
async function loadPlugin(): Promise<Handler | undefined> { ... }

/** Missing registration must fail rather than skip downstream assertions. */
async function loadHandler(): Promise<Handler> {
  const h = await loadPlugin();
  if (!h) throw new Error("subject registered no handler");
  return h;
}
```

## Prefer a seam over a global mock

- For process-start cached values, pass an optional value through the entry point. Keep its default unchanged in production and inject a temporary path in tests.
- A module mock is registry-global. For example, Bun caches `os.homedir()`, and `bun test` without `--isolate` can leak its mock across files.
- The same concern applies to cached `process.cwd()` and frozen configuration singletons.
- Prove that the injected parameter is consumed. Tests that drive only environment variables can pass even when the seam is disconnected.

## Prevent temporary-directory leaks

1. Clean up the previous directory before a helper replaces its module-level reference. Otherwise, two calls in one test orphan the first directory.
2. Sweep the test-owned prefix, run the suite, and count leftovers. `afterEach` alone sees only the last assignment.

```ts
async function freshHome(): Promise<string> {
  if (tmpHome) await rm(tmpHome, { recursive: true, force: true });
  tmpHome = await mkdtemp(join(tmpdir(), "prefix-"));
  return tmpHome;
}
```

## Rules

- Prefer causal concurrency signals over timing. A late timer can create a false-pass window that even a mutation misses.
- Make broken code fail deterministically through a concurrent releaser that runs only when the loop is live.
- Other signals include `acquire(blocking=False)` from another thread or a `threading.Barrier` broken by serialization.
- Use a saved-copy mutation cycle, such as `cp file /tmp/bak`, `sed -i`, test, then `cp /tmp/bak file`.
- Report each mutation and its observed result, not a passing-test count. Include whether previously silent assertions failed.

## Traps

- A test that passes with and without the targeted fix has not proved that guard. Investigate upstream rejection rather than treating green as success.
- Compilation failure under mutation is not the required red. Keep the mutation narrow enough to reach the behavior assertion.
- Restoring from a committed version can discard other uncommitted changes. Restore the saved pre-mutation bytes instead.

## Verify

Each intended guard has an observed assertion failure under its own mutation. Every mutated file matches its pre-mutation bytes, and the full relevant suite passes again.
