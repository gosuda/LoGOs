---
name: pyright-strict-nested-dict-traversal
description: 'Use when pyright strict flags `reportUnnecessaryCast`, `reportUnknownVariableType`, or `reportUnknownArgumentType` on isinstance and cast code looping nested `dict[str, object]` or `list[object]` from parsed TOML or JSON. Pin the accumulator type and narrow a fresh temporary. Not for reserved Pydantic field names. Use pydantic-reserved-field-name-alias.'
---

# Traverse nested dicts under pyright strict

Helpers that navigate `dict[str, object]` or `list[object]` from parsed TOML or JSON need `isinstance` checks to narrow `object` to a container. The value-type precision `isinstance` cannot express is restored with `cast(...)`, because `isinstance(x, dict)` narrows to `dict[Unknown, Unknown]` rather than `dict[str, object]`. Deleting the cast on the naive accumulator shape flips one `reportUnnecessaryCast` into two new errors, `reportUnknownVariableType` and `reportUnknownArgumentType`.

## Procedure

1. Never let the accumulator variable's type widen across loop iterations. Keep it pinned at its strongest invariant type for the whole loop.
2. Narrow a separate, freshly-typed temporary each iteration instead of re-narrowing the accumulator in place.
   ```python
   def _table(data: dict[str, object], *keys: str) -> dict[str, object]:
       node = data                          # stays dict[str, object] for the whole loop
       for key in keys:
           value = node[key]                # fresh `object` each iteration, no Unknown carryover
           assert isinstance(value, dict), f"expected table at {key!r}, got {type(value).__name__}"
           node = cast("dict[str, object]", value)   # genuinely necessary: dict[Unknown,Unknown] -> dict[str,object]
       return node
   ```
3. Drop the redundant initial `isinstance(data, dict)` check, because the parameter type already guarantees it. Drop the final `assert` and cast after the loop, because the last iteration or the zero-keys passthrough already establishes the return type.
4. Apply the same pattern to a sibling `_array` helper narrowing `list[object]` from a dict value: narrow the freshly-indexed value, not an accumulator.
5. Re-run the type checker unpiped (`uv run pyright`, not `... | tail`) after every structural change. A pipe reports the shell pipeline's exit status, not pyright's, and the diagnostic count can move non-monotonically as the loop's type-flow changes.

## Rules

- The naive shape accumulates the walked node in a variable typed `object`, reassigning it each iteration from the cast-then-indexed value. Pyright reports the cast as unnecessary from a type that loses track of the `Unknown` contamination. Bare `dict` narrowing introduces that contamination on the next iteration.
- Empirically, cast present gives one error, and naive removal gives two different errors.
- Any statically-typed loop where an accumulator alternates between its strong declared type and a widened type from narrowing-then-reassignment can produce misleading redundant-narrowing diagnostics. The fix is structural, not suppression: narrow a disposable per-iteration temporary, then assign the accumulator from the temporary. The same class of issue shows up in TypeScript control-flow analysis.
- A project rule that flags `typing.cast` as a code smell is a weaker signal than the pyright diagnostic. The rule argues cast changes what the type checker believes without a runtime guarantee. The isinstance-then-cast idiom is the textbook allowed exception: narrow with `isinstance` at runtime, then `cast` only to restore the value-type precision `isinstance` cannot express. Do not respond to the lint advisory by stripping the cast. Respond to the pyright error by fixing the accumulator shape.

## Traps

- Deleting the cast flips one error into two new errors, `reportUnknownVariableType` and `reportUnknownArgumentType`. The accumulator's type really does degrade across iterations once the cast is gone.

## Verify

The unpiped checker reports zero errors on the changed file, where the naive shape reported one `reportUnnecessaryCast` and naive removal reported two `reportUnknown*` errors.
