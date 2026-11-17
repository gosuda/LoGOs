---
name: churn-resilient-pr-conflict-clearing
description: "Resolving merge conflicts across GitHub PRs while concurrent writers churn branches: single-snapshot survey counting, merge-tree reproduce-first at exact OIDs, stale-flag detection, and stacked PR conflict cascade protocol."
---

# Churn-resilient PR conflict clearing

Scope: resolving merge conflicts across many open PRs on one GitHub repo while a concurrent writer retargets, restacks, and pushes branches mid-wave. Every rule below prevents a failure that actually occurred.

## Survey: one snapshot, counted twice

- Fetch the full open-PR list ONCE into a file (`gh pr list --state open --limit 100 --json number,mergeable,mergeStateStatus,headRefOid,baseRefName > snapshot.json`).
- Compute both row lists and totals from that same payload. Rows from one call and totals from another disagree under churn; a 7-rows-vs-9-totals contradiction is a method artifact, not a data problem.
- Record counts as "rows and totals agree within one payload" and name the snapshot time. Never reuse earlier survey totals after any push or time gap.

## Reproduce-first before any restack

- For each PR: `git merge-tree --write-tree <base-tip-full-sha> <head-full-sha>` BEFORE touching anything.
- Take full SHAs from the API (`headRefOid`, `baseRefOid`) or `git rev-parse`; NEVER hand-extend a 9-char prefix into a full SHA (the merge tool rejects fabricated objects with "not something we can merge", which is not a conflict result).
- Confirm objects first: `git cat-file -e <sha>^{commit}` and record subjects for both ends.
- Test BOTH base candidates when the API `baseRefOid` differs from the live base-branch tip (common after retargets); GitHub's merge target is not established by either alone.
- Verdicts: `CLEAN-LOCAL` (= merge-tree RC=0 at the exact SHAs tested, nothing more) vs `CONFLICTS-REAL`. Always state separately that GitHub's own mergeability computation is not established.

## The stale-flag class

- If merge-tree is clean AND the base tip is an ancestor of the head (`git merge-base --is-ancestor`), the CONFLICTING/DIRTY flag is a stale cache. Prove it: merge-tree RC=0 and merged tree OID == head tree OID (byte-identical).
- To clear the flag: push ONE empty commit (`git commit --allow-empty -m "Trigger the mergeability recompute after the restack"`) additively, then poll `gh pr view --json mergeable,mergeStateStatus` at most 3 times, 1 minute apart. If it settles to UNKNOWN and stops, report "not recomputed" — do not keep polling.
- Never claim a flag's cause (e.g. "stale machinery") beyond observed facts: heads and updatedAt unchanged since a push is observed; why GitHub has not computed is not established.

## Restack with proofs, never clobber

- Replay the lane's own commits onto the live base tip; copied parents whose patch is already upstream auto-drop. Prove each drop with `git patch-id --stable` equality across the full symmetric difference (compute all ids, list twin groups; a single checked pair is not a sweep).
- After any rebuild, verify by content markers and subjects, never SHA ancestry (ancestry lies after whole-stack rebuilds).
- Classify concurrent hunks: ALREADY-PRESENT (drop, with file:line proof) vs GENUINE (apply via cherry-pick in chain order or one net commit naming source SHAs). An intent check (commit subjects, PR timeline) distinguishes a silent lost-commit accident from a deliberate revert before restoring anything.
- Push classes: ADDITIVE requires the freshly fetched remote tip to be an ancestor of HEAD (rebase your unpushed commit onto the new tip to restore this invariant — that is not a clobber); REWRITTEN uses --force-with-lease against the freshly fetched ref. On lease reject: STOP, reconcile both lineages, re-gate, re-lease. Never force-push past a second movement — report.
- Set a safety ref at the pre-restack tip before the first destructive step. One worktree per worker; a worker owning a branch forbids fixers on it.

## Gates and ledger rows at every push

- Gates on the exact final tree: fmt, all-profile clippy, scoped nextest for touched crates. A test run whose execution started before the tested tree reached its final state does not cover that state; rerun the suite on the final tree.
- Flaky-vs-interaction discipline: standalone both trees (raised slow-timeout) + full suite on BOTH trees (matched pairs). Head-only reruns prove "non-reproducing", never "pre-existing". Head red with base green keeps the push blocked; the fix adapts a test only to the change's intended truth (read the commit's own message) — if the change altered behavior it should not have, fix the change.
- Ledger rows (e.g. CONSTRAINTS.md CL rows): project-wide rows apply to EVERY tree regardless of touched paths — measure with the row's real check or record BLOCKED (unmeasured), never N/A. A test run does not prove a dependency-graph row (use `cargo tree --workspace --edges normal --locked`). A measured pre-existing FAIL is reported as FAIL with the exact command and scope reasoning.
- Push policy under a pre-existing row FAIL: hold pushes that change the surface the row governs (e.g. Cargo.toml/Cargo.lock for a dependency row) pending the owner's ruling; dependency-neutral pushes proceed recording the FAIL per push. State the hold once with the evidence; escalate the row-vs-owner disagreement to the owner (governance sentences usually make the owner govern).

## Worker orchestration under churn

- Coordinate by branch ownership: warn each worker when its base may move mid-work (re-fetch, rebase onto the newest tip, re-gate, push once; two movements = STOP).
- A worker that hits its wall with uncommitted work: verify the worktree directly (`git -C <path> status`) — harness `cd` quirks and wrong grep patterns fake "worktree missing". Resume in place with durability ordering: commit existing fixes first, gate once, push, then per-thread reply/resolve immediately (never batch resolutions for the end).
- A background test run with no completion notice is suspect: check the host process table once (`pgrep -fl nextest|cargo`) and cache-dir mtimes; if the process is gone, record the run abandoned/inconclusive and restart in the foreground. Do not wait on ghosts.
- Consent: an ask dialog that times out and auto-selects defaults is NOT user approval. Record both acts as held until explicit words arrive.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `stacked-pr-conflict-cascade-protocol` | Use when clearing merge conflicts across a stacked PR fleet while a concurrent writer p... | [stacked-pr-conflict-cascade-protocol.md](references/stacked-pr-conflict-cascade-protocol.md) |

