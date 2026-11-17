---
name: omp-stalled-subagent-revival
description: "Use when omp task subagents stall, crash with RPC timeouts, or a cancelled agent may come back and duplicate work."
---

# Reviving stalled or crashed omp subagents

## Detect a real stall
- The `req` counter in `wait`/`proc://` output lags. Do not judge a stall by it.
- Check the transcript instead: `~/.omp/agent/sessions/<project>/<session>/<Name>.jsonl`.
  - `stat -c %y` gives the last write time.
  - `tail -n 1` shows the last entry. A `toolResult` with no later entry for 20+ minutes means the model request hung.

## Revive
- Crash (`RpcTimeoutError: Sync RPC ... got no reply`, "worker crashed", one worker process taking 5-8 agents down at once): `write agent://<Name>` with "resume from your last completed step". The reply `Queued ... (was parked; revived)` means it resumed with full context.
- Hung request: a message alone queues until the hung request ends. First `write proc://<Name>/kill` (empty content), then `write agent://<Name>`.
- Request-budget stop ("Soft request budget exceeded"): message it with a narrowed finish-only scope (copy back, report). Otherwise spawn a successor whose brief points at `history://<Name>` and the predecessor's private snapshot.

## Traps
- After `proc://<Name>/kill`, `proc://` may still say `cancelled` while the agent later resumes from a queued message. Before spawning a successor, check the transcript mtime. If the predecessor is writing again, cancel the successor so two agents never own the same files.
- `agent://<Name>.<Child>` sub-subagents cannot be cancelled by the grandparent.
- In the eval kernel, `write()` rejects `agent://` and `tool.write` to `agent://` can hang. Use the `write` tool directly, one call per agent, batched in parallel.
- A mid-copy-back worker can leave the shared tree unbuildable (file landed, model field not yet). Message that worker to finish copy-back; rerun parent checks afterwards.
- Long bash checks can lose output; redirect to a file and `cat` it at the end.
