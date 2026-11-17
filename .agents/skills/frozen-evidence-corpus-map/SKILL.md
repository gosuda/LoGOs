---
name: frozen-evidence-corpus-map
description: Keep cited decompiled or dumped artifacts byte-frozen and put corpus readability into one sidecar navigation map with a verified link check.
---

# Frozen evidence corpus map

Use when a set of extracted or generated artifacts (decompiled sources, dumps, exported logs) is cited by path and line number from analysis documents, and someone asks to make the corpus "readable" or better organized.

## Rule

Artifacts cited by line number or by recorded path stay byte-frozen. No renames, no prepended headers, no in-place annotations. Provenance, naming conventions, and navigation live in one sidecar map document.

## Why each tempting edit fails

- Renaming files breaks every recorded path in run logs and evidence ledgers; logs are immutable history and must keep pointing at real files.
- Prepending a banner or header shifts every line number below it, silently breaking every line-level citation in the documents.
- Editing in place destroys the correspondence between cited offsets and content.

## Procedure

1. Write one map file at a semantic path next to the corpus (for example `analysis/codebase-map.md`). Give it: what each tree contains and its naming convention, a join example from an identifier to a file (ledger or index lookup) with real command output, a symbol-search example, status or format vocabulary, reading conventions for generated names (`FUN_<offset>`, mangled symbols, namespace tokens), and one table per artifact family with path columns for source and analysis document.
2. State the freeze rule in the map itself so the next reader does not "improve" the files.
3. Verify with a link check: every path column in every table resolves on disk. Record the row count and bad-path count.
4. Prove the check has teeth with a negative control: run the same check on a copy with one path deliberately broken and confirm it reports the break; then discard the copy.
5. Record the check, its output, and the freeze status (`git status` clean under the corpus trees) in the project's citation audit or equivalent evidence log.

## Limits

Do not use this to decide whether artifacts deserve names; use it to decide where readability lives when citations depend on bytes staying put. If no document cites line numbers or recorded paths, renaming may be fine and this skill does not apply.
