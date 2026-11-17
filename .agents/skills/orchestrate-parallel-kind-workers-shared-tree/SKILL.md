---
name: orchestrate-parallel-kind-workers-shared-tree
description: "Use when a parent agent runs 10+ omp subagents that copy work back into one shared tree and must verify each result itself (parity, builds, proofs)."
---

# Orchestrating many workers on one shared tree

## Verification traps
- A comparison script MUST fail closed when a binary is missing. `cmp <(missing-bin ...) <(missing-bin ...)` compares two empty streams and reports SAME. Guard at the top: `[ -x "$V/bin-a" ] && [ -x "$V/bin-b" ] || exit 2`.
- Build into a fresh directory per check (`.../bN`) and chain with `&&`; print BUILDFAIL and stop on failure. Never reuse old binaries silently.
- Background job output can be truncated. Write combined results to a file (`{ ...; } > "$O" 2>&1; cat "$O"`).
- A shared-tree build break is usually a worker mid copy-back (new file landed, registration not yet). Message that worker with the exact compiler error; rerun after it reports.
- Never edit a root import/registration file (e.g. Lean `Elegant.lean`) while a build job is running; rerun the build after edits.

## Worker health
- Status-line request counts lag. Check transcript mtime under `~/.omp/agent/sessions/<project>/<session>/<Name>.jsonl` before judging a worker stalled.
- Transcript ends in a toolResult with no new lines for 20+ min: the model request hung. Cancel with `write proc://<Name>/kill` (empty content), then `write agent://<Name>` to revive with full context. If it stays cancelled, spawn a successor that reads `history://<Name>` and copies the predecessor's private snapshot.
- A worker-process crash (RPC timeout on wN) stops every agent on that process at once. Revive each with a `write agent://<Name>` message.
- Request-budget stops (soft budget) leave work partly copied back. Spawn a successor that compares the predecessor snapshot with the shared tree file by file.
- Before spawning a successor, check the predecessor is not live again; two owners of one kind overwrite each other. Cancel the newer one.
- `eval` `tool.write` to `agent://` hangs; use the write tool directly.

## Coordination
- Append-only spec files with numeric ids collide when many workers add rows. Tell every worker to re-read the file and pick ids above the current maximum just before copy-back, then run the generator check.
- When a shared dispatch file changes shape (switch -> table), message every in-flight kind worker with the new registration pattern immediately.
- One owner per cross-cutting component (icons, braille renderer, constant tables); route related findings from other workers to that owner and remove them from the other briefs.
- Reject worker tests that pin saved output bytes from one engine; require tests whose expected value is computed from the spec rule.
- Reject "document the residual failure" for validator failures; a failing hard constraint is a defect to fix at its root cause.
