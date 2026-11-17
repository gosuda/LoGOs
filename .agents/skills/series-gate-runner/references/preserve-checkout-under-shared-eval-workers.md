---
name: preserve-checkout-under-shared-eval-workers
description: "Use when parallel worktree workers share a persistent evaluator, pool items omit full write paths, or files change after handoff; freeze writers and restore only baseline-proven accidental edits."
---

# Preserve checkout isolation with parallel workers

## When to use

Use when a worktree campaign reports unexpected checkout drift, an edit succeeds but the intended worktree remains unchanged, or a candidate changes after a worker reports completion.

Observed in the Oh My Pi harness: a worker rebound the persistent Python variable `root` to its worktree. A later parent hash check reported widespread main-checkout drift while actually reading that worktree. A separate worker used relative edit section headers and changed two files in the ambient checkout. Treat these as distinct failure mechanisms.

A workpool can also lose scope when its shared context names a worktree but each item lists relative targets. Workers may call the repository root “primary” and edit it even after a correction. Put the full absolute write paths in every pool item, not only in shared context. Never rely on the label “primary” to identify a checkout.

## Procedure

1. Before delegation, record the protected checkout's absolute path and tracked-file hashes in a canonical local artifact. Record each worker's absolute write set. Require absolute paths in edit section headers, not merely in read calls. Repeat the exact absolute targets in each pool item.
2. In a shared evaluator, do not trust generic persistent bindings such as `root`, `path`, or `baseline` across worker activity. Use parent-specific names and an explicit absolute checkout path for preservation checks. Print the bound paths before classifying unexpected drift.
3. If an edit reports success but the intended file is unchanged, stop that worker's writes. Obtain the exact edit headers and affected paths. Do not keep retrying stale anchors or assume another writer changed the intended file. Read the worker transcript when its path report contradicts the live files.
4. Freeze relevant writers before recovery. Save the actual changed bytes. Compare hashes against the recorded baseline using the explicit protected-checkout path. Do not restore a broad reported file set until its root is verified.
5. Restore only proven accidental changes. A Git blob is a valid before-image only when its hash matches the saved baseline; otherwise use the captured before-image or reverse the exact owned hunk while preserving unrelated work. Never blanket-reset the checkout. Verify every protected tracked-file hash after restoration, not only the reported files.
6. Treat a worker handoff as a report, not proof that writing has stopped. Transfer source ownership explicitly to the parent. Capture candidate bytes and check for post-handoff changes during integration. Undisclosed late edits require separate review; retain or discard them deliberately, then rerun the affected gate.
7. Validate accepted changes in the isolated worktree. Keep repair commits and unrelated simplification changes separate. Bind the final report to a stable source snapshot and the gate output produced from that snapshot.
8. If a gate ran before the claimed repair reached its intended path, classify its result against the actual source. A passing run of old suppressions or old code is not proof of the proposed repair. Preserve that result with the corrected scope; test the real repair only after it reaches the named target.

## Verification

- Every protected tracked-file hash matches its recorded baseline, unless a separately authorized user change is explicitly preserved.
- The deliverable exists only in its assigned checkout.
- Accepted candidate bytes match the final verified snapshot.
- The report distinguishes restored accidents, rejected late edits, retained changes, and gates that exercised the wrong source.

## Traps

- A large drift list can be a wrong-root comparison rather than mass corruption.
- Reading an absolute worktree path does not make a subsequent relative edit header target that worktree.
- A shared pool context does not replace absolute targets in each work item.
- Green tests during active writing do not bind evidence to one source snapshot.
- Do not react to a stale advisor's file count after an explicit-root check has established the actual drift set.
