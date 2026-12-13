---
name: scan-comment-removal-for-lost-code
description: "Use after a bulk comment-removal pass (by the lead agent or subagents) to catch statements deleted together with their trailing comment, before trusting green tests."
---

# Scan comment removal for lost code

A comment sweep that deletes "comment lines" often deletes a whole line that held code plus a trailing comment (`x = !x // reason`). The suite can stay green, because the lost statement was the fault a test injected or a guard nothing exercises.

## When

After any bulk comment removal lands, per slice and again on the combined diff. Do it before the final gate and before accepting a worker's "no behavior change" claim.

## Procedure

1. Take the diff with the external diff tool off, or the output is not a unified diff and every parser silently finds nothing:
   `git --no-pager diff --no-ext-diff --no-color -U0 <base> <head> -- <paths>`
   (`git show` does not use the external tool; `git diff` does when `diff.external` is set.)
2. Per hunk, collect removed lines and added lines.
3. Flag each removed line that matches `^(code)\s*(//|/\*).*$` where `code` is non-empty, does not itself start with a comment marker, and has balanced quotes (skip lines where `//` sits inside a string or URL).
4. A flagged line is a hit when its `code` part does not appear among the hunk's added lines.
5. Read every hit. Expected false positives: JSX `{/* label */}` lines, Markdown.
6. Restore the statement without the comment, run the narrowest test, and commit the restore as its own fix.

## Notes

- A restored test line that passes both with and without the statement means the test never detected that fault; say so instead of calling it proven.
- Tell comment-removal workers up front: a trailing comment is removed from the line, the line is never deleted.
