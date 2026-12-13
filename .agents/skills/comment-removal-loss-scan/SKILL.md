---
name: comment-removal-loss-scan
description: "Use after any bulk comment removal or comment-to-doc relocation (by the lead agent or subagents) to prove no code statement, test assertion, or reference token was lost with a comment."
---

# Comment removal loss scan

Bulk comment removal loses code. An edit that deletes a trailing comment often deletes the whole line. In one campaign this removed three test statements that landed (a tamper line, two repeated calls) and at least six more that workers caught themselves. Each loss weakened a test while the suite stayed green. Run these checks before you accept a comment-removal diff.

## Trap first: external diff

If `git diff` output has no `+`/`-` lines, an external diff tool (for example difftastic) is configured. Always pass `--no-ext-diff --no-color` to `git diff`. `git show` is not affected.

## Scan 1: code lost with a trailing comment

Diff with `-U0` from the pre-removal commit. Per hunk, collect removed and added lines. For each removed line of the form `<code> // comment` or `<code> /* comment`:

1. Take the code part, trimmed. Skip it when it is empty, starts with a comment marker, or has an odd number of quotes or backticks (the `//` is inside a string).
2. Flag the line when the code part does not appear among the hunk's added lines.

Expected false positives: JSX `{/* label */}` lines, Markdown blockquote lines, and lines you replaced on purpose (for example a literal replaced by a named constant). Every other hit is a lost statement: restore the code without the comment and rerun the scan. Quote the scan output in the report.

## Scan 2: non-comment removals in test files

Same `-U0` diff, test files only. Strip trailing comments from both sides, then list removed lines whose code does not reappear in the hunk's added lines. Read every hit. Legitimate hits are setup folded into a helper, a deliberately deleted test, and gofmt realignment.

## Scan 3: test inventory

Compare sorted test names before and after (`git grep -h -oE '^func Test[A-Za-z0-9_]+' <rev> -- '*.go'`, then `comm`). Every missing name needs a recorded deletion proof.

## Scan 4: reference tokens in relocated rationale

When removed rationale is rewritten into a document, a writer drops or alters identifiers. Extract from the verbatim input every `#<digits>`, `RFC <digits>`, `EIP-<digits>`, URL, duration, code point, and similar identifier, and check each one appears in the document after whitespace and case normalization. In one run a writer dropped six issue numbers and changed two characters of a commit hash inside a URL. Put this check in the writer's brief and rerun it yourself.

## Scan 5: directives

Count tool directives (`//go:`, `//nolint`, `// +build`, `eslint-disable`, `@ts-expect-error`, `@ts-ignore`, `/// <reference`, `svelte-ignore`) at both revisions. The counts must match.

## Brief for subagents that remove comments

- Inventory with a lexer or parser, never a regex.
- After each file, audit that every changed non-blank line is a comment removal or an intended code change.
- A trailing comment is removed by editing the line, not by deleting it.
- A returned-values comment on a function with several same-typed results moves into named results, not into nothing.
