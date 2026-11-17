---
name: land-multi-lane-wave
description: "Use when landing a multi-worker campaign wave: triage cross-lane reports, run the parent proof gates, and cut per-target commits through a gate-bearing pre-commit hook."
---

# Land a multi-lane wave

When several subagent lanes return uncommitted work on one tree and the wave must end green with one commit per target.

## 1. Reconcile before acting

- Read every lane's return packet and report; pool output is evidence, not truth.
- Cross-read reports: one lane's "broken sibling file" is often stale by the time you look. Check the live tree (grep the named symbol) before treating a break as real. Owners fix their own files; route, never edit.
- Lane-reported defects can be wrong too: verify against base (`git show <base>:<path>`) before acting. A reported "defect" may be pre-existing behavior; a reported "deletion" may have removed a pre-existing test body while leaving its registration (compile error later). No-weakening rule: restore pre-existing assertions; route genuinely weak ones to the hygiene task.
- If a reviewer's verdict packet dies (429, timeout) but its transcript adjudicated every target, treat the transcript as evidence: record residuals honestly, fix what it found, note the truncation.

## 2. Parent proof

Run in order, capturing exit codes (never pipe builds):

1. `dune build @fmt` (rc=1 with diffs is expected) then `dune promote`.
2. `dune build --profile release` — rc=0 under `-warn-error +a`.
3. `dune runtest --profile release`.
4. Zero-survivor greps for every deletion the lanes claim.

Traps:

- A runtest timeout is not automatically a hang. Read the async log's suite summaries (`grep 'Test Successful\|Testing '`); if the suites' own times total seconds, the wall clock was I/O (a disk-full pool stalls exactly this way). Fix the disk, re-run: dune caches completed test actions, so a re-run finishes the missing ones fast.
- Full disk: `df` both volumes first; freeing one regenerable build dir can unpin ZFS quota accounting. Deleting `_build` is allowed (regenerable); user data and history need the ask-gate. Keep scratch and message files on a volume with headroom.

## 3. Per-target commits

- Message discipline: subject capitalized imperative, 50 target / 72 hard; body at 72 carrying what, why, and every named deviation. Write message files to scratch, then `git commit -F`.
- Run every git command under the toolchain env (e.g. `bash -lc "eval $(opam env --switch=rd --set-switch) && <cmd>"`): a kernel-side driver without it makes the pre-commit hook see a different world (missing libraries) and fail the gate spuriously.
- Path groups: assign each file to its dominant concern; use pathspec excludes (`:(exclude)path`) for files two targets both touched; order commits so single-file groups land before their directory groups.
- After the batch: `git status --short` must be empty of code. Strays outside every path group mean one concern is unlanded — give it its own small commit.
- Each commit runs the gate-bearing hook; incremental caching keeps it fast.

## 4. Close out

- Flip tracker items only when their work is committed; leave partial items open with the remainder named.
- Update the session notebook: commits landed, catches made, what is in flight, what waits on the user.
