---
name: diagnose-module-cache-test-pollution
description: 'Use when a test passes alone but fails in the full suite, vanishes on re-runs, or a module-level cache is a suspect. Reproduce on a pristine base, then inject a one-file poison probe to prove the mechanism. Not for failures that reproduce in isolation: use classify-flaky-suite-failure.'
---

# Diagnose module cache test pollution

A module-level cache, memo, or singleton can survive across test files in one process. One file resolves a key under one environment and caches the result. Another file clears the environment but not the cache, then reads a stale value. Adding an unrelated test file can expose this because runners reshuffle which files share a worker process.

## Procedure

1. Reproduce on a pristine worktree at the PR base, never on the branch when deciding pre-existing status. Example setup:

```bash
git worktree add --detach .worktrees/pristine <base-sha>
cd .worktrees/pristine && bun install --frozen-lockfile
# copy gitignored native addons if the repo needs them
```

   If the failure reproduces there, the branch diff did not cause it. That verdict is the deliverable.
2. Skip the candidate scan. Brute-forcing files that contain a literal fails when the poisoning call is indirect. The caller never contains the literal, and finding nothing proves nothing.
3. Inject a minimal file that performs the suspected poisoning call. Run it immediately before the victim in one process. Example probe:

```ts
// test/zz-poison-probe.test.ts
import { expect, it } from "bun:test";
import { resolver } from "<module under suspicion>";
it("memoizes K under the clean environment", () => { expect(resolver("K")).toBeUndefined(); });
```

```bash
bun test test/zz-poison-probe.test.ts test/victim.test.ts
```

   A failure proves the mechanism regardless of which file is the current poisoner. Delete the probe afterward.
4. Clear the cache in both the victim's `beforeEach` and `afterEach` hooks. Most such modules already expose a `__resetXCache` test seam.
5. Mutation-verify both hooks together. Mutating one at a time often still passes, because the surviving hook cleans the cache before the failing case runs.
   Confirm failure with both hooks removed and state that the pair carries the guard.
6. Verify comments that claim immunity from shared state. A claim about unique provider IDs can be false when one case uses a real ID that other files resolve.

## Scope decision

- Patch in the same PR only if the victim file is already in the change-set.
- Otherwise stage a reviewer note giving the mechanism, the pristine-base reproduction, and the one-line fix. Offer to open it separately.
- Say once that the branch makes the flake visible, so a reviewer sees a red check on code the branch diff cannot touch.

## Traps

- Candidate scanning misses indirect poisoning calls. It can end inconclusive after minutes of work.
- A test that passes alone and on later full runs does not clear pollution. Process distribution can change between runs.
- A test-file comment documenting safety is a claim to verify, not evidence to trust.

## Verify

Record the pristine-base reproduction, the probe-before-victim result, the scope decision, and the both-hooks mutation verification.
