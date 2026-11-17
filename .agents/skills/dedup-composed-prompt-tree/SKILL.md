---
name: dedup-composed-prompt-tree
description: "Use when the task is one of the Simplification and refactor procedures: Procedure simplifies code, architecture, dependencies, or tests without changing behavior. Read the matching references/<slug>.md for the situation detail."
---

# Deduplicating a composed prompt tree

The failure mode is cutting correctly in the source tree while breaking the composed prompt.

## Procedure

1. Baseline before touching anything. Measure per-agent composed prompt size and capture the test-suite failure set, then compare sets, not counts.

   ```
   <KEY>=test uv run python -c "...compose each agent prompt, print len..."
   <KEY>=test uv run pytest -q -p no:randomly 2>&1 | grep '^FAILED' | sed 's/ - .*//' | sort
   ```
2. Apply the pointer rule: a `see X` pointer is valid only if the owner text reaches the same composed prompt as the pointer. Find which constant owns the lines with `grep -n '^[A-Z_]* = '` plus line arithmetic. Find which agent consumes that constant with `grep -rn CONSTANT_NAME src/` and check its imports for the owner module. Prove it at runtime by composing, not by grepping source.

   ```python
   p = compose_prompt(...)
   print('pointer:', 'see OUTPUT FORMAT' in p, 'owner:', 'Entity, Cause, Purpose' in p)
   ```

   If the owner text is absent, restate the rule in full.
3. Delete only string literals from a concatenated instruction string. An `instructions=[...]` list often holds one implicit-concatenation string, so deleting the list entry destroys it. Prove the rest survived with a positive presence check.

   ```
   grep -c 'Gate H1' <file>      # must be >= 1
   grep -c 'RULES:'  <file>      # must be >= 1
   ```
4. Run guard tests by path, never by a `-k` filter. A `-k` filter that matches nothing exits 0, which is a false green.

   ```
   uv run pytest -q tests/integration/test_x.py tests/unit/test_y.py
   ```

   Treat `no tests collected` as a failed check.
5. Delete descending when batch-cutting, because deletions shift line numbers. After any batch cut, audit for damage, since a missing root opener passes `import` silently.

   ```python
   import re
   for name in [n for n in dir(m) if n.startswith('PROMPT_')]:
       s = getattr(m, name)
       if not isinstance(s, str): continue
       op = re.findall(r'^<([a-z_]+)(?: [^>]*)?>$', s, re.M)
       cl = re.findall(r'^</([a-z_]+)>$', s, re.M)
       from collections import Counter
       if Counter(cl) - Counter(op): print('ORPHAN CLOSER', name)
   ```
6. Re-home separable content before deleting a doomed block. A doomed block often mixes fact tables, such as per-question ceilings or empirical priors, with prose. Move the facts into the surviving neighbor before deleting.
7. Remove dead `.replace()` chains together. Deleting text with `<PLACEHOLDER>` orphans `.replace("<PLACEHOLDER>", _CONST)` and `_CONST`, and deleting `_CONST` alone yields `NameError` at import. Remove the constant, the `.replace()` call, and the now-unused import together.
8. Sweep for ghosts. Comments and docstrings naming a deleted module survive every check, so grep old symbol names and fix the prose.
9. Count tests, never from memory. Parametrized files fan out beyond their `def test_` count, so count at the base revision and in the working tree.

   ```bash
   # count what a file really holds, at the base revision
   git worktree add -q --detach /tmp/basewt <BASE>
   cd /tmp/basewt && pytest --collect-only -q <deleted files> 2>&1 | tail -2
   git worktree remove --force /tmp/basewt
   ```

   ```bash
   # per-file counts, base vs working tree
   pytest --collect-only -q 2>&1 | grep "::" | sed 's/::.*//' | sort | uniq -c > /tmp/a.txt
   # ... same in the worktree ... then
   diff /tmp/base.txt /tmp/now.txt
   ```

   The diff must show only the intentionally deleted files with every other count byte-identical. An identical failure set does not prove this, because tests can vanish silently.

## Traps

- A restatement repeats the full rule and is the dedup target. A dispatch line names specific question numbers, ranges, or per-branch behavior the owner does not carry, so keep it.
- Mutually exclusive branches are not duplication. Branch-selected constants such as `PROMPT_NARRATIVE if is_narrative else PROMPT_CORE` never co-render, so only within-constant repeats count. Dict-dispatched blocks are the same: a cross-ref from entry A to B dangles, and each entry needs its own full copy.

  ```python
  constraints = PROMPT_NARRATIVE if is_narrative else PROMPT_CORE
  ```

  ```python
  for nm, s in (('CORE', C), ('NARRATIVE', N)):
      print(nm, {w: s.lower().count(w) for w in ('annotation', 'decoy')})
  ```

  ```bash
  grep -rn "get_strategy_for_question\|STRATEGY_TEXT_BY_KEY" src/prompts/composers/
  ```
- A constant may not share its neighbours' interpolations. Check the assignment line range directly.

  ```bash
  # does this constant actually interpolate the owner?
  awk 'NR>=<assignment_line> && NR<=<end_line>' <file> | grep -n "{[A-Z_]*}"
  ```

  Never anchor with `s.index('CONST_NAME')`, because it can land on an earlier import or doc mention. Anchor on the assignment line.
- Replacing a rule with a pointer because the files sit in the same prompt directory.
- Editing after a check already warned that the boundary was risky.
- Batch-cutting without re-reading, since line numbers shift and a miscount silently deletes an opening XML tag.
- Writing a new copy of a section instead of merging, which creates the duplication being removed.

## Verify

Every agent prompt is smaller and none larger, and the failure set is identical to baseline. Guard tests ran by path with collections above zero. Keep-list catalogs appear in the composed prompt exactly once, and contract literals still grep at count one or more. Tag balance is clean across all prompt constants. The boot smoke test passes with no prompt bytes changed. After the merge, audit with `skill://omp-plugin-audit-loop/references/verify-prompt-pointer-reachability.md`, which owns the mutation-verified guard for proving every pointer's owner reaches the same composed prompt.

## Absorbed situations

- skill://dedup-composed-prompt-tree/references/ground-prompt-on-corpus-it-already-duplicates.md (references/ground-prompt-on-corpus-it-already-duplicates.md): Use when adding a dynamic corpus loader to an LLM prompt that already carries hand-copied exemplars of the same data, such as few-shot blocks or a MANYSHOT exam
- skill://dedup-composed-prompt-tree/references/hoist-validation-earlier-in-pipeline.md (references/hoist-validation-earlier-in-pipeline.md): Use when hoisting a validation from a later pipeline stage such as a renderer, publisher, or writer into an earlier generation or ingestion stage. The hoist mir
- skill://dedup-composed-prompt-tree/references/pydantic-reserved-field-name-alias.md (references/pydantic-reserved-field-name-alias.md): Use when a Pydantic v2 field named `schema`, `copy`, `dict`, `json`, `validate`, or `construct` triggers pyright `reportIncompatibleMethodOverride` or a `UserWa
- skill://dedup-composed-prompt-tree/references/pyright-strict-nested-dict-traversal.md (references/pyright-strict-nested-dict-traversal.md): Use when pyright strict flags `reportUnnecessaryCast`, `reportUnknownVariableType`, or `reportUnknownArgumentType` on isinstance and cast code looping nested `d
