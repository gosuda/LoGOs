---
name: parallel-spec-id-allocation
description: Use when several parallel subagents append numbered requirement rows (e.g. lanes-51) to one shared spec file and an ID checker such as specgen -check fails on duplicates.
---

# Parallel spec ID allocation

## Trap
Workers develop in private snapshots and pick "the next free ID" from their stale copy. Two workers then copy back rows with the same ID, and the ID checker fails (e.g. `go run ./tools/specgen -check`: `lanes-51 repeats`). Renumbering by one worker can collide again with a third.

## Rule
1. In every brief that may add spec rows, state: immediately before copy-back, re-read the shared spec file, choose IDs above the current maximum, then run the ID checker in the shared tree after copying.
2. When a collision appears, the later writer renumbers its own rows only; rows other code or tests cite keep their IDs. Grep `spec proofs tools internal crates` for the old IDs before renumbering.
3. Tell dependent workers (Lean proof workers citing theorem rows) the new IDs.
4. Parent verifies with: `grep -o '^- PREFIX-[0-9]*' FILE | sort | uniq -d` (empty = clean) plus the checker exit 0.

## Related trap: generated lookup tables in Lean proofs
A proof that evaluates a string-keyed generated table by `decide`/`rfl` costs kernel time linear in table size; each new kind's constants can push it past maxHeartbeats. Interim: `set_option maxHeartbeats N in` on the affected theorems. Lasting fix: generate one definition per constant so proofs reduce only what they use.
