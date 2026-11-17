---
name: audit-compacted-text-for-rule-inversion
description: 'Use when compacting or delegating a rewrite of always-loaded rule-bearing prose toward a byte floor by fanning line slices to subagents. Gate every return with a dictionary-backed token census, protected-phrase probes, a fixed ledger, and a hand diff read. Not for reviewing a finished delegated rewrite: use verify-delegated-prose-rewrite.'
---

# Compacting and auditing rule-bearing prose

Cutting an always-loaded corpus to a byte floor parallelizes cleanly by line. The gates reached for first are blind to the failure that happens: a rule inverts while all its tokens survive. Mechanical gates and an open reviewer prompt both rubber-stamp the clean half.

## The failure shapes

- Inversion with surviving tokens: before `trust validated data and the type system: delete redundant guards and nil-checks the types already exclude.`, after `trust types, delete guards/nil-checks`. The after line grants a blanket permission to delete a nil-check beside a neighbouring clause that mandates boundary validation.
- Clause loss: `pick the ecosystem default, load relations through it, and never query in a loop` loses `never query in a loop` while `Kill N+1 by eager loading` and an `Agent:` entry mentioning loops both survive and keep the keywords alive.
- Grammar break: `get_*` returns a value or raises becomes `get_*` returns or raises, which passes both mechanical gates and reads as broken.

## Procedure

1. Measure per line, not per file. Dump `index, bytes, header` for every line so the mass is visible. The biggest three lines usually carry the merged-from-two restatement and pay for most of the cut.
2. Slice into groups of about 8 lines, one subagent per slice. Slices are genuinely independent: no shared file, no ordering constraint.
3. Give each slice the input file, an output path, and a marker format such as `### LINE <n>` that parses mechanically. Forbid extra prose in the output file, because it breaks reassembly.
4. Gate every returned line by hand. Reassemble only after gating.
5. Re-measure the whole block, then propagate. Re-measure the file being assembled, never the version read earlier, because a worker can rewrite its output after an inspection read.

## Gates in order of what they catch

1. Token census catches deleted identifiers. Build it dictionary-backed, not regex-only: match backticked spans, dotted versions, flags, snake_case, CamelCase, and any lowercase word absent from `/usr/share/dict/words`. That last clause catches `selectinload`, `jiff`, `thiserror`, library names a pure-shape regex never sees. Without the dictionary the gate flags `and`, `is`, `the` and the real signal drowns.
2. Phrase probes catch clause loss, which the token census structurally cannot. A rationale clause can vanish while every one of its tokens survives elsewhere in the same line: `because a join fans rows and breaks pagination` disappears with `selectinload` and `joinedload` still present. When the plan names protected clauses, assert each as a required substring of its line and fail the slice on a miss.
3. A hand read of the diff catches grammar breaks that preserve every word. Nothing but reading finds these.
4. Count `Traps:` and `Agent:` labels before and after as a cheap fourth check.

## What still passes over an inversion

- A token-superset census, a dictionary-backed identifier extractor, and per-line protected phrase probes ran green on text carrying both defects.
- `Traps:` and `Agent:` segment counts equal to the original, byte-identity across every carrier, a prose style gate, and seventeen pre-commit hooks also passed.
- Counts and token sets are preserved by exactly the edit that guts the rule.

## The fixed ledger

- An open prompt such as `audit for fact loss, report findings ranked` returns `findings: []` with high stated confidence over a large artifact.
- Give the reviewer a row-per-fact contract instead: one row per load-bearing fact in the before text.
- Each row covers a version pin, EOL date, banned tool, trap clause, correction entry, or imperative rule.
- Each row names the AFTER location or the word `lost`.
- Forbid a summary verdict.

## Negation and qualifier probes

- The words that carry inversion are small and unremarkable, so they never appear in a token diff worth reading. Probe them directly:

```python
for word in ("never", "only", "redundant", "unless", "not", "except", "already"):
    b, a = before_line.count(word), after_line.count(word)
    if a < b: report(line_no, word, b, a)
```

- A dropped `never` or `only` is the signature.

## Worker traps and byte floors

- Byte targets pressure subagents into over-cutting: one worker died mid-pass chasing the last bytes. Rule-shaped instructions such as `delete restatement; delete rationale where the rule stands without it` produce better output than a percentage, so treat byte attainment as informational.
- A failed exit still leaves usable output. Check the output path before re-dispatching.
- Self-reports are not gates. A worker rewrote its output file after an inspection read and reported `"meets_byte_target": true`. Re-measure the file being assembled, never the version read earlier.
- Version numbers with different arity read as losses: deleting `Rust 1.98` from a summary line while the header keeps `1.98.0` trips the census. Confirm the full form survives somewhere in the block, because set semantics absorbs it.
- When the floor is unreachable, check whether the mandated text exceeds its own floor before cutting to hit a number. One block can exceed its floor on its own: an arithmetic defect in the plan, not unfinished work. Report the miss with the measurement that proves it and leave the mandated text alone. Never delete an identifier to reach a byte count.
- Reclaim the last bytes from exact restatement rather than trimmed content. That means a clause repeated in the same section, a label repeating its own heading, or a command a few lines above. Collapsing runs of blank lines is free too.

## Sequencing and provenance

1. Audit before propagating, not after pushing. Finding both defects after several repos already had the text costs one repair commit per carrier. The audit is cheap relative to that repair.
2. Derive the before text from version control with a hash proof, not from a scratch copy. Run `git show <sha>:<path>`, then `git hash-object` on the extraction, compared against `git rev-parse <sha>:<path>`. A shallow clone holds only the tip and cannot produce it.

## Verify

The assembled block re-measures at or under its floor. Every returned slice passed the census, the phrase probes, and a full read of the diff. The negation probe reports no decrease, and every ledger row names its AFTER location. All of this holds before any propagation.
