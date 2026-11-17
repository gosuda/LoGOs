---
name: document-transformation-parity
description: "Documentation truth, verification, and prose transformation playbook: mechanical parity checks with rename maps, format porting, AGENTS.md and CLAUDE.md scout pipelines, rule inversion audits on compacted text, config doc audits against source code, empirical rule enforcement tests, large doc deslop scout passes, CLI docs grounded in verified runtime behavior, corpus version pin grounding, platform conduct terms updates, staged doc truth across stacked PRs, STE normative doc rewrites, delegated prose rewrite verification, repo tree claim checks, and harness claim grounding."
---

# Preserve parity across a document transformation

Functional prompt and skill markdown execute as instructions, so ported content can lose words, escaping, or code. Worker parity claims are not evidence: the parent runs the mechanical checks. Treat every transformation as preservation.

## Procedure

1. Record the base commit before any edit, and recover pre-deletion sources with `git show <sha>:<path>` when needed.
2. Give every writer one contract before fan-out: one file per writer, the rename map, and the preserve-verbatim list. Workers run no formatters, gates, or commits.
3. After workers return, run the structural verifier in `## Structural verifier` against `<base>`.
4. Sweep the whole tree mechanically rather than trusting flagged files, because workers misreport mechanical facts.
5. Restore non-requested structural changes, rerun the docs test, and report the parity table.
6. Repair overreach found post-commit with a follow-up commit. Push only with explicit user approval.

## Worker contract

- Never touch: fenced code, inline code, shell commands, file paths, URLs, `!`-prefixed dynamic-context lines, YAML keys, and `name:`.
- Freeze structure: headings, list items, tables, and numbered steps stay in order and unmerged. Never convert lists to prose.
- Preserve meaning: retain every condition, prohibition, edge case, ordering constraint, and quoted trigger phrase.
- Preserve verbatim: image spans, code spans, formulas, and table structure. Link text may change, but the link target must survive.
- Preserve every number, fact, and term. Demand a conservative change rate.
- Style-only edits change only prose inside existing structure, plus the named structural elements.

## Humanization pass

1. Count U+2014 and U+2013 per file with a regex, stripping fenced blocks and inline code.
2. Replace every dash with a period, comma, colon, or parentheses. Zero dashes outside code is the contract, and dash replacement is the only permitted edit inside `description:`.
3. Partition into disjoint interleaved batches and fan out about 11 files per worker.
4. After workers return, re-scan for zero dashes outside code and scan for curly quotes, since agents miss stragglers. Require intact `name:` and `description:`.
5. Compare fenced code blocks byte-for-byte with `git show HEAD:<file>`.
6. Spot-check guarded and contract paragraphs for named elements such as `do NOT attempt to push`.
7. Run the format gate once from the parent, never from workers. Bump plugin versions per convention and make the single style commit.

## Guarded paragraphs

- Read the guard commit body when a paragraph is regression-guarded. A `Restores:` trailer names the semantic invariant to validate after rewording.
- Byte identity is not the contract unless the guard commit says so.
- If a reviewer demands byte restoration against a user directive, use the guard commit's diff to refute, not revert.

## Cross-format port audit

1. Extract speaker notes, headings, and code fences with brace- and bracket-balanced walkers, not line regexes.
2. Strip target-format commands before comparing. Replace `\_` with `_`, delete `\[a-zA-Z]+` tokens, and remove braces, so `\texttt{x}` does not leak `texttt` into the word stream.
3. NFC-normalize both sides and reduce to alphanumeric only.
4. Enforce `alnum(source_unit) in alnum(stripped_target_file)` for every dropped word. This comparator is for cross-format equivalence only, never for structural sequences.
5. Classify each miss. Paraphrase or corruption restores the source verbatim. Typesetting equivalence such as `Θ`/`\\Theta`, `²`/`^2`, or quote style is accepted and noted. A comparator gap is fixed and rerun.
6. Compare code fences byte-identically after stripping common indentation. For file-range slices, verify `'\n'.join(F.split('\n')[first-1:last])` equals the shown text.
7. Declare caps: when checks are sampled, state what was dropped and why.

