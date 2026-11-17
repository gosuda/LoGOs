---
name: ground-prompt-on-corpus-it-already-duplicates
description: 'Use when adding a dynamic corpus loader to an LLM prompt that already carries hand-copied exemplars of the same data, such as few-shot blocks or a MANYSHOT examples constant. Not for deduplicating rules across a composed prompt tree: use dedup-composed-prompt-tree.'
---

# Ground a prompt on a corpus it already duplicates

Adding a loader for a corpus the prompt already hand-copies makes two sources of one truth. The same record is rendered twice, and one copy cannot track the source. The hand copy rots, so expect transcription typos.

## Procedure

1. Prove the duplication mechanically. Extract a literal from the hand-copied block, such as a choice line, a sentence, or an id, and grep the corpus.

   ```bash
   grep -rn "<literal from the embedded block>" <corpus-dir>
   ```

   Labels lie about years and versions, but literals do not. Record which items the block reproduces, because that set becomes a constant.
2. Decide replace versus partition on what only the hand copy carries. Diff capability, not text. When the hand copy carries nothing unique, delete the block and derive everything. When it carries something real, partition instead: keep the block and exclude its items from the loader's selection. Real means answer keys, output-format framing, section markers, or generated artifacts absent from the source data.

   ```python
   EMBEDDED_IDS: frozenset[str] = frozenset({...})

   def _format_corpus(corpus, max_items):
       available = {x.item_id for x in corpus} - EMBEDDED_IDS
       kept = sorted(available, reverse=True)[:max_items]
   ```

   Pin the exclusion set with a test in both directions: each declared id's literal is in the block, and no undeclared id's literal is. Drift otherwise fails in one direction only.
3. Bound volume by measurement before building. Print character counts rather than reasoning about them. A doubled prompt loses adherence to hard constraints such as length caps, state markers, and tool mandates. Check whether other constants carry corpus content, because a per-item excerpt table often duplicates most of it. Report before and after in the commit, since `+30%` is a decision and `reasonable` is not.
4. Make selection deterministic. Sort explicitly and never let set iteration order or filesystem glob order reach the output.

   ```python
   kept = sorted(available, reverse=True)[:max_items]  # most-recent-N, stated
   ```

   Expose the window as one named constant.
5. Give integrity exactly one owner. The loader returns wholly valid data or raises, so do not validate in both loader and formatter. Fail closed on corruption such as an unpaired file or a record short of required fields. Skipping is worse than raising, because a skipped newest item silently slides a most-recent-N window onto older data and still looks grounded. Split the fatality decision from the loader. The loader returns `[]` only for genuinely absent input, such as a missing directory or a filter that matched nothing. It never decides empty is fatal. The consumer requiring grounding raises on `[]`. Use `RuntimeError`, not `assert`, so the guard survives `python -O`.
6. Anchor the insertion and check the anchor's cardinality. `str.replace(anchor, ...)` fails open: a missing anchor returns the ungrounded prompt, and a duplicated one grounds the first occurrence only.

   ```python
   occurrences = BASE.count(ANCHOR)
   if occurrences != 1:
       raise RuntimeError(f"need exactly one {ANCHOR!r}; found {occurrences}")
   ```

   Anchoring makes the no-corpus path structurally byte-identical, letting an existing public constant keep its value.

   ```python
   PUBLIC_INSTRUCTIONS = build_instructions()  # no corpus -> unchanged bytes
   ```

   Assert that identity in a test.
7. Resolve corpus paths from the repo, not the cwd. A cwd-relative probe makes grounding depend on the operator's cwd, and with fail-closed consumption a wrong directory becomes a refusal to start.

   ```python
   candidates = [Path(__file__).resolve().parents[N] / "<corpus>", Path("<corpus>"), ...]
   ```

   Prove it from an unrelated directory.

   ```bash
   cd /tmp && <runner> python -c "from pkg.loader import load; print(len(load()))"
   ```

   Check whether the corpus is packaged, because `packages = ["src"]` ships no top-level data dir. If not, say so in the docstring and do not claim installed-CLI support.
8. Mutation-check every guard. Each guard above must fail its test when reverted.

   ```bash
   cp file.py /tmp/f.bak
   python - <<'PY'
   import pathlib
   p=pathlib.Path('file.py'); t=p.read_text()
   old='    if unpaired or incomplete:\n        raise RuntimeError('
   assert t.count(old)==1
   p.write_text(t.replace(old,'    if False:\n        raise RuntimeError('))
   PY
   pytest -q -k targeted; cp /tmp/f.bak file.py
   ```

   Assert the match count before writing, because a silent no-op mutation produces a green run. Re-run the existing suite. Retargeting a window breaks fixtures with now-excluded ids, and a mutation test with a formerly wrong value goes vacuous when that value becomes correct.
9. Record the contracts. A boot-fatal dependency, a hand-maintained coupling, and build-time freezing belong in the contract doc and an ADR. Name which layer owns fatality, because the loader and consumer split is easy to misread. Record rejected alternatives with measurements.

## Verify

The duplicated literals are enumerated in a named exclusion constant pinned by a two-direction test. The loader fails closed and the consumer owns the empty-is-fatal decision. Selection is sorted and deterministic, the anchor cardinality is asserted, and the corpus path resolves from the repo. Every guard was mutation-checked.
