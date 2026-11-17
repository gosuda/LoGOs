---
name: citation-gate-content-check
description: "Use when writing or gating evidence-cited documents (reverse docs, contracts, audits): verify cited lines hold the claimed symbol, not just that paths exist."
---

# Citation gate content check

## When to use
Any document suite whose claims cite evidence by file and line: reverse-engineering reports, clean-room contracts, audit findings, specs with evidence traces. Use when a gate already exists or when reviewers must trust cited "facts".

## The invariant
A citation gate that only checks the cited path exists proves nothing about the claim. The gate MUST also verify claim content: the symbol, token, or string named in the claim row MUST appear inside the cited line window. A path-only gate passed 19 rows that all cited one unrelated line (a `break` statement) and 65 rows citing wrong windows, trampoline stubs, or nonexistent symbols.

## Procedure
1. Parse each evidence row into (requirement id, cited path, line range, named symbol). Rows cite `path.c:START-END` and name the symbol in a separate cell or inline.
2. For decompile/source citations, read the cited window and search for the symbol token. Accept the token without a known suffix (for example `_impl`) to allow stub-to-impl chains.
3. Skip rows citing documents, scripts, or binaries as sources; those need different oracles.
4. Accept every row format variant before counting: plain `R1:`, bullet `- R1:`, backtick `` `R1`: ``, and the same variants inside evidence tables. A regex anchored to one form silently skips whole files, and their PASS is unearned.
5. Run the tightened gate over the whole suite BEFORE trusting prior PASS results. Expect the first run to surface real defects; fix rows by anchoring at the symbol's true definition line (grep the header comment or definition), not by widening windows.
6. Cite behavior in implementation bodies, not stubs, when the requirement describes behavior. Cite stubs only for export-identity claims.
7. Re-run until zero flags, then commit gate and fixes as separate concerns.

## Known false-positive shapes
- The fourth table cell holds a path, not a symbol: skip cells starting with a path prefix.
- Function header sits outside a tight window that still shows the right body: anchor cites at headers.
- Symbols defined only in binaries without decompiles: cite the analysis-layer line that names the symbol, and say so; never cite a binary path with a fake line number.

## Evidence honesty rules
- `[INFERRED]` marks only gaps the corpus leaves open. A claim the corpus contradicts is a defect: delete it.
- A verdict from bounded checks (version suffixes, symbol tables, strings) is "no detected delta", never "verbatim match" or "pristine", unless upstream sources were compared.
- Binary-size equality is never an acceptance criterion; compilers change size. Use symbol counts and printed strings as oracles.