## Cross-format traps

- LaTeX and Beamer suppress in-box overflow warnings, and tailing multi-target builds hides per-target warnings. Grep build logs and gate on parsed severities. Overfull boxes above 10pt are defects.
- Rendered checks need rasterization with `pdftoppm -png`. Inspect the riskiest page classes: line-number gutters, highlight bands, and box overflows can be invisible to text extraction.

## Structural verifier

- Run this against `<base>` after workers return. It fails on any length change and on any delta outside the exact `rename_map` pair:

```python
import difflib
import re
import sys

# Keep the complete line, including marker and text. The map contains exact pairs.
STRUCTURAL = re.compile(r"^(?:#{1,6} |[ \t]*[-*] |\|)")
rename_map = {
    # "## Requested old heading": "## Requested new heading",
}

def structural_sequence(text):
    return [line for line in text.splitlines() if STRUCTURAL.match(line)]

def verify(before_text, after_text, rename_map):
    before = structural_sequence(before_text)
    after = structural_sequence(after_text)

    print("before structural markers:", before)
    print("after structural markers:", after)
    print("ordered structural diff:")
    for line in difflib.unified_diff(before, after, fromfile="before", tofile="after", lineterm=""):
        print(line)

    if len(before) != len(after):
        return False, "structural sequence length changed"

    deltas = [(index, old, new)
              for index, (old, new) in enumerate(zip(before, after), start=1)
              if old != new]
    unexpected = [(index, old, new) for index, old, new in deltas
                  if rename_map.get(old) != new]
    return not unexpected, unexpected

ok, details = verify(
    open(sys.argv[1], encoding="utf-8").read(),
    open(sys.argv[2], encoding="utf-8").read(),
    rename_map,
)
if not ok:
    raise SystemExit(details)
```

- Ordered marker lists and unified diff show insertions, deletions, and reorders. Equal-length deltas pass only when `(before_line, after_line)` matches the exact `rename_map` pair. Others are fence violations.

## Post-verify sweep

1. Inspect changed headings from `git --no-pager diff --no-ext-diff <base> HEAD -- <docs>`. Any heading not in the rename map is overreach, so restore it.
2. Run the docs test such as `pytest tests/test_docs.py`. It resolves link paths and image references, proving survival. It does not check intra-document `#anchors`.
3. Confirm every frozen external spec or requirements file is byte-identical with `sha256sum`.
4. For a target language such as Korean, scan for stray identifiers and translationese such as `되어지` or `가지고 있다`.
5. Scan also for banned full-width marks: `[` followed by `\\x{FF01}-\\x{FF60}\\x{3001}\\x{3002}` `]`. Legitimate CJK marks such as `「」` are outside that block.

## Verify

