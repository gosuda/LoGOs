---
name: verify-prompt-pointer-reachability
description: 'Use when auditing or mutation-guarding prompt dedup that replaces rules with cross-references and proving each pointer owner co-renders in the same composed prompt on every path. Not for the original deduplication pass. Use dedup-composed-prompt-tree.'
---

# Verify prompt pointer reachability

Deduplicating a prompt tree by replacing repeated rules with cross-references can leave the model consulting a rule that never reaches the prompt. The defect is invisible because nothing errors and no test fails. The rule is one sentence: a pointer is correct only when the owner text co-renders in the same composed prompt string as the pointer.

## Procedure

1. Enumerate every composition path. List each function that builds a final instruction string and which fragment bundle it includes. The omissions are where the defects live.
2. Render the composed strings and count pointer and owner occurrences on the rendered output. Source-tree greps prove nothing here.

```python
for consumer_id in REGISTRY:
    s = build_prompt(consumer_id)
    print(consumer_id, s.count(POINTER), s.count(OWNER))
```

3. Pick owner literals from the owning fragment. The literal must not appear inside the pointer phrase, or the check is a tautology that passes while the owner is gone.
4. Fix dangling pointers by restoring a compact self-contained statement at the pointer site. Widening the consumer bundle re-inflates the prompt and usually undoes the dedup.
5. Pin the invariant with a permanent guard. Parametrize it over every consumer and every composition path. The failure message must name the consumer, the pointer, and the missing owner.
6. Mutation-verify the guard. Delete one owner literal, confirm the test fails, restore it, and confirm the test passes.
7. Commit all other work before injecting defects. A revert-to-HEAD can erase uncommitted edits that sit between the mutation and the report.

## Traps

- A fragment imported by two consumers can still compose into two different final strings.
- Secondary composition paths are easy to miss.
- A builder may accept a flag and ignore it for most branches.
- Reused constants can carry their own pointers.

## Verify

The guard fails when an owner literal is deleted and passes when it is restored across every consumer and every composition path.
