---
name: resume-failed-subagent-in-place
description: "Use when a task or workpool worker job is marked failed on a provider 402/429 model wall or timeout while the agent is still alive and idle: verify its preserved work, then resume it via hub send instead of re-dispatching."
---

A provider quota error (402 insufficient credits, 429 rate limit) or a turn timeout kills the worker's JOB, not its AGENT. Its worktree, folded commits, gates, and full context survive, and the roster still shows it (hub jobs lists it under "Running Agents — not job-backed", and `history://<id>` reads). A re-dispatch throws that context away and re-does hours of triage; resume in place instead.

1. Verify preserved state before messaging. Read the worker's transcript tail (`history://<id>`) for its last claimed state, then inspect its worktree yourself (`git -C <wt> status --porcelain`, `git log --oneline -3`, `git rev-list --count <base>..HEAD`). Pool output is evidence, not truth.

2. Correct stale guidance you gave earlier. Fixup folds and autosquash rewrites change every later SHA, so a head SHA you quoted may now name an intermediate commit. Name the current head and tell it to take lease values from the live remote at push time.

3. Message it via `hub op: send` with exactly: what is preserved (current SHA plus the facts you verified), what killed the turn (the provider error, so it does not re-diagnose), the exact remaining steps, and the corrections. A successful wake returns "revived".

4. Tell it to re-run any background commands it was waiting on. Its background bash jobs died with the turn; "waiting on bg job" loops are dead ends.

5. Guard against double ownership. The pool may treat the failed item as failed and hand it to another worker, creating two writers on one worktree. Peek the pool or the job roster after reviving; if a second worker claimed the item, tell one of them to stand down, keeping the one that holds the work.

6. Fall back to respawn only if the resume fails: no response, or the worker reports its state lost. Then rebuild from the worktree per subagent-salvage-and-continue.

7. Record the wall. Provider-quota deaths across several workers are a fleet-level problem: name the dead providers and their error signatures, probe candidates before reordering model roles, and defer the config edit when the probe harness itself stalls (a timeout on a model known to work is a broken probe, not a dead model).
