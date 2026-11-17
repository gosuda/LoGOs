---
name: shard-read-only-scout-audits
description: "Use when fanning out read-only scout subagents to audit or review many files or a commit range: scouts have no git or shell and return partial coverage unless shards are small and facts are prepared."
---

# Shard read-only scout audits

Read-only `scout` subagents have no shell and no git. A scout given a commit range or about 40 files reads 4 to 14 of them and reports the rest as unread. Plan for both limits before dispatch.

## Prepare facts on disk first

Scouts cannot run `git log`, `git diff` or `git show`. Before dispatch, the parent writes a facts folder that scouts read as plain files:

- `<range>-log.txt`: `git log --reverse --format='%h %s' <range>` for each range.
- `<range>-stat.txt` and `<range>-names.txt`: `git diff -M --stat` and `--name-status`.
- `fixes/<hash>.patch`: `git show` of each commit under review.
- A base tree: a second clone checked out at the base commit, so "did this range change it" is a file comparison between two trees.

Name the facts folder, the base tree and the tip tree by absolute path in the task context. Do not generate per-path diffs with path filters across renames inside a short eval cell: it is slow and times out. Write shard lists only.

## Shard by added lines, small

- Compute in-scope files with `git diff -M --numstat <base> <tip>`; keep files with added lines > 0; drop pure renames.
- Shard so each scout gets at most about 7 files or about 900 added lines. One file above that size gets a scout to itself. Many tiny files (under 20 added lines each) can share a shard of about 24.
- Write each shard as `added-lines<TAB>path` in a file; the task names that file.

## Force a coverage count

Put this in every brief:

- "You must cover every file in your shard. Start the return with `files in shard: N, files audited: N`."
- "List unread paths. An unfinished shard is reported as unfinished, never summarised as clean."
- Scope rule: only code the range added or changed; unchanged-from-base is out of scope.
- Each finding: file, symbol, quoted line, `verified by reading` or `suspected`; for `unused` claims, the grep and its hit count.

## Accept or re-shard

- Save every scout report to disk as it returns (`agent://<name>:raw` to a file); results expire.
- Compare `files audited` with the shard size. Do not accept a partial shard. Collect unread and partly read paths from all partial reports and re-shard them smaller in one new batch.
- Check a headline finding yourself before acting on it. Scouts overstate: a test flagged as pinning "non-Core bytes" pinned the correct value in the repo's own encoding.

## Turn findings into fixes

- Give each fix worker the report file path and a file-ownership list; tell it to confirm each row by reading and to skip `suspected` rows it cannot confirm.
- Keep files with in-flight edits out of new fix workers' ownership; ask for the exact edit as text instead.
- Fix workers edit only. Builds and red/green proof run later, serialized by the parent.
