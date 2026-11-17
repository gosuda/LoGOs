---
name: mine-omp-session-logs-for-command-usage
description: Measure how the user invokes a harness command (for example orchestrate) from omp session logs and memories without reading 139 GB of JSONL.
---

# Mine omp session logs for command usage

Use when the user asks how they use a slash or keyword command, or asks for a profile built from past sessions. Do not use it for ordinary history recall.

## Sources, in order

1. `~/.omp/agent/memories/` (gitignored, so default globs miss it). Per project dir: `MEMORY.md`, `memory_summary.md`, `learned.md`, `raw_memories.md`, `rollout_summaries/`. Dir names start with `--`; use plain relative paths in `read`. Lines are long and truncate at 768 chars; use `:raw:N-N` or `grep` with a regex.
2. `~/.omp/agent/sessions/-<cwd>/<timestamp>_<id>.jsonl`. Top level only. The `<id>/` subdirs hold advisor and subagent logs (up to ~400 MB each); skip them unless asked.
3. The user's rules file (AGENTS.md) is a rules file, not a memory or a conversation. Label it as such.

## Hazards (all observed)

- `sessions/` is about 139 GB; single files reach 495 MB, one JSON object per line.
- `eval` (python) dies at 30 s on these files. Use `bash` with `timeout 250` and `rg -l -F`, then `jaq` with `.[0:N]` slices.
- A whole-file `read` truncates each line and fills context.
- `cd` can fail in this shell. Use paths, not `cd`.

## Line shapes

- `type` is one of `session` (carries `cwd`), `message`, `custom_message`, `model_change`.
- User turn: `type=="message"` and `.message.role=="user"`. `.message.content` is a string or an array of `{type:"text",text}`.
- Command invocation: `custom_message` with `customType=="orchestrate-notice"` (other commands follow the same pattern; inspect one line with `jaq -c '{type,timestamp,customType}'` first). The typed text is a separate user message near the notice. Pairing by a time window can miss it, so an empty cell means "not paired", not "no text".

## Method

1. Read memories first and pin which meaning the keyword has (routing doctrine, subagent fan-out, or an unrelated Rust package). Keep them in separate sections.
2. Fan out read-only scouts by directory slice (omp home, claude tree, odin, projects A, projects B, memories). Give each a result cap and the line-shape facts above.
3. A scout whose result lands as an async marker with no content: `read agent://<id>` for the body.
4. Report counts per slice with the slice name and counting rule. Do not add counts from scouts that used different filters.
5. Quote verbatim. Mark any condensed memory wording as condensed.
6. Dates: confirm commit dates with `git show -s --format='%h %ad' --date=short <sha>`. A date in a memory about a failure is not the commit date.

## Output

Answer only what was asked. If the user asks about one command, do not re-emit the full profile. If the user names a file path inside the harness repo, write it there, leave it unstaged, and say it is untracked (`git add -A` is a standing hazard in `~/.omp/agent`).
