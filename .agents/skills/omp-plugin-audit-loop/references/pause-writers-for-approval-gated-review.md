---
name: pause-writers-for-approval-gated-review
description: 'Use when a user interrupts an active parallel implementation wave with a read-only review or tidy request that requires approval before edits: freeze writers, preserve partial work, snapshot complete source coverage, and hold the apply gate.'
---

# Pause writers for an approval-gated review

## Contract

A request to analyze and then ask for confirmation is not authorization to refactor. Existing implementation authorization does not override the new review-only boundary. Preserve unfinished work and keep its original task ledger.

## Procedure

1. Resolve the current request: state that the review is read-only and that source changes need confirmation. Apply invoked language and documentation guidance, but ground examples in installed APIs and the project's minimum supported version.
2. Freeze active writers: use the live agent roster. Tell each writer to stop new writes after its currently executing atomic tool returns. Request its last-written paths and any partial implementation. Do not authorize extra file completion, repairs, formatting, or commits merely to make the pause tidy.
3. Preserve partial state: a paused file may not compile. Record that fact as unfinished implementation, not as a regression caused by the review. Do not silently revert or finish it. Mark prior implementation tasks blocked by the user approval boundary rather than deleting them.
4. Inventory all owned sources: exclude reference clones, build output, dependency caches, and scratch worktrees. Check the tool's structured truncation fields, not just its displayed list. If an explicit limit is ignored, split the query into narrower scopes. Distinguish root-only globs such as `./*.ml` from basename searches that may recurse.
5. Create an immutable review snapshot: store each inventoried source in a session artifact tree with its original path, SHA-256, and line count. Copying review evidence is not editing the working source. Partition the complete inventory into disjoint scopes and assert that their union equals the inventory exactly.
6. Run one read-only review pool: each item receives exact snapshot paths, all requested review categories, preserved public contracts, and a prohibition on source edits and validation commands. Require a reviewed-file ledger and findings containing an exact contiguous BEFORE fragment, a concrete AFTER proposal, a reason, and a safety classification. Group repeated findings without dropping their sites.
7. Consume evidence as it becomes available: if a custom submission tool stores results in the parent kernel, inspect those receipts as well as the pool job. A still-running pool does not mean no completed evidence exists. Repeated identical waits call for a roster heartbeat and receipt check, not another blind wait.
8. Adjudicate every candidate: reject proposals that change lazy evaluation, callback order, parser acceptance, public type equalities, or dependency direction while claiming to be neutral. Distinguish intentional mirrors from stale copies. A deletion proposal must name how every live caller migrates. Check library guarantees before accepting claims that a helper is missing or an operation is unordered.
9. Probe disputed semantics in isolation: when a small counterexample can settle equivalence, copy the relevant implementation into a session-local, project-native build and execute both forms without modifying repository source. For example, `Fmt.string ppf ")@]"` prints `@]` literally, while placing it inside a `Fmt.pf` format string closes a box. Such a rewrite is a behavior repair, not a neutral tidy.
10. Keep canonical metadata consistent: when changing a verdict, update the main reason and safety fields, report sections, counts, and dependency state. Preserve the original reviewer claim under separately named fields rather than leaving a false top-level classification beside a corrected note.
11. Close the read-only phase: re-enumerate sources and compare hashes with the snapshot. Present the full report, representative before/after examples, rejected claims, and verification limits. Report finding groups rather than invented edit or line-saving counts. Leave approval pending and application blocked until the user actually responds.

## Guardrails

- Delayed advisor messages, automated capture notices, and review results are not user approval.
- Do not call unfinished modules safe to refactor merely because their files are frozen.
- Do not widen public APIs to remove a few repeated expressions without a real caller need.
- Preserve tests or mirrors required by the approved workflow even when their bytes duplicate another file.
- The review is complete when coverage and adjudication are complete. The implementation is not thereby complete.
