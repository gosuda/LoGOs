---
name: omp-subagent-handoff-and-stall-traps
description: "Use when orchestrating many omp task subagents: handing one agent's report to another, detecting a stalled worker, stopping a finished or killed agent that keeps writing files, briefing a worker that might delegate to nested agents, when new subagents fail at start after omp was upgraded mid-session, or when workers die on provider rate limits or a whole provider goes down and the fleet must be relaunched on another model."
---

# omp subagent handoff and stall traps

Observed while orchestrating about 100 `task` subagents in one session.

## Hand a report to another agent

- The inline task result is a preview. A long report is cut at about 7 to 8 KB.
- Do not save `agent://<Name>` or the preview to a file for another worker. Read the full field:
  `read agent://<Name>/report:raw` and write that text to a shared file.
- For a pool item, `read agent://<pool-agent>:raw` returns the full text; a bare `agent://<pool-agent>` read is cut near 4 KB. `pool.peek()` output is also cut (near 24 KB); save from `agent://<pool-agent>:raw`.
- Compare the saved byte count with the `size` in the result's `<meta>` line. A smaller file is truncated.
- When a file was already handed out truncated, overwrite it in place and message each consumer to re-read it.

## Detect a stalled worker

- A request count that does not move is weak evidence. Deep agents can spend minutes in one request.
- Strong evidence: no file under the worker's directory changed. Check with
  `find <dir> -mmin -12 -type f` or `ls -la --time-style=+%T`.
- `history://<Name>:-12` shows the last tool calls. Reads only, for 15 minutes or more, means it is still planning.
- First send one nudge: "start with one finding: fixture, test, fix, test; one tool call per step".
- No write after the nudge: kill it and split the work into two `task` (not `task_deep`) workers with disjoint files. Name the owner of each shared file in both briefs.
- Put "work in small steps with a tool call per step; do not plan the whole change before the first edit" in briefs for large fix lists.

## A whole provider goes down mid-fleet

- Symptom: the request count of EVERY worker on one pinned model freezes at the same moment, newly spawned workers show no request count at all, and no repository file changes (`find . -mmin -12 -type f`). Ten or more minutes later each worker fails with `Per-call model <provider>/<model> is not an available chat model.` or `No API key for provider: <provider>`.
- Do not nudge or split: the workers are not planning, the provider is gone. Do not keep dispatching on that model; every new worker stalls the same way.
- A model the user names is usable only if the harness approves it. An unapproved pin fails preflight at once: `Per-call model <id> is not approved for agent "task": use a model named by a chat role configured outside project settings, the selected agent's own frontmatter, or the parent's model`. Never substitute silently: show the user both error lines and ask which approved model to use (one `ask` form with the approved ids as options).
- Relaunch without retyping the briefs: a new worker can read its predecessor's brief. Dispatch one task per failed worker whose text is only `Previous agent: <OldName>. checks: <own package|none>.`, and put in the shared `context`: "Read `history://<PreviousAgentName>`; the first user message there, which starts with `Complete assignment thoroughly:`, is your assignment; later messages show what that worker had already learned; if you cannot read it, stop and say so. Then run `git status --short` on your target files and keep sound partial edits." The transcript holds only the task text, not the old `context`, so restate every shared rule (held-file list, comment and complexity rules, which checks are allowed) in the new `context`.
- Pin the replacement model on every task of the relaunch and record it in the session notebook; later dispatches that omit the pin fall back to the dead route.
- Workers stalled before their first edit leave nothing behind; confirm with the `find -mmin` check before assuming partial edits exist.

## Killed or finished agents that keep writing

- `write proc://<Name>/kill` can report "cancelled" while the agent still runs. Confirm with `read proc://`.
- A message to an idle or cancelled agent revives it ("was parked; revived"). Never message one unless you want it to work again.
- A worker that asked a question and then finished before the answer arrived is revived by the answer and does the approved step; that is usually what you want, but name the exact edit in the answer.
- A revived agent can drop scratch files into a directory that another worker now owns. When a worker reports a foreign file, check `read proc://` for an unexpected running agent, kill it, and tell the owner to delete the file.
- Never write to `agent://all`.

## A worker that delegates to nested agents

