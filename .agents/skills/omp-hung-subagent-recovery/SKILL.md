---
name: omp-hung-subagent-recovery
description: "Use when an omp task subagent's request count or transcript stops moving for 20+ minutes during a large parallel fan-out."
---

# Hung omp subagent recovery

## Detect
- The `req` counter in `proc://` lags; do not trust it alone.
- Check the transcript mtime: `stat -c %y ~/.omp/agent/sessions/<project>/<session>/<Name>.jsonl`.
- If the last entry is a `toolResult` and the mtime is 20+ minutes old, the model request after it hung.

## Recover, in order
1. Message the agent once: `write agent://<Name>` with "continue from your last tool result". A parked or slow agent often resumes.
2. If nothing changes after about 10 minutes, do NOT kill it and expect a message to revive it. After `proc://<Name>/kill`, the agent stays `cancelled`, and later `write agent://<Name>` messages are delivered but never run.
3. Instead, spawn a successor task with:
   - `history://<Name>` (first user message = brief, last ~40 entries = state)
   - the predecessor's private snapshot path, copied to a new private snapshot
   - "re-sync files you do not own from the shared tree, finish, copy back"
   - acceptance evidenced from binaries built from the shared tree
4. A worker stopped by "Soft request budget exceeded" is resumable by message only if it is still `parked`; otherwise use step 3.

## Notes
- `write agent://...` from the eval kernel helper fails (protocol paths unsupported) and `tool.write` can time out; call the `write` tool directly, in parallel batches.
- You cannot cancel nested agents you did not spawn (`<Parent>.<Child>`).
- After a successor copies back, check for half-copied trees (for example, an empty directory registered in a module list) before trusting the build.
