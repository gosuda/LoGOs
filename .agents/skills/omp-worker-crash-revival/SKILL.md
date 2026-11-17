---
name: omp-worker-crash-revival
description: "Use when omp task subagents fail with \"worker crashed\", RpcTimeoutError, or a pi_natives addon version mismatch, or vanish from proc:// after an omp restart."
---

# Revive crashed omp workers

## Symptoms and cause
- `Failed to load pi_natives native addon ... reports @X but this loader is @Y`: omp was upgraded during the session. Every new spawn fails until omp restarts. Workers that are already running are not affected.
- `RpcTimeoutError: Sync RPC obj on wN<->main got no reply within 120000ms`: one worker process died. Every agent hosted on it fails at the same moment. The task itself is not at fault.
- `proc://` lists no agents after a host or omp restart: every worker is gone. Their private snapshots on disk survive.

## Procedure
1. Crashed agent still listed as idle (RpcTimeout): write `agent://<Name>` with "your worker process crashed, not your task; resume from your snapshot <path>; same brief". The reply "parked; revived" confirms that the agent resumes with its context.
2. Addon mismatch: tell the user that a restart fixes spawns but stops the running workers. Keep collecting results from the running workers, and spawn again after the restart.
3. After a restart: relaunch each task under a new name (suffix 3, 4, ...). In the brief, name the predecessor snapshot (`$HOME/.cache/emd-<Prev>/tree`). Tell the worker to `diff -rq` that snapshot against the shared tree, and to reuse that work only after it verifies it.
4. Write the binding rules once in a shared contract file in the repo (for example `.outline/worker-contract.md`). Each brief then names that file and does not repeat the rules.
5. Record running workers, ownership, and pending parent edits in context notes, so that a restart loses nothing.

## Traps
- A worker reports failures that come from its own environment. Example: CLI tests read the binary path from `EMD_BIN` and fail when it is not set. Re-run the tests with that setting before you act on such a report.
- Two workers that need the same shared file (dump format, options.rs): give the file one owner, and route the other worker's needs to that owner by message.
