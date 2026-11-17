---
name: ste-rewrite-large-normative-doc
description: 'Use when enforcing ASD-STE100 or a similar controlled-language pass on a large normative document (spec, RFC-style file) too big for one careful rewrite: purge redundant prose first, fan out section-scoped workers writing disjoint range files, assemble with verbatim regions, and gate on mechanical invariants instead of re-reading.'
---

# STE rewrite of a large normative document

Pipeline proven on a 3311-line protocol spec (IVTP-IVSP.md). Order matters: purge before rewriting so workers never polish text that gets cut.

## Sequence

1. Purge first. Run the redundancy/jargon/outdated sweep before any rewrite. Cross-section restatements in a spec with independently-implementable sections (e.g. a standalone IVTP spec vs a standalone IVSP spec) are intentional, not redundancy, so exempt them. Findings needing repo-external evidence are report-only (MEDIUM), never edited.

2. Mode choice. For normative prose, use rewrite mode: enforce structural rules (sentence length, no semicolons, active voice where actor known, no ellipsis, noun clusters ≤3), flag lexical departures without enforcing. Domain terms (epoch, tombstone, quarantine, ratchet, fence, pin, lease) are load-bearing vocabulary: renaming them drifts normative meaning.

3. Pin section boundaries by grep on `^## ` headings before dispatching; never hand workers approximate ranges.

4. Fan out workers on disjoint line ranges, each writing `.ste/<name>.md` containing exactly its range. Worker contract:
   - Rewrite prose paragraphs only; copy headings, anchors, tables, code fences, blank lines, `---`, JSON, hex, formulas byte-identical.
   - Sentences ≤25 words (≤20 for procedures); split at clause boundaries, never drop a clause.
   - No prose semicolons; split at the semicolon.
   - Keep modality exactly: may/must/cannot/never carry normative force; a split may repeat a modal but never removes or weakens one.
   - Preserve one-line-per-paragraph structure (same line count in/out).
   - Never change numbers, bounds, identifiers, TLV names, error codes, section refs, [Rn] citations, backtick tokens, UPPERCASE state names.
   - Regions that are all tables (e.g. EFSM transition tables) get no worker; copy them verbatim at assembly.

5. Assemble by concatenating worker outputs plus verbatim regions in order; verify total line count equals the original before installing.

6. Mechanical gates (all must pass before install):
   - `diff <(grep -nE '^(#|<a id=|\||```|---|\s*$)' old) <(... new)` → identical (non-prose byte-identity).
   - Multiset equality for backtick tokens, `[Rn]` citations, section refs: `grep -oE ... | sort | uniq -c` diffed.
   - Numeric literals: counts may only increase (splits restate small bounds); any decrease is a dropped bound, so investigate.
   - Normative modals (`must`, `must not`, `cannot`, `never`, `may`, `may not`, `should`): counts may only increase; a decrease means a weakened claim.
   - Sentence-length scan with a Python splitter on `(?<=[.!?])\s+(?=[A-Z0-9...])`; expect false positives where a sentence starts with a lowercase identifier; fix by giving it an explicit subject ("The transmission_sequence field differs..."), which also fixes the ellipsis.
   - Wire enumerations ("Reasons are 0 loss, 1 queue delay, ...") that exceed 25 words: split the list across two sentences preserving every code.

7. Cleanup: delete the `.ste/` scratch dir; commit with a message stating which rules were enforced and which invariants were verified.

## Traps

- `git -c diff.external=` (empty) does not disable a configured `difft` external diff; use `git show HEAD:file > /tmp/before` for pre-change comparison, or `difft` directly for review.
- A grep for `file.ext` references inside a spec hits URLs (`noise.html`, `wireguard.com`); check matches before classifying as outdated.
- Workers may self-report verification; still run the mechanical gates on the assembled file, because worker claims are unverified until then.
