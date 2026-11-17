---
name: omp-upgrade-mid-session-fleet-relaunch
description: "Use when new omp subagents crash at start with \"Failed to load pi_natives native addon ... omp was upgraded while this session was running\", or after an omp restart killed a running worker fleet."
---

# Relaunch a worker fleet after an omp upgrade or restart

## Symptoms
- `task` spawns fail at once: `Subagent worker exited before ready ... Failed to load pi_natives native addon ... reports @X, but this loader is @Y. omp was upgraded ... restart omp`.
- Workers that were already running keep running. Only new spawns fail.
- After omp restarts, `read proc://` lists no agents. Every worker is gone, and no result is delivered.

## Procedure
1. Do not retry spawns in the old process. Every retry fails the same way. Tell the user that a restart fixes spawns but stops the running workers. Keep collecting results from the running workers until the user restarts.
2. After the restart, run `read proc://` to confirm which workers are gone.
3. Check what each dead worker left behind. Workers that use private snapshots (`$HOME/.cache/emd-<Name>/tree` style) never reached the shared tree. Run `git status` to confirm that nothing half-written was copied back.
4. Relaunch all lost workers in one `task` batch. Use new names (suffix `3`, and so on). Pin the model when provider quotas failed before.
5. Shared context for the batch:
   - Make your own snapshot.
   - Diff the predecessor snapshot against the shared tree (`diff -rq`, excluding target, .git, node_modules, .lake) to find its work.
   - Reuse that work only after you read and verify it.
   - Run one build at a time on a loaded host, and never yield while a build runs.
6. Rewrite the briefs. Briefs from the old session may be truncated in history. To recover a lost backlog item, grep `history://current/full` for its keyword. Do not guess what the item meant.
7. Update the context notebook: the restart time, the new worker names, and the predecessor snapshot of each.
