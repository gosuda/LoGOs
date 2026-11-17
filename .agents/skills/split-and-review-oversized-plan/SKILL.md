---
name: split-and-review-oversized-plan
description: Use when a plan markdown is too large to read or review in one context (over ~300 KB) and must be split into section files and reviewed by parallel subagents without losing content.
---

# Split and review an oversized plan

## Split losslessly
1. Map headings with a fence-aware scan (track ``` and ~~~ fences, including indented ones). Headings inside fences are not sections.
2. Keep one index file at the original path: title, context, rules, order of work, critical files, verification, assumptions, plus a `Plan files` table that maps each new file to the section names it holds. Keep section names unchanged so references by name still resolve.
3. Write each large `###` section to its own semantic file (`workstreams/<name>.md`), promoted by the needed heading levels. Move each workstream's trailing "Outside checks" section into its file.
4. Look for duplicated trailing sections, such as a second copy before an appended ledger block. Diff them and keep the one with qualified step names. Move a ledger block to its own file.
5. Prove the split is lossless: build a multiset of the non-blank lines of the original (normalize heading levels) and compare it with the multiset over all new files. Only the new index table lines may be extra, and only the dropped duplicate may be missing.
6. Copy the original to scratch before you overwrite it.

## Review in shards
- Give each subagent one to four files, about 150 to 220 KB at most. Require a full read with line counts, a state map per step (done/uncommitted/open/blocked with sha or path), in-place edits limited to its own files, and a structured return (read, register per phase, tasks, state, evidence, edits).
- Pin an explicit approved model for each shard. A default model can hit a shared rate limit and fail every shard together.
- Put host limits in the brief: when `/tmp` is out of inodes, set `TMPDIR=/run/user/<uid>/...` for git. Use `git diff --no-ext-diff --no-color` when an external diff tool is configured.
- Settle open questions from shards yourself when the fork is reversible and local. Write "settled by the review on its recommended default", never "settled by the owner". Batch only the forks that rewrite an owner-written requirement into one form.
- After a worker uses `write` on a whole file, recheck that file's line multiset against the pre-review copy.
- If a worker's final message lacks the structured result, ask it to resend inline before you consolidate.

## Ledger
- Use the existing ledger's phase-name convention (for example `Engineering`, not `ENG`) for appended lines. Continue the ids from the highest number per prefix. Append with the edit tool, then check that the count and the ids are unique.