- A `task` worker given a large migration can spawn its own workers, and those can spawn more (three levels were seen). The nested agents do not inherit the worktree rule: they resolved relative paths against the main checkout and wrote there while the parent wrote in its worktree.
- Symptom: files change in the main checkout in alphabetical order while every agent you briefed reports worktree paths. `read proc://` lists the nested ids as `Parent.Child.Grandchild`.
- You cannot cancel a grandchild: `write proc://<Parent.Child>/kill` answers "was not spawned by you and cannot be cancelled". Killing the parent does not stop its children.
- To stop them: kill the parent, then send each surviving nested agent a direct message through `write agent://<Parent.Child>` that says to stop, make no further edits, list the files it edited, and end. They comply within a turn.
- Prevent it in the brief: "You are the only writer. Do not spawn subagents, do not use the task tool or a work pool. Every path you edit is absolute and starts with `<worktree>`." Put the same lines in every worker brief when a clean main checkout matters (for example while a sweep that rejects a dirty tree is running).
- Before restoring the main checkout, save the stray diff (`git diff --no-ext-diff --binary > <file>`); it is the nested agents' work and the replacement worker can reuse it.

## Shared tree with many writers

- A worker's "repo-wide build is broken" during a fan-out is usually a peer mid-edit. Tell it to retry later or to verify through a build overlay of `git show HEAD:<path>` copies. Never let it revert a peer's files.
- One edit-only worker with a half-written file in a widely imported package (for example an undefined symbol in the runner package) blocks the parent's checks and every peer's package tests. Send it a `?progress` note: "make the package compile at each step: add the missing declaration next, then continue". Put "keep the package compiling after every edit" in briefs for workers that add files to a core package.
- Workers sometimes run `git stash` to prove a failure is pre-existing. Forbid it in the brief; it hides other workers' edits.
- Run cross-package gates yourself only after every writer in the dependency chain has finished.

## New agents fail at start after omp was upgraded mid-session

- Symptom: every new dispatch fails within seconds with `Subagent worker wNN exited before ready` and `Failed to load pi_natives native addon ... omp was upgraded to <version> while this session was running`. Agents that were already running keep working.
- Only a restart of omp repairs it. A restart stops the live agents; work held only in an agent's context is lost, while commits and edits stay in the worktrees. Give the user that choice; do not restart on your own.
- Until the restart, a dispatch starts only when it reuses the worker slot of an agent that just ended. A dispatch that needs a new worker fails. So: dispatch exactly one queued item each time a lane ends, most important first. Do not retry in batches: each failure prints about 50 lines and wastes a turn.
- A pool push of 8 items started 3 and failed 5 this way; a later push of 1 or 2 items after a lane ended started. Keep a `pump(k)` helper that pops k items from an on-disk queue file, and call it once per delivered result.
- Resuming a stopped agent with `write agent://<Name>` still works (it reuses its own worker).
- Keep the queue on disk, not in memory: one file with, per queued item, the agent type, the brief path or full brief text, the worktree and the branch. Mark a worktree in the owner ledger as taken only after the agent shows a request count in `read proc://`; revert the row when the start fails.
- Do the small read-only items yourself (for example a review of a short commit range from prepared patch files) instead of waiting for a scout slot.
- Before messaging a lane that just reported, remember that the message revives it. If its worktree goes to a new lane, tell it in that same message to make no further edits and end.

## Workers that die on a provider rate limit

- Symptom: a pool item fails minutes into its work with `resource_exhausted: Reached free model rate limit` or `429 You've exceeded your subscription rate limits`. The worker's edits stay in its worktree; its findings are lost unless they are in `history://<agent>`.
- Re-dispatch the item in a new pool with a pinned approved model: `workpool(name=..., context=..., model='<exact approved id>')`. Tell the new worker that a previous worker stopped early and may have left partial edits or a scratch worktree (for example a `git bisect` in progress): start with `git status --short` and `git diff --no-ext-diff --stat`, keep sound work, clean the scratch checkout.
- A model pin is rejected for agents that carry `task.agentModelOverrides` (seen for `scout`): `Per-call model conflicts with task.agentModelOverrides for agent "scout"`. Omit `model` for those agents.
- Keep the original brief text in a kernel variable or a file when you push it; a brief written inline in `pool.push(...)` must be retyped for the re-dispatch, unless the new worker reads it from `history://<OldName>` as described above.
- Env facts that a failed worker discovered (for example a missing oracle path variable) go into the re-dispatch brief and, by message, to the workers still running.
