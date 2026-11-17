---
name: test-llm-prompt-literal-contracts
description: 'Use when a literal string produced in one place is matched in another inside composed LLM prompts, with nothing deterministic enforcing agreement. Slice assertions to the owning segment, derive expectations from the producer, and flip every literal once. Not for production default constants that tests reference. Use audit-tests-when-flipping-production-default.'
---

# Guard literal contracts inside composed LLM prompts

A literal string produced in one place and matched in another inside a composed prompt shares no symbol between the two sides. Search cannot find the pair, and the contract fails silently. Validator hard-gate phrases, tool-return prefixes (`VALID:`, `PASSED|score=`), conductor step markers, and `<!-- EXAM -->` splits all need persisted guards.

## The two failure modes

1. The whole-blob substring assertion is usually tautological. `assert phrase in composed_instructions` looks like a guard and often is not, because the same literal appears more than once in the composed prompt. It sits once in the list that matters, once in a nearby description. Nine canonical phrases were once asserted against a full instruction string. Deleting one from the authoritative list still passed, because that phrase also sat inside its own gate's parenthetical. Fix: slice the instruction to the segment that owns the literal, using two stable surrounding delimiters, and assert within the slice.
   ```python
   def _phrase_list_segment(instructions: str) -> str:
       start = instructions.index("OR quotes the canonical phrases")
       end = instructions.index("OR quotes the canonical Tier 0 phrase")
       return instructions[start:end]
   ```
   Document in the docstring why the narrowing exists, or a later reader will simplify it back to the tautology.
2. A hardcoded expected literal cannot see producer drift. If side A emits the string and side B recognizes it, hardcoding creates a third copy. The test then passes while A changes format and B does not follow, which is the break the guard existed for. Fix: derive the expected value from the producer.
   ```python
   def _emitted_phrase() -> str:
       match = re.search(r'phrase \("([^"]+)"\)', ROLE_OVERLAYS["validators"])
       assert match, "producer no longer declares the canonical phrase"
       return match.group(1)

   assert _emitted_phrase() in _consumer_instructions()
   ```
   When the contract is that the consumer sees exactly what the producer emits, keep one independent literal too. Assert equality with the producer as a drift detector. Never replace the independent literal with the implementation constant alone.

## Procedure

1. Assert against the constructed object (`create_team().instructions`), not the source constant, so the guard survives a refactor of how the prompt is composed.
2. Enumerate every load-bearing literal, not the one that broke: siblings in the same instruction carry identical exposure, and guarding one of many is arbitrary.
3. Derive from the producer wherever a producer and consumer pair exists.
4. Narrow each assertion to the segment that owns the literal.
5. Pin ordering separately when step order is load-bearing: `index(a) < index(b) < index(c)`.
6. Flip every literal once in a mutation probe, which is the step that finds the tautology:
   ```bash
   cp src/path/prompt.py /tmp/p.bak
   M() { uv run pytest tests/path/test_contract.py -q 2>&1 | tail -1; }

   sed -i "s/'PHRASE_A', //" src/path/prompt.py; M; cp /tmp/p.bak src/path/prompt.py
   sed -i "s/'PHRASE_B', //" src/path/prompt.py; M; cp /tmp/p.bak src/path/prompt.py
   # one flip per literal, plus one producer-side format change
   git diff --stat src/path/prompt.py   # confirm fully restored
   ```
   The confirm-green, mutate, confirm-red, restore loop is `prove-test-fix-not-just-green`.
7. Require every flip to fail exactly one test. A flip that passes means that literal is unguarded, usually the tautology above. A flip failing several tests means the assertions overlap and one is redundant.

## Rules

- Persist the guard as a test rather than a throwaway check: a check that dies with the shell leaves the contract to drift again. A probe answers a one-time question such as settling an unknown API shape, while a contract that has broken once gets a persisted test.
- Assert only the literal, never equality on the surrounding sentence. The prose around it is legitimately editable, and an equality assertion gets weakened the first time someone rewords it.
- Cite symbols in failure messages and docstrings, never line numbers: prompt blocks move constantly.

## Traps

- The literal hiding inside its own gate's parenthetical description is the classic tautology source: slice before asserting.
- A missing producer-side format flip in the probe list: the guard then never sees the drift it exists for.

## Verify

Every load-bearing literal failed its own flip exactly once. `git diff --stat` shows the prompt source fully restored, and the assertions name symbols rather than line positions.
