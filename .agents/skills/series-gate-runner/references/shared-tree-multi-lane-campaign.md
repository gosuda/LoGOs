---
name: shared-tree-multi-lane-campaign
description: "Coordinate parallel subagent lanes editing one shared checkout: transient-break cadence, probe-surface rules, single-writer merge ownership, and lane-addressing discipline."
---

# Shared-tree multi-lane campaign discipline

Use when 3+ subagent lanes edit one shared checkout concurrently (no worktree isolation) and their
builds depend on each other's files. Worktree campaigns use `multi-worktree-campaign-traps` instead.

## Landing shape (the failure class this exists for)

A lane authoring a large body in place leaves the shared tree unparseable for minutes at a time.
Four windows of one interface-ahead-of-body lane blocked every downstream lane for a full wave.

- Increments land parseable and warning-clean. Never leave a `.mli` without its `.ml` in the tree
  between steps; land stub bodies with interfaces.
- Large bodies use the atomic swap: write `<file>.new`, compile-check it against the real `.mli`
  from a private build dir, `mv` into place. The tree then sees old or complete, never half-written.
- Escalate on measured state, never on hearsay: probe the failing build yourself, quote the exact
  error and its timestamp-drift between probes, then rule. Transient churn ("the error moved three
  lines") is authorship, not a stall — say so and give the technique, not a scolding.

## Ownership

- One writer per mutable surface. The merge/integration owner holds exclusive rights to the
  integration tree from merge start to final verification; every other lane reports, never edits.
- Authority split in nested fan-outs (a lane that spawned its own workers): lane owns mechanics
  (staging dirs, registries, drivers), parent owns the final deliverable and its acceptance gate.
  Write the split into the worker contract explicitly.
- Probe rule: negative probes live in the probing lane's own check DRIVER (or a /dev/shm scratch
  copy), are deleted after the run, and a smoke/test module is never the probe surface. An
  instruction worded "replace one needle... then restore it verbatim" aims at module files and
  WILL be executed literally against the only copy in existence. Probe-surface leakage produced
  both a truncated module and a leftover bogus needle in a merged tree.
- The restore source (pre-merge snapshot) is evidence: sweep it for probe artifacts before any
  restore, and cross-check its file census against the expected module count.

## Communication

- Lane-internal traffic routes by agent id; `agent://all` broadcasts reach the parent and every
  peer. Tell lanes to tag parent-bound messages "for the parent" in the first line.
- Trigger signals, not parent watches: the unblocking lane broadcasts one named signal ("X green")
  when its scoped build passes; blocked lanes key their retry loops on it and call a premature
  signal once rather than retrying.
- Identity of writers matters more than blame: when foreign writes appear, ask for file + intent +
  probe-or-fix; restores depend on provenance. Accept instruction-level root causes ("my wording
  aimed at the wrong surface") as the correct analysis and fix the wording at its source.
- Partial deliverables beat nothing: instruct workers to mark failing names "failed, with reason"
  and move on; label verification honestly (driver-green vs written-unverified vs false-green).

## Verification

- Self-reported "ok" is evidence, not proof: one lane's `contains` returned true unconditionally
  and minted five false greens. Negative-test every check driver once (a deliberately absent
  needle must report missing); empty assertion lists must fail closed (exit non-zero).
- The merged tree re-run is the only proof that counts after any file moves; treat all pre-merge
  self-reports as unproven until it re-runs.
- Watch for harness semantics traps before blaming ports: a scripted runner without the full
  scheduler turns endless workloads into wall-clock timeouts and turns "push then exit" into
  silent non-delivery. Measure the harness once, write the verified rule into the record, and
  cite the positive test case.
