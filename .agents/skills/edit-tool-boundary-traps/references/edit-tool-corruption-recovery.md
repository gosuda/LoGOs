---
name: edit-tool-corruption-recovery
description: 'Use when an edit-tool result corrupts the file: PUT range drift, boundary echoes, a hunk in the wrong function, whitespace splice damage, or range-collision from repeated PUT/CUT ranges on one file. Second splice failure: rewrite the whole file.'
---

# Recovering from oh-my-pi edit-tool corruption

The `edit` tool applies line ranges and anchor syntax against the file's current line numbers and bytes. Formatter runs and interleaved edits silently invalidate them. The resulting damage usually passes typecheck and tests, so only a direct read proves the file clean.

## Symptoms (PUT range drift)

1. Boundary echo: the same body line re-appended below the inserted block (the tool auto-repairs some cases, not all).
2. Consumed neighbor: the PUT's end boundary swallowed the next statement (`const frames = ...`, `try {`, `for (;;) {`), leaving a syntax error the tool itself reports.
3. Duplicate leftover: replacement inserted while the original lines below the range survived (`if (!response.ok)` twice, a second `res.write(parts)`).

## Symptoms (whitespace splice)

1. Lines indented one level too deep or too shallow a few lines from the anchors.
2. Tabs materializing in a spaces-indented file.
3. An anchor line re-emitted at column 0.

Verifiers do not catch this: typecheck and tests parse mixed indentation happily, and lint is often absent.

## Causes

1. A formatter run between edits (`biome check --write`, `rustfmt`) rewraps and re-indents, shifting every later line.
2. Stacked PUTs in one call: each PUT moves the lines the next PUT targets.
3. Inline selectors (`⟪…▸│▸⟫`) can match at a byte position that is not at the line's whitespace boundary. The replacement then splices after the original leading whitespace, stacking the replacement's own indentation on top of it.
4. `»` REWRITE blocks re-emit retyped anchor lines with whatever whitespace the edit text carried, including tabs typed where the file used spaces.

## Modes

- `drift` (line-range PUT drift): boundary echo, consumed neighbor, duplicate leftover (see Symptoms above).
- `splice` (whitespace damage): over-indent, stray tab, de-indented anchor (see Symptoms above).
- `range-collision`: second splice failure on the SAME file means stop surgical editing. Read the whole file once and rewrite it with a single `write`. Never attempt a third splice; the failure compounds. This is the next escalation tier above the Traps rule, which covers only a single corruption sighting.

## Rules

- Re-read the region immediately before every PUT whose line numbers could have moved. They move after any biome or rustfmt invocation, any prior edit in the same file, and any stale-hash or syntax warning in the result. Such a warning means the tool's snapshot disagreed with the file, so trust the file.
- One PUT per logical site per call. When a call must carry several PUTs, order them bottom-up so earlier PUTs cannot shift later ranges.
- Treat every `no longer parses` warning as a hard stop: read the region, cut the duplicate or restore the consumed line, then re-verify. Never stack a second PUT on top unexamined.
- Never retype an existing anchor line with different leading whitespace. The engine re-emits what was typed, not the whitespace the file originally had.
- In a spaces-indented file, type spaces. The edit tool writes tabs literally.

## Prevention

1. For multi-line regions (more than about 3 lines, or any region touching block open or close), prefer one full-line `MATCH » REWRITE` block over inline selectors.
2. Type the entire span, closing delimiter included, with the file's exact indentation style.
3. For surgical single-site rewrites in churny files, a Python `str.replace` guarded by `assert old in s` (run via bash) is safer than a line-range PUT. It is content-addressed, so formatter shifts cannot retarget it, and the assert fails loudly instead of clobbering. This is also the right vehicle for mutation testing (mutate, run, restore from a `.fixed.ts` copy).

## Recovery

1. `grep` the touched file for `\t` (in spaces files) or over-indent patterns. Zero matches is the proof, not the verifier.
2. Read the corrupted span raw (`read file:N-M:raw`); for `range-collision`, read the whole file once before the single-`write` rewrite.
3. Repair with a single full-line block rewrite covering the whole corrupted span plus one clean anchor line at each end.
4. After every hunk (not just before commit), run the per-hunk gate: call-site `grep` for every symbol whose signature or call you touched (duplicates and stragglers show here); run LSP diagnostics on the file (unused-variable hints are the duplicate-statement tell); use `py_compile` only as the last syntax check because duplicate statements and dead duplicate call sites can remain valid syntax; then re-`grep` and re-run the verifier before proceeding.
5. After repairing, run the formatter before the next manual PUT, then re-read. The repair itself shifts lines.

## Traps

- Applying a second inline fix on freshly corrupted lines compounds the splice: each inline edit can over-indent again. Escalate to the full-line block form immediately after the first corruption sighting, not the third.
- Trusting a green verifier: typecheck and tests pass on mixed indentation, so only the raw read and the `grep` for stray tabs prove recovery.

## Mutation testing and verification

1. For mutation testing, mutate, run, then restore from a `.fixed.ts` copy (or the content-addressed `str.replace` vehicle above).
2. Verify recovery by `grep` (zero stray-tab matches) plus the raw read of the repaired span. Then re-run the package's type check and the tests that exercise the touched file.

## Verify

The touched file `grep`s clean for `\t` in a spaces file, reads raw as correctly indented, and passes type check and tests after the repair.
