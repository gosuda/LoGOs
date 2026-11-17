---
name: lane-wave-coordination
description: "Use when orchestrating parallel worker lanes over one shared tree (multi-worker coding waves, campaign integration): file-disjoint cuts, single-writer merge ownership, edit-cadence rules, false-green hazard controls, measured escalation, and the parent proof/commit mechanics for this workstation."
---

# Lane-wave coordination

Multi-worker waves over one shared checkout. Pool mechanics (spawning, batches) are the
harness's business; this covers what breaks between lanes.

## Cuts and ownership

- Scout the work list; assign each FILE exactly one owner. Cross-owned items are "report, do
  not edit" in the sibling's brief — the report is the follow-up's input, never a side edit.
- One owner per shared surface. When two targets interleave in one file set (same module, same
  suite), merge them into one lane with both briefs rather than splitting by hope.
- At merge time declare EXCLUSIVE ownership of the integration directory. Any foreign write
  after that is an integrity incident: identify the writer (ask; accept "it was me"), restore
  from the pre-merge snapshot, and fix the root cause at the instruction level — a diligent
  worker following a bad sentence did nothing wrong.

## Edit cadence (the shared tree is a public surface)

- Every increment must parse and build warning-clean between steps; siblings only see the tree
  between their builds, so a half-written file is a stall for everyone downstream.
- Large bodies: write to a scratch name, compile-check against the real interface from a
  private build dir, then `mv` into place (atomic — the tree sees old-or-new, never half).
- Interfaces land WITH their bodies. A `.mli` without its `.ml` is the same breakage as a
  syntax error.
- Escalate MEASURED: probe the shared build first, then report the exact error and the cycle
  count; offer to re-cut an item too large to land incrementally; require a named broadcast
  ("X green") as the unblock trigger instead of standing watches or polling.

## False-green hazards and their structural answers

Each was observed producing wrong greens; each answer closes the class, not the instance.

1. Always-true predicates (a `contains` that returns true): negative-test every checker once —
   one deliberately absent needle must report missing.
2. Vacuous assertions (satisfiable under mutation): mutation-probe each pin; upgrade to a
   distinctive token where the message is contract; a test that survives its own bug is deleted
   or strengthened, never shipped.
3. Probe leakage: negative probes live in the CHECK DRIVER's needle list or a scratch copy,
   never in the module under test — a leftover probe also poisons restore snapshots. Delete
   probes after the probe run.
4. Endless-animation test loops: a virtual-clock runner advances through every sleeper, so a
   self-re-sustaining timer loop never terminates. Scripted runs of such programs end with the
   quit key; animated cases get bounded frames.
5. Stale driver binaries: an old executable runs after a failed build and reports dead greens.
   Gate every run behind a build exiting 0 in the same command.
6. Empty-work stubs: make "asserted nothing" an error (exit 1) so a stub cannot pass.

## Acceptance semantics

- Merged-tree re-verification is the sole acceptance. Lane self-reports are evidence (of
  needles, behavior, effort) — never of the shipped result. A green from before a supersession
  proves the needles, not the render.
- Verified rules go to a canonical `local://` ledger the moment they settle (one wording,
  source-pinned); later phases execute from it instead of re-deriving from transcripts. When
  two measurements conflict, adjudicate against the landed tests or a decisive probe — and say
  plainly when your own prior derivation was wrong.

## Workstation mechanics (this host, Charamel-scale OCaml trees)

- `export TMPDIR=/dev/shm/charamel-tmp` first on every dune/opam command; `eval $(opam env
  --switch=rd --set-switch)` per command. For git batches whose pre-commit hook runs dune, wrap
  each command in `bash -lc "eval $(opam env --switch=rd --set-switch) && ..."` — a scripting
  kernel without the switch env fails the hook with "library not found".
- Root `/` is full; `/dev/shm` is large. Scratch, build dirs (`--build-dir` on lock
  contention), and commit message files go under `/dev/shm/charamel-tmp`, never `/tmp`.
- Commit message files + `git commit -F` (heredoc-free); one concern per commit; the pre-commit
  hook builds the WHOLE tree, so in-flight sibling edits block commits — commit only when the
  tree is quiet.
- Opam regeneration from `dune-project`: `dune build *.opam` is a no-op (source targets); use
  `dune build @install` (its rc=1 is the promotion diff report) then `dune promote`.
- dune-project depends tails: a nested `(and ...)` dep closes with 4 parens at block end; a
  plain dep with 3.
- Internal URIs (`artifact://`, `agent://`, `local://`) go through the read/write tools, never
  bash. Task spawns go in later batch slots (slot 1 is flaky); an empty `tools: []` array is
  rejected — omit the field.
