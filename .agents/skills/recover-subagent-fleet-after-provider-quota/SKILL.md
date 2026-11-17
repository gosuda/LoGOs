---
name: recover-subagent-fleet-after-provider-quota
description: Use when many omp task subagents fail at once with provider 402 or 429 quota errors and must be relaunched on another approved model.
---

# Recover a subagent fleet after a provider quota failure

## Signals

- Many `task` results arrive as `failed (exit 1)` with `402 Subscription access is currently blocked`, `429 You've exceeded your subscription rate limits`, or `resource_exhausted: Reached free model rate limit`.
- `write agent://<name>` resumes answer `Wake turn failed: 429 ...`. A resume uses the agent's original model, so it fails the same way.
- A second route can fail minutes after the first. Workers that still run after the first wave of failures are not safe; expect them to fail too.

## Cause to check first

A large fleet exhausts the default route's quota. Every subagent starts with the full rules and any inlined plan (observed: 230K to 360K tokens per start), so 50 workers cost far more than their task text suggests. Size the fleet from that start cost, not from the task count.

## Procedure

1. Stop spawning. Read `proc://` to see which agents still run.
2. Probe quota with ONE resume of a nearly finished agent. If it fails, do not resume the rest.
3. Survey damage before any relaunch:
   - `df -h` on the work filesystem. A full disk truncates files mid-write.
   - List empty untracked files: `git ls-files --others --exclude-standard -z | xargs -0 stat -c '%s %n' | awk '$1==0'`.
   - Build and test per package to learn which partial slices compile.
4. Ask the user how to continue (inline, another approved model, or wait). Changing the model is the user's decision.
5. Probe candidate models with a trivial task each (`date -u` and reply READY), one `tasks[]` batch. Compare the first-request cost shown in the status line and pick the cheapest that answers.
6. Relaunch as NEW tasks with the `model` field. Traps:
   - `task_deep` (and any agent with `task.agentModelOverrides`) rejects a per-call `model` at preflight. Use the default `task` agent when you set `model`.
   - A model id missing from the live registry fails preflight for the whole batch. Remove it and resend.
7. Hand each new worker its predecessor:
   - "Read `history://<OldName>` first: its first message is the original assignment; the rest shows decisions and the stopping point."
   - State what is on disk, what does not compile, and which files were emptied.
   - Tell it to keep sound files, repair the rest, and finish every original acceptance item.
   - Tell it to put build caches under `/tmp` and remove them, when the home disk is nearly full.
8. Cap concurrency (8 worked) and relaunch in waves ordered by the critical path. Start the next wave only as slots free.
9. Parent-owned files emptied by the full disk are the parent's to restore.

## Quality traps after a relaunch on a cheaper model

Observed with edit-only workers (no build, no test) on a cheaper route: most returned code that did not compile or tests that failed on first run.

- Typical defects: an import dropped or left unused, a declaration deleted during a rewrite (a struct, a helper), a wrong standard-library signature, a missing closing brace, a switch case lost when a new case was added, a test expectation that contradicts the fixture.
- Run `go build ./...` and `go vet ./...` (or the stack's equivalent) on the whole tree after every wave. Do not trust a worker's "verified by reading".
- A worker's "tests pass" under a build overlay that patches other workers' files is not a pass on the tree. Rerun on the plain tree.
- Give corrective workers permission to run targeted checks on their own packages (`go vet`, `go test`, one test file). An edit-only corrective loops through the parent once per compile error.
- Tell each worker to check every edited file's import block against its body before it finishes.
- A pre-existing test that newly fails is a regression in the new production change, not a test to rewrite. Say so in the corrective brief.
- When a corrective changes test expectations to match its reading of the plan, check those changes against the plan text before accepting them.
- Two workers in one package break each other's compile. Tell each to retry a few times when the package fails to build on a file outside its list.
- A woken predecessor and its corrective can both edit the same file (seen: a duplicate import line). Reread the file after both report.

## Report to the user

State the failure, the model chosen and why, the per-start cost, what was lost (uncommitted files only, if commits are intact), and the order of the remaining waves.
