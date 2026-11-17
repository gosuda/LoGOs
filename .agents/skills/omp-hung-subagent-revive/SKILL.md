---
name: omp-hung-subagent-revive
description: Use when omp subagents show frozen request counts or no progress; distinguish a stale counter from a hung model request and revive without losing context.
---

# Revive hung omp subagents

## Diagnose first
- The `req` counter in the wait/proc listing lags. Do not judge a stall from it.
- Check the transcript file mtime and last line:
  `d=~/.omp/agent/sessions/<project-dir>/<session-dir>; stat -c %y "$d/<Name>.jsonl"; tail -n 1 "$d/<Name>.jsonl" | cut -c1-400`
- Hung = mtime older than ~20 min AND the last entry is a `toolResult` (a model request is pending). Recent mtime = alive; leave it.

## Revive a hung worker (keeps full context)
1. `write proc://<Name>/kill` with empty content. This cancels the hung request; the agent stays live.
2. `write agent://<Name>` with: "your model request hung; resume from your last tool result (<one-line summary>) and finish."
3. The agent reappears as `<Name>-2` in the proc list.

## Do not
- Do not respawn a fresh worker for a hung one; its context is lost.
- A plain message to a worker whose request is hung queues until the request ends. It does not unblock it; kill first.
- In eval, `tool.write` to `agent://` can hang; use the write tool directly, one call per agent, in parallel.

## Budget stops
- "Soft request budget exceeded" leaves the agent resumable. For near-done work, message it to finish only the copy-back and report. For larger remaining work, spawn a successor that reads `history://<Name>` and reuses `$HOME/.cache/emd-<Name>/tree`-style private snapshots.
