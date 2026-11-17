---
name: comment-removal-lost-code-scan
description: "Use after any bulk comment-removal pass (own or delegated) to catch statements deleted together with their trailing comments, before trusting green tests."
---

# Comment-removal lost-code scan

A bulk comment sweep deletes whole lines. A line that holds code plus a trailing comment (`stmt // why`) is often removed entirely. In tests this silently weakens the test and the suite stays green, so a passing run proves nothing.

## When

Run after every comment-removal change lands, per slice and again on the final tree. Worker reports that say "code-preserving" are not evidence.

## Scan

1. Take the diff with zero context and no external diff driver. A configured `difft` makes `git diff` output unparseable (no `+`/`-` prefixes), so always pass `--no-ext-diff --no-color`:
   `git --no-pager diff --no-ext-diff --no-color -U0 <base> <head> -- <paths>`
2. Per hunk, collect removed lines and added lines.
3. For each removed line matching `^(.*\S)\s*(//|/\*).*$`, take the code part before the comment. Skip it when the code part is empty, starts with a comment marker, or has an odd count of `"`, `` ` `` or `'` (the `//` is inside a literal).
4. Flag the line when the stripped code part is not among the added lines of the same hunk.
5. Read every hit. Expected false positives: JSX `{/* ... */}` lines, Markdown quote lines, and lines whose code was deliberately rewritten in the same hunk.

## Second pass for tests

List every removed non-comment line in test files whose stripped code does not reappear in the hunk's added lines. Read them all. Legitimate removals are setup folded into a helper, a test deleted with recorded proof, and formatter realignment. Anything else is a lost statement.

## Repair

Restore the statement without the comment, run the narrowest test, and commit the restore on its own. Then rerun the scan and quote its output; do not claim a clean scan without rerunning it after the fix.

## Prevention in worker briefs

Tell comment-removal workers: a trailing comment is removed by editing the line, never by deleting it; finish with a diff audit that every changed non-blank, non-comment line is intended.
