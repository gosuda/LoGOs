---
name: plan-target-pool-dispatch
description: "Delegation, workpool dispatch, and multi-agent campaign control playbook: dispatching parallel file-disjoint plan-target workers in workpools with occupied-territory scoping, circuit breakers, and parent drain proofs, resuming failed or timed-out subagent tasks in place after provider errors without redispatch, and orchestrating multi-agent DAG campaigns across shared Rust workspace checkouts with error census accounting and compile hygiene."
---

# Plan-target pool dispatch

Fan out independent plan targets to parallel workers as one named workpool phase. Use for
campaign waves where 2+ plan steps touch disjoint file sets. Single edits or ordered
single-owner work: dispatch one task instead.

## 1. Extract briefs from the plan

Cut each target's verbatim plan text into `<plan-dir>/task-<N>-<ID>-brief.md` with awk over the
plan file, one heading pair per target. Before cutting, grep the plan for the target's ID:
heading numbers in memory drift from the file (a target remembered as step 12 was step 13),
and a wrong terminator silently over-extracts to EOF. Verify each cut with `wc -l` (a
multi-page brief is a sign of a wrong terminator).

## 2. Scope occupied territories before pushing

List every in-flight worker's exclusive file set (running pool items, background tasks,
the parent's own files). A new item is pushable only when its whole change scope is disjoint
from all occupied sets. For a plan item whose sites straddle an occupied file, re-cut it:

- the in-scope slice runs now, with every cross-owned site marked `REPORT, DO NOT EDIT`
  and named with file:line in the item contract;
- the cross-owned slice goes to the occupied file's owner or to a later phase.

Shared manifests, `dune-project`, and `*.opam` are parent-owned only. If two workers would
write one file, re-cut the wave, never serialize silently.

## 3. One pool per phase, push everything

Create one named workpool with the shared batch context (Goal / Constraints / Contract) and
push every item in one cell. Each item is self-contained: `# Target` (exact files, explicit
non-goals), `# Change` (step by step, anchors as hints to re-verify), `# Acceptance`
(observable result, scoped verification command, report path). Workers own one evidence file
each under the campaign's report directory and return a fixed packet:
`DONE | DONE_WITH_CONCERNS | BLOCKED | NEEDS_CONTEXT` + report path + one-line summary.

Loop-until-dry: when a worker finishes and frees territory, push the newly unblocked items
into the still-running pool in a later call. Move the circuit breaker up with the item count
(roughly n-2 DONE, else stop and rediagnose; never spend the remaining budget on a broken
partition).

## 4. Coordinate, then integrate

Workers message the parent about gate-relevant state; replies route work, they never approve
anything. Parent obligations at drain:

1. read every evidence file and spot-check headline claims (grep survivors, run the named
   scoped suite) — worker output is evidence, not truth;
2. fix cross-lane caller fallout and manifest edits yourself;
3. run the shared proof once (format promote, full gates), then commit per target.

Never let a worker commit during a multi-worker wave.

## Harness traps (oh-my-pi)

- `task` calls reject an empty `tools: []` array ("Unknown eval tool(s)") — omit the field.
- Put task spawns in later slots of a batch; slot 1 is flaky.
- Pool results auto-deliver; never poll. `pool.peek()`/`pool.status()` are the only
  non-consuming checks; "completely blocked" means call `wait`, nothing else.
- If the eval kernel is dead, a guarded `globals().get("pool")` with a continuation-pool
  fallback keeps pushes safe.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://plan-target-pool-dispatch/references/resume-failed-subagent-in-place.md` | Use when a task or workpool worker job is marked failed on a provider 402/429 model wall or timeout while the agent i... | [skill://plan-target-pool-dispatch/references/resume-failed-subagent-in-place.md](references/resume-failed-subagent-in-place.md) |
| `skill://plan-target-pool-dispatch/references/shared-checkout-rust-dag-orchestration.md` | Use when orchestrating many subagent owners that edit one shared Rust workspace checkout: error census, compile hygie... | [skill://plan-target-pool-dispatch/references/shared-checkout-rust-dag-orchestration.md](references/shared-checkout-rust-dag-orchestration.md) |
