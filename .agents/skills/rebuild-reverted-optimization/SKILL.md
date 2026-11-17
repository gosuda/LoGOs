---
name: rebuild-reverted-optimization
description: "Performance engineering, profiling, and optimization rebuilding playbook: rebuilding reverted optimizations after code review loops, dominant term measurement before implementation, data access pattern classification, cost attribution by disabling suspect pipeline stages when profilers fail, diagnosing static musl tree-sitter futex contention under mimalloc, safety auditing regex prescreens on hot per-event paths, and A/B benchmarking Tenstorrent tt-metal ttnn wheels and JIT kernel headers."
---

# Rebuild a reverted optimization

A reverted optimization is usually a correct goal pursued with too much new structure. The prior attempt added parallel state beside existing state: an index, an undo journal, a bounded cache. Every review round then found a fresh desync between the two, and rebuilding the same shape restarts the same loop.

## Procedure

1. Measure the dominant term before authorizing anything. Do not refactor on an asymptotic argument. Isolate the single operation believed to dominate and time it standalone at several magnitudes of the growing input.
2. Time it with a throwaway program compiled by an optimizing compiler, timing just that operation on a growing collection:

   ```rust
   for n in [0usize, 1_000, 10_000, 100_000, 1_000_000] {
       let state: BTreeSet<u64> = (0..n as u64).collect();
       for _ in 0..3 { std::hint::black_box(state.clone()); }   // warm
       let t = Instant::now();
       for _ in 0..iters { std::hint::black_box(state.clone()); }
       println!("n={n} per_op={:?}", t.elapsed() / iters);
   }
   ```

3. Put the resulting table in the plan and the pull request body. It converts a feeling into an authorization, and it names the structure that matters. Frequently only one of several similar structures is unbounded, and the rest are bounded by live state and are noise.
4. Stop if the measured gain is marginal. A reverted optimization that buys ten percent does not justify re-entering the loop.
5. Classify each hot structure by its access pattern inside the transaction. For each structure copied or staged per operation, ask whether it is read inside the transaction or only written. Grep the structure name across the transaction body and check every hit. One write and zero reads is the green light.
6. Prefer deleting structure over adding it. The rebuilt change should be smaller than the reverted one, not a more careful version of it. Deleting a clone, a rollback branch, or a staging copy has a far smaller defect surface than adding an index.
7. Check whether existing code already provides the atomicity the copy was buying. A function whose fallible steps all precede its first mutation is already atomic on failure. A caller cloning three collections to roll it back then needs only to undo its own writes.
8. Write the rejected alternatives into the plan. Name each tempting shortcut and the concrete reason it is unsound, with file and line, because reviewers and later readers will propose them again.
9. Verify the tests personally. A subagent claim of mutation verification is a claim, not evidence. Revert each production line, confirm the matching test fails, and restore it.
10. Bind a hard stop before dispatching. Commit in writing that a fresh review finding a Critical or Important defect in the new code stops the rebuild. Disposition escalates to the user instead of opening another round.

## Access-pattern classes

- Write-only inside the batch needs no merged view, no tombstones, and no overlay. Collect the writes in a small local buffer and apply them at commit, because with no read there is no stale-read path to get wrong.
- Read and written is the coupled-invariant class that fails review. A correct overlay needs deletion tombstones, merged iteration that emits each key once, and a read path that cannot bypass the overlay. Leave it alone unless measurement proves it dominates.

## Traps

- Replacing a membership set with a monotonic high-water mark: ids allocated before validation leave gaps, and a second descending id space breaks monotonicity outright. Verify id issuance before trusting monotonicity.
- A rebuild bigger than the revert is repeating the loop, not closing it.
- All-pass and all-fail-to-compile mutation runs are both red flags. Inspect one run directly before believing either.

## Verify

The plan carries the measured timing table and the rejected alternatives with their locations. Every mutation check was re-run personally, and the written hard stop names the escalation severity.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://rebuild-reverted-optimization/references/attribute-cost-by-disabling-stage.md` | Use when attributing hot-path cost while a profiler is blocked, instrumentation is suspect, or benchmarks contradict.... | [skill://rebuild-reverted-optimization/references/attribute-cost-by-disabling-stage.md](references/attribute-cost-by-disabling-stage.md) |
| `skill://rebuild-reverted-optimization/references/diagnose-musl-tree-sitter-allocation-contention.md` | Use when a Rust tree-sitter CLI on static musl shows futex contention despite a Rust mimalloc global allocator. | [skill://rebuild-reverted-optimization/references/diagnose-musl-tree-sitter-allocation-contention.md](references/diagnose-musl-tree-sitter-allocation-contention.md) |
| `skill://rebuild-reverted-optimization/references/hot-path-regex-prescreen-safety.md` | Use when adding or reviewing a regex-based prescreen or trigger list on a per-event hot path such as tool-call guards... | [skill://rebuild-reverted-optimization/references/hot-path-regex-prescreen-safety.md](references/hot-path-regex-prescreen-safety.md) |
| `skill://rebuild-reverted-optimization/references/tt-metal-wheel-kernel-ab.md` | Use when A/B-testing two ttnn wheel versions or smoke-testing an edited JIT kernel header such as compute_common.hpp ... | [skill://rebuild-reverted-optimization/references/tt-metal-wheel-kernel-ab.md](references/tt-metal-wheel-kernel-ab.md) |
