---
name: retag-todo-list-preserving-state
description: "Use when the task is one of the Session, handoff, and recall procedures: Procedure captures or recovers session state, handoffs, profiles, todos, or artifact paths. Read the matching references/<slug>.md for the situation detail."
---

# Retag a todo list without losing completion state

## Trap
`todo op:init` with a rewritten list replaces the whole list. Every task comes back `pending`, including tasks that were `done`. The phase pointer resets to the first task.

## Procedure
1. `todo op:view` first. Write down the exact text of every `[X]` task and the one `in_progress` task.
2. Check that tags are valid before you rewrite. A valid tag is a short name from the spine table: load `skill://spine` and read the table, never a remembered list. Names outside the table, such as Ive or Maeda, are invalid and must be replaced.
3. Move a tag embedded mid-text, such as `(REQ-X, anchor Hoare)`, to one closing `[Anchor]` tag.
4. Run `init` once with the full retagged list.
5. Mark the formerly done tasks `done` again. Use the NEW tagged text as the task key. Do this in list order, because the in-progress pointer moves to the earliest open task after each `done`.
6. Batch each `done` call with other real work in the same turn. Do not spend turns that contain only todo calls.

## Project instruction files (ground-project-spine)
- Tags use the full Influence name, for example `[Tony Hoare]` or `[Dieter Rams]`. Todo tags use the short name.
- Find the files with `git ls-files -- '*AGENTS.md' '*CLAUDE.md'`.
- If the file has uncommitted user edits, tag the working copy and leave it uncommitted.

## Absorbed situations

- skill://retag-todo-list-preserving-state/references/export-user-profile-from-omp-memories.md (references/export-user-profile-from-omp-memories.md): Use when asked to summarize what is known about the user from past conversations (context import to another assistant). Reads ~/.omp/agent/memories, never the r
