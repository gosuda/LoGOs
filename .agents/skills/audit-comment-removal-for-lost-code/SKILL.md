---
name: audit-comment-removal-for-lost-code
description: "Use after any bulk comment-removal or no-comments pass (yours or a subagent's) to find statements deleted together with their trailing comment and reference tokens dropped when rationale moves to docs."
---

# Audit a comment-removal pass for lost code

A comment-removal pass deletes whole lines. A line that holds code plus a trailing comment (`x = !x // why`) often goes with it. The build stays green and the tests stay green, because the lost line is usually a test statement that made the test attack something. Workers report "comment-only diff" and are wrong often enough to check every time.

## When to run

- After every slice or subagent that removed comments, before you accept it.
- Again on the whole range after the last slice lands.

## Step 1: read the diff without the external diff tool

`git diff` may route through an external tool (difftastic) and print no `+`/`-` lines. Parsers then see zero hunks and report "clean".

```
git --no-pager diff --no-ext-diff --no-color -U0 <base> <head> -- <paths>
```

`git show` does not use the external tool; `git diff` does.

## Step 2: scan for code lost with a trailing comment

For each `-U0` hunk, collect removed lines and added lines. A removed line is a suspect when:

1. It matches `^(.*\S)\s*(//|/\*).*$` and the code part is not itself a comment and has balanced quotes.
2. The code part does not appear in any added line of the same hunk.

Print `path | removed line` for each suspect. Expected false positives: JSX `{/* label */}` lines, Markdown quote lines, and lines you replaced on purpose (for example a literal swapped for a named constant). Read every other hit in context with `-U8`.

## Step 3: list every non-comment line removed from test files

Same `-U0` walk, restricted to `*_test.go`, `*.test.ts(x)`. Strip trailing comments from both sides, then report removed code lines that have no match among the hunk's added lines. What should remain: setup folded into a helper, deliberately deleted tests, gofmt realignment. Anything else is a weakened test.

## Step 4: restore, then re-run the scan

Restore the statement without its comment. Run the one test. Re-run the scan and quote its output; do not claim "clean" from memory.

## Step 5: check rationale that moved to a document

When removed reasons are filed in a doc by a writer, extract every reference token from the input and confirm each appears in the doc:

```
RFC ?\d+ | EIP-?\d+ | #\d+ | https?://\S+ | \d+ ?(ms|s|minutes|bytes|...) | U\+[0-9A-F]{4}
```

Compare with whitespace removed and lowercased. Observed failure modes: issue numbers silently dropped, and a commit hash inside a URL altered by two characters. Tell the writer to run this check itself, then run it yourself anyway.

## Brief text that prevents most of it

- "A regex only finds candidates; a lexer decides deletions."
- "A line with code and a trailing comment keeps its code."
- "After the pass, diff each file with comments stripped on both sides; the result must be empty apart from the listed restructures."

## Evidence from one run

Eleven slices, about 3,600 Go comment tokens removed: three test statements lost and shipped by workers (one tamper line, two repeated calls), six more caught by the workers' own audits, seven reference tokens dropped or corrupted in the destination document.
