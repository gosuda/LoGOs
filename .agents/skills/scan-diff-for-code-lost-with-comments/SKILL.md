---
name: scan-diff-for-code-lost-with-comments
description: "Use after any bulk comment removal or comment-stripping pass (by the lead agent or subagents) to detect code statements deleted together with a trailing or adjacent comment, before trusting green tests."
---

# Scan a diff for code lost with comments

Comment removal deletes whole lines. When a comment shares a line with code (`stmt // why`), or sits inside an edit range with code, the statement goes with it. Tests usually stay green, because the lost line is often a test's tamper or attack step, so the test is silently weakened. Run this scan on every comment-removal diff. Never accept a worker's "comment-only" claim without it.

## Preconditions

- A base commit before the removal and the current tree.
- Plain unified diff. Many setups route `git diff` through an external tool (difftastic). Always pass `--no-ext-diff --no-color`, or line-prefix parsing finds nothing and the scan passes falsely. `git show` output is not affected.

## Procedure

1. Get a zero-context diff: `git --no-pager diff --no-ext-diff --no-color -U0 <base> HEAD -- <paths>`.
2. Per hunk, collect removed lines and added lines.
3. For each removed line that has code followed by `//` or `/*`: take the code part (text before the comment marker, trimmed). Skip it when the code part is empty, starts with a comment marker, or has an odd count of quote characters (the marker is inside a string).
4. Flag the line when its code part appears in no added line of the same hunk.
5. Second pass for comments that shared an edit range with code: list every removed non-comment line in test files whose code does not reappear in the hunk's added lines, and read that list. Expect only renames, setup folded into helpers, deliberately deleted tests, and formatter realignment.
6. Expected false positives: JSX `{/* label */}` lines, Markdown lines, and lines you replaced on purpose (for example a literal replaced by a named constant). Name each one; do not filter by pattern without reading.
7. Restore each real loss without its comment, run the narrowest test, and commit the restore as its own change.
8. Rerun the scan after every later merge, and quote the final output in the report.

## What it does not prove

- A restored tamper line makes the test attack again; it does not prove the test detects the fault. Mutation-probe it if that matters.
- A statement deleted with a comment on a separate line and re-added elsewhere in the same hunk is not flagged. The second pass covers tests only; production hunks need a line review of non-comment changes.

## Brief for subagents that remove comments

Tell them: inventory with a lexer, never delete a line that holds code, split `stmt // comment` into `stmt`, and run this scan on their own diff before reporting.
