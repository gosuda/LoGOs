---
name: deslop-large-doc-scout-pass
description: 'Use when deslopping a large document (1000+ lines) too big for one careful read: fan out section-scoped padding scouts, apply anchored per-line edits, and run a numeric second pass.'
---

# Deslop a large document via section scouts

For a padded prose document too large to hold in one context (1000+ lines), do not attempt a monolithic rewrite. Run this pipeline instead.

## 1. Scout fan-out

Dispatch one read-only `scout` subagent per contiguous section range (split on top-level headings). Each scout returns only genuine padding candidates: `{section, lines, current text, why padding, proposed replacement or DELETE, claims that must survive, confidence}`.

Padding = needless qualifier, fused multi-idea sentence, enumeration better as rule+list, nearby restatement, litigation history where the rule alone suffices. Not padding: wire formats, tables, numeric bounds, MUST/MUST NOT rules, unique examples, standalone-section restatements, fixtures.

## 2. Adjudicate candidates

- Apply strong/moderate-confidence cuts; leave weak ones.
- **Verify every "already carried by X" justification before deleting**: grep the named section for the guarantee. A sibling scout may have flagged that same carrier text as padding in the same pass, so the support can vanish under your own cut.
- Cross-artifact duplication (e.g. standalone-section restatements) is a handoff, not a cut.

## 3. Apply anchored edits

Cut per section with line-anchored edits (`PUT <line>.=<line>`), never one full-file write. A monolithic write makes the diff unreviewable and one bad candidate mangles untouched sections. Re-read any line the edit tool reports as unseen before re-issuing.

## 4. Numeric second pass

Check numbers, not vibes:

- `grep -c` each removed phrase: must be 0.
- `grep -c` each surviving claim the scouts listed under "claims that must survive": must be >=1.
- Count normative keywords before vs after (`MUST`, `MUST NOT`, `SHOULD`, `SHALL`): counts drop only where a rule was deliberately cut.
- Confirm the diff is deletions plus glue only; no other lines touched.

## Traps

- `git diff` may be configured with an external driver (difft) that emits side-by-side output scripts cannot parse; verify with phrase greps on the file itself instead.
- Long alternation grep patterns silently match truncated lines; verify phrases one per `grep -c` in a shell loop.
