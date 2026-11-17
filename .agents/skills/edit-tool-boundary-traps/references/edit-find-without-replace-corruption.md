---
name: edit-find-without-replace-corruption
description: "Recover when the edit tool corrupts a file by applying a Find block without its Replace (duplicated lines, missing braces); use python exact-replacement instead of retrying the edit."
---

# Symptom

The edit tool accepts a payload whose operation has `*** Find` but no `*** Replace`, then reports `operation 1 stated desired text without markers; the closest matching block was replaced with it` — it duplicates the anchor block in place. Result: duplicated lines, missing closing braces, or a chain starting with a stray method call. The same misfire happens repeatedly under long sessions; the tool's rejections also invite Find-only retries that apply nothing.

# Procedure

1. Treat any edit-tool output line containing `stated desired text without markers` as corruption: stop editing that file immediately.
2. Read the damaged region (`read` with a line range) to see the exact damage. Never edit blind after a misfire.
3. Repair with ONE of:
   - A complete `*** Edit File` with BOTH `*** Find` (the damaged text verbatim, braces included) and `*** Replace` (the corrected text). If the region is more than ~15 lines or brace-heavy, prefer the script.
   - A python heredoc through bash: read the file, `assert text.count(anchor) == 1`, `text.replace(anchor, new, 1)`, write back, print a confirmation. Use this for insertions and for any second failure — never retry the same malformed edit shape.
4. Verify before anything else: `cargo check`/`cargo fmt --check` (Rust) or the language's parser, then the targeted test.
5. Only after the file parses and formats, continue the interrupted work (commit, next edit).

# Rules

- Never resolve a corruption by running `cargo fmt` first; fmt cannot fix missing braces.
- An insertion always needs `Find` + `Insert After`/`Replace` paired; there is no Find-only insertion.
- After two failures on the same file, all further changes to that file go through python heredocs with count assertions.
