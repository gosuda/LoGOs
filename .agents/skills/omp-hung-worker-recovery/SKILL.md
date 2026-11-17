---
name: omp-hung-worker-recovery
description: Use when omp task subagents look stalled (request count frozen) during large parallel fan-outs; decide nudge vs successor.
---

# Hung omp worker recovery

## Detect
- The `req` count in `wait`/`proc://` output lags real activity. Never judge a stall from it alone.
- Check the transcript mtime and last entry:
  `stat -c %y ~/.omp/agent/sessions/<project>/<session>/<Name>.jsonl` and `tail -n 1` of it.
- Last entry is a `toolResult` and mtime is older than about 20 min: the model request is hung.
- Last entry is recent: the worker is alive. Leave it.

## Recover
1. First try `write agent://<Name>` with "continue from your last tool result". It queues behind a hung request and often does nothing.
2. A parked agent (stopped at budget, or finished) revives with full context on `write agent://<Name>` ("Queued ... revived").
3. Do NOT cancel a hung worker via `proc://<Name>/kill` and expect `write` to revive it. A cancelled task stays `cancelled`; messages do not restart it.
4. For a cancelled or budget-dead worker, spawn a successor: tell it to read `history://<Name>` (first user message = brief, last ~40 entries = state), copy `$HOME/.cache/emd-<Name>/tree` to its own snapshot, re-sync non-owned files, finish, and prove acceptance from binaries built in the shared tree.
5. Budget-stopped workers often leave a half copy-back. Diff snapshot vs shared tree before trusting the shared build.

## Notes
- `eval` `tool.write` to `agent://` times out; use the `write` tool directly, one call per agent, batched in parallel.
- You cannot cancel another agent's sub-subagent (`<Parent>.<Child>`).
