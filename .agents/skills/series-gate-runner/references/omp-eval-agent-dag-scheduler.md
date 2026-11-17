---
name: omp-eval-agent-dag-scheduler
description: 'Use when running a long multi-agent DAG campaign from the omp eval kernel (agent() handles, tick loop, worktrees per node): approved-plan injection bloat, subagent context deaths, provider fallback cascades, handle expiry, lane timeouts, and hot-reloading scheduler code.'
---

# Eval-kernel agent DAG scheduler: robustness traps

Lessons from a 47-target stacked-PR campaign driven by an idempotent
`tick()` in the Python eval kernel.

## Context floor: the approved plan is injected into every subagent
- In a session executing an approved plan, the harness puts the whole
  plan file (`planReferencePath`, e.g. `local://<plan>.md`) into every
  subagent system prompt (`subagent-system-prompt.md`, "§ Plan").
- A ~1 MB plan put each agent at ~307k tokens before its first action;
  agents died near 350k. Check first-turn `totalTokens` in
  `~/.omp/agent/sessions/<proj>/<session>/<agent-id>.jsonl`.
- Fix: keep only rules + index at the approved-plan path; move the full
  text to `<plan>-full.md` with identical line numbers and cite spec
  ranges from it in assignments. Restart live agents (cancel + rerun) so
  they pick up the small prompt (verified: ~77k at start).

## Context nudge
- Read the last `"totalTokens":N` from the tail of the agent's jsonl.
  Past ~230k, `h.send(...)`: save progress with `context_notes`, then
  `new_context`. Nudge once per handle id.

## Provider failures
- Fallback chains end in whatever provider is last; if it is out of
  quota, a 429/403 cascade becomes a fatal error. Inspect with
  `grep -o '"type":"model_change"[^}]*\|"errorMessage":"[^"]{0,150}'`.
- Measure where time goes (tool time vs model time from
  `tool_execution_start` → `toolResult` timestamps) before blaming code.
- Classify transient errors by regex (quota, no left credit, rate limit,
  429, 502/503, overloaded, result expired) and rerun the step.
- Count only no-progress retries: fingerprint the worktree
  (`HEAD` + `git diff HEAD`); reset the counter when it changed.
- AIMD concurrency: transient failure → cap-1 (floor 2); success →
  cap+1. Account-wide rate limits make fixed high concurrency worse.
- Never edit `~/.omp/agent/config.yml` model order without user consent;
  an `ask` timeout is not consent.

## Handles
- `h.done()` raises `RuntimeError: unknown agent handle ...; result
  expired` after the host delivered the result. Treat as settled and read
  the answer back from `read("agent://<id>")` (JSON for schema agents).
- Mark a handle seen (`results[kind+"_seen"] = h.id`) before folding.

## Long commands
- `bash` default timeout 300 s kills full test lanes. Run lane scripts
  under `hub op:start` (pty false) and `hub op:wait for:exit
  timeout:3000`; tell lane agents the same in their brief.
- `tick()` with several `git worktree add` calls exceeds the 30 s eval
  default: pass `timeout=600`.

## Hot-reloading scheduler code
- `%load` resets module globals and loses live handles. Instead:
  `save(); keep = dict(state=..., handles=..., deps=..., ...);
  exec(compile(read(path), path, "exec"), globals()); globals().update(keep)`.
- Edit the scheduler file with string replace + `compile()` check in
  eval; the edit tool can refuse ranges it has not displayed.

## Topology
- Implementation edges: declared `requires` plus >= 2 shared modified
  src files, restricted to publication ancestors; one shared file is left
  to the rebase. Critical path dropped 24 → 13.
- Prioritize free slots in publication order when publication is serial;
  cap lanes lookahead (unproven ancestors <= 2) since a base fix
  invalidates every descendant's lanes.
- Sweep for stale nodes each tick (restacked, idle, base head moved).
