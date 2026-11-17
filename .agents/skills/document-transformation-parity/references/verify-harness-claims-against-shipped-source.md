---
name: verify-harness-claims-against-shipped-source
description: 'Use when a current agent harness claim about magic keywords, injected prompts, tool contracts, or defaults conflicts with the docs, or a reviewer cites docs believed stale. Not for config-field effect audits. Use audit-documented-config-against-code.'
---

# Verify harness claims against shipped source

Harness docs drift from the shipped binary faster than other docs, because prompt templates and gating code ship separately from the prose. When prose and behavior disagree, the shipped source wins. An injected system notice is strong evidence, but an uncitable claim reads exactly like a hallucinated one, so produce the on-disk citation.

## Procedure

1. Locate the installed package with `readlink -f "$(which <cli>)"`, which typically resolves into `node_modules/<pkg>/dist/cli.js`. Prefer `src/` over `dist/` when both ship, because prompt templates survive there as readable `.md` files.
2. Find every file mentioning the feature, ranked by hit count. Search with a script rather than shell grep so a multi-MB minified bundle cannot flood the transcript.

   ```python
   import pathlib
   root = pathlib.Path("<pkg-root>")
   for p in root.rglob("*"):
       if not p.is_file():
           continue
       try:
           b = p.read_bytes()
       except Exception:
           continue
       if b"<keyword>" in b:
           print(p.relative_to(root), len(b), b.count(b"<keyword>"))
   ```

   A small `src/**/*.md` hit is usually the prompt template itself, and a small `src/**/<feature>.ts` is usually the renderer or the gate.
3. Read the three layers and cite file plus line for each: the gate, the renderer, and the template. The gate is the condition that triggers the behavior, the renderer selects which template runs, and the template is the literal injected text.
4. Check for unused template variables. A renderer passing `{ someFlag }` into a template that never references it means the behavior is unconditional and the flag is vestigial. Grep the template for the variable name and treat zero matches as the proof.
5. Prefer an executable check over a read where one exists. Runtime state persistence, helper return shapes, and default values are cheaper to prove by running than by reasoning about source.

## Rules

- Cite in precedence order: shipped template and gating code, then the live injected prompt, then the doc page, then recollection. When a doc page loses, note the specific stale lines as an upstream follow-up instead of editing another repo's docs to win the argument.
- Corroborate with drift markers near the disputed claim. A config example may name a key the code lacks, a count may disagree with its own table, or a default may contradict the schema. They turn a suspected error into evidence that the page is unmaintained.

## Traps

- Grepping past the citation: two confirmations of the same fact is thoroughness and five is a rabbit hole. Stop once the file and line are in hand.
- A subagent's factual claim about the harness: scouts confidently invert runtime facts. Falsify each claim against source or by execution before writing it into a doc.
- Softening a correction into `both are valid` when the source is unambiguous: document what the code does. Add the honest boundary where the older mechanism still applies.

## Verify

The disputed claim is cited to a file and line in the installed package, and every subagent-sourced harness claim passed the same standard.
