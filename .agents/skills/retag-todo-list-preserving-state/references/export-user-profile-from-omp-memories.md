---
name: export-user-profile-from-omp-memories
description: "Use when asked to summarize what is known about the user from past conversations (context import to another assistant). Reads ~/.omp/agent/memories, never the raw sessions archive."
---

# Export user profile from omp memories

## Source order

1. `~/.omp/agent/memories/` holds the distilled store. It is gitignored, so a default `glob` can miss it.
   - Per project dir: `memory_summary.md` (shortest), `MEMORY.md`, `learned.md`, `raw_memories.md`, `rollout_summaries/`.
   - Start with `--home-alpha-.omp-agent--`, `--home-alpha-.claude--`, `--home-alpha-odin--`. Then list the other dirs and read only the `memory_summary.md` files.
2. `~/.omp/agent/AGENTS.md` and global `git config user.name` give standing rules and identity. Label them as such; they are not stored memories.
3. `~/.omp/agent/sessions/` is raw transcript. It was 139 GB, with single JSONL files up to 494 MB. Do NOT scan it in `eval` (the 30 s kernel timeout hits). Do NOT read it whole. If a user quote is needed, run `rg`/`jaq` on one file, cap the matches, and write results to `/tmp` first.

## Shell traps

- Memory dir names start with `--`. Pass `--` before them, or prefix `./`, or use full paths. `wc`/`ls` read them as flags.
- In this harness `cd dir && cmd` can fail with `__zsh_like_cd`. Use the `cwd` argument instead.

## Honesty rules for the profile

- A session or project directory name is a path, not a record of what the user did. Do not turn it into a dated claim. If a project list is useful, mark it as inferred from folder names and give no activity claim.
- Session file names carry a start timestamp. That date is only the session start.
- Give `Date: not recorded` when no source states a date. Convert epoch stamps with `date -u -d @N`.
- Do not state education, residence, relationships, or job title unless a source says it. Write "not recorded".
- If an older memory conflicts with the current AGENTS.md (an earlier Linus identity block versus the current HARC role), say which is current and which is stale.

## Output contract (from the standard import prompt)

Five sections in order: Demographics, Interests & Preferences, Relationships, Dated Events/Projects/Plans, Instructions. No first or second person pronouns; say "the user". Quote verbatim where possible. Entry format: statement, then `Evidence:` with quote and `Date:`. End with the exact line `Imported from: Claude`. Output nothing before or after the sections.
