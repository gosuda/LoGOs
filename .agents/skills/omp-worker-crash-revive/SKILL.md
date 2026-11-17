---
name: omp-worker-crash-revive
description: "Use when several omp task subagents fail at once with \"worker crashed\" / RpcTimeoutError, or vanish after an omp restart or upgrade, and work must resume."
---

# Revive omp subagents after a worker crash or restart

## Symptoms
- Several `task` agents fail at the same moment with `Subagent worker wN exited mid-run: worker crashed` and `RpcTimeoutError: Sync RPC ... got no reply within 120000ms`. They share one worker process; the task itself did not fail.
- New spawns fail with `Failed to load pi_natives native addon ... omp was upgraded while this session was running`. Running agents keep working.
- After omp restarts, `read proc://` lists no agents at all; every running agent is gone.

## Procedure
1. Crash of a shared worker (agents still listed as idle): send each one `write agent://<Name>` with "your worker process crashed, not your task; resume exactly where you stopped from your snapshot <path>; same brief". The reply `Queued ... (was parked; revived)` means it keeps its full context. This is cheaper than respawning (a respawn reloads 350K+ tokens).
2. Addon-version mismatch: spawns cannot succeed until omp restarts. Tell the user; a restart kills the running agents, so let them finish or accept the loss.
3. After a restart: agents are gone, but their private snapshots (for example `$HOME/.cache/emd-<Name>/tree`) survive. Respawn with a new name suffix and a brief that says: diff the predecessor snapshot against the shared tree, reuse only verified work, never trust half-written files.
4. Keep a persistent notebook (context notes) listing every running agent, its snapshot path, and file ownership, so the respawn briefs can be rebuilt without the lost transcript. Recover elided briefs with `grep` on `history://current/full`.
5. Tell resumed workers: one build at a time on a loaded host, and never yield while a build they started is running.
