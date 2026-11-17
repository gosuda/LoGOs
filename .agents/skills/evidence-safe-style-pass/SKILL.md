---
name: evidence-safe-style-pass
description: "Run a style or humanization pass over evidence-bearing documents with a token-multiset drift gate so no fact, command, or citation changes."
---

# Evidence-safe style pass

Use when humanizing or restyling prose in a repository where documents carry load-bearing evidence: cited commands, numbers, symbols, addresses, and audit tables. The goal is voice change with zero factual drift.

## Freeze first

Name the byte-frozen surfaces before any edit: decompiled or generated code, ledgers and TSV/JSONL data, code fences inside documents, quoted strings, table rows that record evidence, and any file cited by line number elsewhere. A file cited by line number cannot gain a header banner; annotations go in a sidecar map instead.

## Worker contract

When the corpus is large, fan workers over disjoint file slices. Each worker gets, in the task text:

- The style catalog (role verbs to copulas, no formulaic -ing clauses, plain words, active voice with named actors, cut filler and qualifiers, no AI vocabulary).
- The register per file group (plain language, or a stricter controlled register with its sentence bound).
- Hard rules: headings, section order, table layout, list labels, code blocks, quoted evidence, and RFC 2119 keywords stay verbatim; in table-heavy evidence files, table cell text stays verbatim and only prose outside tables changes.
- Per-file procedure: read end to end, inventory load-bearing claims per section, edit, then confirm every claim survived and no numeric, hex, or underscore token changed in the touched hunks.

## Parent drift gate

After the pool drains, run the gate yourself on the full diff. Do not trust worker self-reports.

1. Get a plain diff. If the repo configures an external diff driver, add `--no-pager diff --no-ext-diff -U0`; otherwise scripts and greps see side-by-side output or nothing.
2. Token multiset check: extract tokens (`0x[0-9a-fA-F]+`, digit runs, `_`-containing identifiers) from removed and added lines outside code fences, and diff the multisets.
3. Judge every lost token: a duplicate mention whose value survives once on the added side is acceptable compression; a token that vanishes means a dropped fact. Restore the claim, not the old wording.
4. Eyeball every changed line that contains an obligation keyword (MUST, SHALL, SHOULD, MAY): the keyword must survive on both sides, and a split sentence must not turn an alternative under one obligation into an optional extra clause.
5. Confirm zero code-fence lines in the diff, structural checks (headings, section lists) unchanged, citation-path sweep still resolves, and the sentence bound holds for controlled-register files.

## Commit

One concern, one commit, message naming the pass and the drift-gate result.
