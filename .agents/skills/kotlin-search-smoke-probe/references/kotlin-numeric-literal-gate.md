---
name: kotlin-numeric-literal-gate
description: Gate Kotlin numeric literal parser and lowering changes
---

# Kotlin Numeric Literal Gate

Repeatable gate for Kotlin numeric-literal changes.

1. Rebuild all three modules: runtime, ch4, ch5.
2. Confirm BUILD SUCCESSFUL with zero errors.
3. If `2L`-style failures appear, check lexer Literal.text includes suffix while parser passes verbatim.
4. Fix parser numeric payload to canonical digits, preserve LONG kind and span.
5. Update shared lowering to use checked.types[Literal] so runtime width matches typing.
6. Keep native source suffix intact for oracle comparison.
