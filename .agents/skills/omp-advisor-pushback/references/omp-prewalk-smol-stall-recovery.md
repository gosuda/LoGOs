---
name: omp-prewalk-smol-stall-recovery
description: 'Use when omp subagents stall or die at their first edit/write, hang silently on a 429 rate limit, or report quota exhaustion from a model nobody asked for (prewalk switch target). Covers the prewalk root cause, live-probing smol candidates with omp -p, reordering modelRoles.smol in ~/.omp/agent/config.yml, and cancel-then-requeue of stalled task handles from an eval kernel.'
---

# omp prewalk smol stall recovery

## Root cause
A task agent configured with `prewalk: true` (e.g. `task_ultra`) switches to the FIRST model of the `smol` model role at its first edit/write call (the harness logs `Prewalk: switched to ... after first edit call`). If that model is quota-exhausted or rate-limited, every agent dies at its first edit. Worse, a 429 with a "limit will reset at" message does not fail over: the agent hangs silently until cancelled, not retried.

## Diagnosis
1. Read the agent session jsonl tail:
   `d=~/.omp/agent/sessions/-blockchain-btcrs/<session>/; tail -1 $d/impl-<ID>.jsonl`
   A `"stopReason":"error"` with `errorStatus` 429/402 and a stale `mtime` (>10 min) means hung, not retrying.
2. Confirm the prewalk switch target: `rg '"type":"model_change"' $d/impl-<ID>.jsonl | rg -o '"model":"[^"]*"'`.

## Fix
1. Probe smol candidates live before reordering (a doc claim is not evidence):
   `timeout 90 omp -p --no-session --no-tools --no-lsp --model=<m> "Reply with the single word OK."`
   Known failure signatures: `quota exhausted` (commandcode/tencent), `402 insufficient credits` (pgsgrove), `429 Usage limit reached` (zai glm-5.3-flash), `429 quota exhausted` (xiaomi-token-plan-sgp).
2. Reorder `~/.omp/agent/config.yml` `modelRoles.smol` so verified-working models lead and exhausted ones trail. `agentModelOverrides.<agent>` takes precedence for that agent; leave it alone unless it also names a dead model first.
3. Add `insufficient.credits|insufficient_quota` to the scheduler's TRANSIENT regex so a 402 retries instead of failing the target.

## Cancel and requeue (eval kernel)
```py
handles[(t,"impl")].cancel()      # t = target id
node(t)["impl"]="pending"
handles.pop((t,"impl"),None)
save(); print(tick())
```
Edits in the worktree survive; the retry resumes from the uncommitted state.

## Watch
After the fix, verify each new agent's `model_change` chain ends on a working model and that session mtimes keep advancing. Tell the user about any `~/.omp/agent/config.yml` edit.
