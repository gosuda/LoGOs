---
name: cleanroom-contract-evidence-gates
description: "Gate and verify normative reimplementation contracts over a reverse-engineering corpus: template checks, symbol-containment citations, anchor resolution, negative controls, and corpus-wins conflict adjudication."
---

# Clean-room contract evidence gates

Use when a reverse-engineering corpus (decompiled sources, frozen binaries, shipped scripts) feeds normative reimplementation contracts or specs, and every claim must cite verifiable evidence.

## Gate design

One small script gates every document. Each check gets a mode: contract template, free-form, or reverse-doc. Checks that proved out, in order of value:

1. **Template integrity**: exact headings in order, contiguous R-numbers, one evidence row per requirement. Accept every authoring form from day one: plain `R1:`, bullet `- R1:`, and backtick `` `R1`: `` rows and table cells. A regex that misses a form silently skips the check and reports a false PASS.
2. **Register bounds**: sentence word cap (backtick runs count as one word), dash bans, prose only (skip headings, tables if the register allows, and code fences).
3. **Path existence**: every cited `analysis/` or `rootfs/` path resolves. Scan prose only; fenced shell commands contain globs that are not citations.
4. **Section anchors**: resolve every `doc.md#anchor` against target headings using GitHub slug rules (underscores kept). Dead anchors point at moved or renamed sections.
5. **Symbol containment** (the load-bearing check): for every evidence row citing `file.c:START-END` with a named symbol, require the window to sit inside that symbol's function: its `// ==== name @` header at or above the window, no other header between. Token-in-window alone is wrong (bodies cited mid-function) and call-site substring matching is wrong (poisons the header search). Also parse `path:Symbol` cells, not just bare symbols.
6. **Reader fidelity**: read cited files with `newline=""` and split on `\n`. Universal-newline mode splits on lone `\r` and shifts every line number versus `sed`, producing phantom mismatches.

## Proof obligations

- Every check ships with a negative control: copy a passing file to `/tmp`, corrupt exactly one thing the check should catch, confirm FAIL with the precise error and exit 1. A gate without a failing probe proves nothing.
- Every strengthened check re-runs over the whole corpus: the first run of check 5 flagged 92 real rows the older form had blessed. Expect new checks to surface a defect class, then fan corrections to workers with the failing list.

## Adjudication rules for cross-document conflicts

- Truth order: owning component's decompile (registration call sites) > binary bytes and disassembly (read struct tables or immediates; a variable's `.data` initial value is not a registered GUC default) > owning reverse doc > shipped scripts.
- A SQL `COALESCE` fallback is not a registered default. If the binary parse does not converge, say "registered default: evidence gap" and keep the fallback as its own cited fact.
- Claims about code with no decompile (a monolith bounded at compute) keep their claim but carry an explicit `Evidence gap:` line naming the symbol/string evidence that supports them.
- Detection-based verdicts state their bound: "no detected delta under these five checks", never "pristine" or "verbatim", when unmarked in-function changes are undetectable without upstream sources.
- Counts (exports, sizes) come verbatim from `nm`/`stat` with the command recorded in acceptance criteria. Binary-size equality is never an acceptance criterion; compilers change it.

## Orchestration shape

Gate lives in the repo and runs in one command per mode. Workers write documents and self-run the gate; the parent re-runs everything before committing, fixes nothing unverified, and commits per concern (gate upgrades separate from document corrections). Citation sweeps split by disjoint file lists; conflicts route to the owning component's files.
