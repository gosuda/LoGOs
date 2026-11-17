---
name: recover-scratch-from-session-transcript
description: "Recover deleted /tmp scratch files (scripts, evidence ledgers, drafts) by extracting exact write/edit bytes from the omp session transcript JSONL when an external cleanup wiped them."
---

# Recover deleted scratch artifacts from the session transcript

Use when an external cleanup (another agent session, tmp cleaner) deleted `/tmp` scratch files that this session created: gate scripts, evidence ledgers, drafted docs, review reports.

## Procedure

1. Find the transcript. It is the live-session JSONL, appended as you work:
   `grep -rl '<lost-filename>' ~/.omp/agent/sessions/<project-dir>/*.jsonl`
   Nested `<session-id>/__advisor.*.jsonl` files hold advisor copies; the main `<timestamp>_<id>.jsonl` holds tool calls.

2. Parse the schema, not `tool_use`. Content blocks use `type: "toolCall"` with `name` and `arguments` (not `input`). Results are records with `message.role == "toolResult"` and `content[].text`. Filter:
   - `write` calls: `arguments.content` holds full file bytes.
   - `edit` calls: `arguments.input` holds PUT/CUT ops (`PUT N.=M:` + `+` lines, `PUT >N:` insert) against `[path#tag]` anchors.
   - `bash` calls: `arguments.command` holds heredocs that may have created the file.

3. Prefer result echoes over simulation. The edit tool's toolResult prints the true post-edit region with line numbers. Reconstruct the final state from those echoes; mechanically replaying PUT ranges against your own line-count model diverges (insertions shift spans, and a mid-series edit can replace a different span than its numbers suggest).

4. Validate: `bash -n` the recovered script; grep the recovered text for the strings the result echoes showed. Then write it to repo disk (`.outline/scratch/`), never back to `/tmp`.

5. Evidence written only under `/tmp` is lost on cleanup and a recreated file starts empty: rows captured in conversation are not durable. After any loss, re-run the checks that produced the lost rows and keep the ledger on repo disk.

## Guards

- Do not treat a transcript `write` you recognize as your own current-turn output as historical source; check the path and the line index (line numbers only grow; your own recent calls sit at the tail).
- Never re-create a gate or evidence script from memory when the transcript holds the bytes; a from-memory rewrite is unverified replacement, not evidence.
