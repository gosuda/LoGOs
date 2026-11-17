---
name: preserve-outline-state-before-rewrite
description: "Use when writing .outline/audit/queue.json or other durable .outline state that may already hold a prior campaign's ledger; prevents unrecoverable loss when a second audit invades the same path."
---

# Preserve .outline state before rewriting it

Durable state under `.outline/` (audit queues, iteration ledgers, gate ledgers) is gitignored, so `git` cannot recover an overwrite. A second `audit-project` run writes `.outline/audit/queue.json` unconditionally, destroying any prior campaign's consolidated ledger.

## Procedure

1. Before the first write to a `.outline` state file that already exists, rename it: `mv queue.json queue.campaign<N-1>.json` or `queue.<date>.json`.
2. If the file was already overwritten, check recovery in order:
   - `rip -s` graveyard (only if `rip` did the removal — `write`/`edit` bypass it),
   - VCS (usually impossible: `.outline` is gitignored),
   - ZFS snapshots (`.zfs/snapshot`, `zfs list -t snapshot`),
   - surviving siblings: `.outline/audit/raw/*.json` (raw reviewer outputs) and `.outline/audit/iterations/*.json` (batch/verification records) usually survive an overwrite of the top-level queue.
3. Reconstruct a placeholder ledger naming what survived, what was lost, and pointing at the report artifact; never claim byte-faithful recovery.
4. Report the loss to the user in the final summary; do not silently absorb it.

## Trap

`write` and `edit` truncate without making a graveyard copy. The loss is discovered only when an advisor or a later step reads the file. Reconstruction from `raw/` + `iterations/` + the durable report (`local://*.md`) preserves the decision state but not the exact byte ledger (per-item statuses, fixAttempts, decisions list, lowDebt extraction).
