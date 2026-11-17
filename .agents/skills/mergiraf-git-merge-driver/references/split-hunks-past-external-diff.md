---
name: split-hunks-past-external-diff
description: "Split one file's mixed mechanisms into separate commits when diff.external (difftastic) hides real hunks; regenerate with --no-ext-diff and stage per-mechanism patches."
---

# Split mixed hunks in one file past an external diff driver

Use when several mechanisms landed in one file and must become one commit per concern, but `git diff` output is mangled because `diff.external` (e.g. difftastic) replaces real hunks with its own rendering (no `@@` headers, custom `file --- 1/6 --- Lang` blocks).

## Procedure

1. Emit a real unified diff, bypassing the driver and any pager:
   `git --no-pager diff --no-ext-diff -U1 -- <file> > /tmp/f.diff`
   `-U1` shrinks context so adjacent mechanisms separate into distinct hunks.
2. List hunk boundaries: `grep -n '^@@' /tmp/f.diff`. Header is lines 1-4 (`diff --git`, `index`, `---`, `+++`).
3. Classify each hunk to its mechanism by reading it. If two mechanisms share one hunk even at `-U1`, split interactively (`git add -p`, answer `s`) or rewrite the region instead.
4. Build per-mechanism patches by line range:
   `sed -n '1,4p;<hunk-ranges>;' /tmp/f.diff > /tmp/m1.patch`
5. Stage mechanism 1: `git apply --cached --unidiff-zero /tmp/m1.patch`, then add whole files that belong only to that mechanism, verify with `git --no-pager diff --cached --stat`, and commit.
6. Stage the remainder (`git add <file>`) and commit as the next mechanism.

## Guards

- Verify each staged set with `git diff --cached --name-only` before committing; concurrent agents may have touched sibling files — stage only this mechanism's paths.
- If `git apply --cached` fails on line offsets, regenerate the diff and re-extract; never hand-edit hunk headers.
- Run the batch verifier before committing the second mechanism; the first commit's tests must pass on the tree that contains only it.