The structural verifier passes against `<base>`, and the dash and curly-quote scans report zero outside code. Fenced blocks are byte-identical with the pre-pass commit, and the docs test passes. The parity table reports every decision and every sampled skip.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://document-transformation-parity/references/agents-md-scout-pipeline.md` | Use when generating or auditing AGENTS.md or CLAUDE.md for a large or unfamiliar repo with parallel research subagent... | [skill://document-transformation-parity/references/agents-md-scout-pipeline.md](references/agents-md-scout-pipeline.md) |
| `skill://document-transformation-parity/references/audit-compacted-text-for-rule-inversion.md` | Use when compacting or delegating a rewrite of always-loaded rule-bearing prose toward a byte floor by fanning line s... | [skill://document-transformation-parity/references/audit-compacted-text-for-rule-inversion.md](references/audit-compacted-text-for-rule-inversion.md) |
| `skill://document-transformation-parity/references/audit-documented-config-against-code.md` | Use when documenting or reviewing env vars, config keys, or CLI flags that claim an effect, or when a reviewer claims... | [skill://document-transformation-parity/references/audit-documented-config-against-code.md](references/audit-documented-config-against-code.md) |
| `skill://document-transformation-parity/references/classify-rule-enforcement-empirically.md` | Use when auditing AGENTS.md, CLAUDE.md, CONTRIBUTING, or style docs to decide if a documented rule is redundant becau... | [skill://document-transformation-parity/references/classify-rule-enforcement-empirically.md](references/classify-rule-enforcement-empirically.md) |
| `skill://document-transformation-parity/references/deslop-large-doc-scout-pass.md` | Use when deslopping a large document (1000+ lines) too big for one careful read: fan out section-scoped padding scout... | [skill://document-transformation-parity/references/deslop-large-doc-scout-pass.md](references/deslop-large-doc-scout-pass.md) |
| `skill://document-transformation-parity/references/ground-cli-docs-in-verified-behavior.md` | Use when writing or auditing README, quickstart, or reference docs for a CLI or library. Every flag, default, transcr... | [skill://document-transformation-parity/references/ground-cli-docs-in-verified-behavior.md](references/ground-cli-docs-in-verified-behavior.md) |
| `skill://document-transformation-parity/references/ground-doc-corpus-version-pins.md` | Use when re-grounding version pins, dates, and support claims across a documentation or skills corpus with parallel s... | [skill://document-transformation-parity/references/ground-doc-corpus-version-pins.md](references/ground-doc-corpus-version-pins.md) |
| `skill://document-transformation-parity/references/refresh-platform-conduct-terms.md` | Use when re-verifying or extending the platform_conduct block in ~/.omp/agent/AGENTS.md against GitHub, GitLab, or an... | [skill://document-transformation-parity/references/refresh-platform-conduct-terms.md](references/refresh-platform-conduct-terms.md) |
| `skill://document-transformation-parity/references/stage-doc-truth-across-stacked-prs.md` | Use when splitting one feature across a stacked pull request pair so documentation and doc comments state only what i... | [skill://document-transformation-parity/references/stage-doc-truth-across-stacked-prs.md](references/stage-doc-truth-across-stacked-prs.md) |
| `skill://document-transformation-parity/references/ste-rewrite-large-normative-doc.md` | Use when enforcing ASD-STE100 or a similar controlled-language pass on a large normative document (spec, RFC-style fi... | [skill://document-transformation-parity/references/ste-rewrite-large-normative-doc.md](references/ste-rewrite-large-normative-doc.md) |
| `skill://document-transformation-parity/references/verify-delegated-prose-rewrite.md` | Use when a subagent, a codemod, or a bulk edit rewrote the wording of rule-bearing docs such as skill contracts, revi... | [skill://document-transformation-parity/references/verify-delegated-prose-rewrite.md](references/verify-delegated-prose-rewrite.md) |
| `skill://document-transformation-parity/references/verify-doc-claims-against-tree.md` | Use when a document states a count, a version, or a proof of execution that the repository can contradict, such as "N... | [skill://document-transformation-parity/references/verify-doc-claims-against-tree.md](references/verify-doc-claims-against-tree.md) |
| `skill://document-transformation-parity/references/verify-harness-claims-against-shipped-source.md` | Use when a current agent harness claim about magic keywords, injected prompts, tool contracts, or defaults conflicts ... | [skill://document-transformation-parity/references/verify-harness-claims-against-shipped-source.md](references/verify-harness-claims-against-shipped-source.md) |
| `skill://document-transformation-parity/references/verify-odin-repo-doc-claims.md` | Use when editing README or docs/specs in the ODIN Claude plugin or outline-driven-development repos. Ground every cou... | [skill://document-transformation-parity/references/verify-odin-repo-doc-claims.md](references/verify-odin-repo-doc-claims.md) |
