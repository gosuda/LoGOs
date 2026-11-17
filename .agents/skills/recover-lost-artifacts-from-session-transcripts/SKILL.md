---
name: recover-lost-artifacts-from-session-transcripts
description: Recover exact bytes of agent-written files lost from volatile storage (/tmp cleanup) by extracting write/edit tool calls from ~/.omp/agent/sessions transcripts.
---

# Recover lost scratch artifacts from session transcripts

Use when a file under `/tmp` (or any volatile path) written by this agent is deleted and no git copy exists: gate scripts, evidence ledgers, drafted messages, review reports. Session transcripts are append-only and durable; every `write` and `edit` call's exact bytes are in them.

## Procedure

1. Find the transcript: `grep -rl '<unique-filename>' ~/.omp/agent/sessions/`. The main file is `<stamp>_<id>.jsonl` beside per-advisor files in a directory of the same name.
2. Parse records, not grep lines. Blocks live at `rec['message']['content']` entries with `type == 'toolCall'` and the payload under `arguments` (keys: `path`, `content` for write; `input` for edit). Tool results are records whose `message.role == 'toolResult'` with `content[].text`. Older schemas use `tool_use`/`input`; probe keys before filtering.
3. For a lost file: take the LAST write whose `arguments.path` ends with the filename. For a file later edited: replay each edit's `input` (PUT N.=M replaces range with `+` lines; PUT >N inserts; CUT deletes) in order. When your own line-number simulation disagrees, trust the edit tool's own result echoes (they show true line numbers and syntax warnings) over arithmetic.
4. Write the recovered bytes to repo disk (`.outline/scratch/`) with the write tool, `bash -n` any script, and diff against any surviving copy.
5. Re-home the artifact: keep it on repo disk and reference the new path; do not restore volatile-path storage.

## Hazards

- A transcript also contains the CURRENT session's calls; filter by the original path prefix (e.g. `/tmp/bamts-targets/...`) to exclude your own recovery writes.
- `write` calls include the file content verbatim; `edit` calls do not. A file only ever edited needs the base write plus all edits.
- Verify recovered scripts by running them in a scratch context before treating evidence produced with them as valid; state the recovery in any evidence ledger.
