---
name: go-unicode-test-literals-lint
description: "Use when Go tests with emoji, ZWJ, bidi, or other invisible Unicode fail golangci-lint (staticcheck ST1018, gosec G116 Trojan Source)."
---

# Go Unicode test literals that pass lint

## Symptom
A Go test file with IME, emoji, or sanitizer cases fails `golangci-lint` with these findings:
- `ST1018: string literal contains the Unicode format character U+200D` (staticcheck).
- `G116: Potential Trojan Source vulnerability via use of bidirectional text control characters` (gosec), reported at `file:1:1`.

The cause is raw Unicode format characters (category `Cf`) inside string literals. Examples are ZWJ U+200D in emoji family sequences, ZWNJ U+200C, LRM U+200E, RLO U+202E, the isolates U+2066..U+2069, and tag characters U+E0020..U+E007F in subdivision flags.

## Fix
1. Find each line that holds a `Cf` rune: `unicodedata.category(c) == "Cf"` in Python.
2. Rewrite only those runes as escapes. Use `\uXXXX` below U+10000 and `\UXXXXXXXX` above it. Keep visible emoji, CJK, VS16 (U+FE0F), and combining marks as they are, because they are not `Cf`.
3. Apply the new lines with the edit tool, one `PUT n.=n` per line. Build the edit input in code, but never write the file with a script.
4. Run `go tool golangci-lint run ./<pkg>/...` again and expect `0 issues`.

## Related limits in the same files
Table-driven Unicode tests often exceed cyclop (9) or gocognit (14). Split each assertion group into a `t.Helper()` function, such as `assertDeletesCluster` and `assertStepsCluster`. Do not raise the limit.

## Proving a grapheme fix
A test that only checks for boundary-safe landing can pass on the old code. To catch a width-summing defect, assert the exact cursor position. For example, set Unicode core mode (`ansi.ModeUnicodeCore`) and use the text `"👨\u200d👩\u200d👧\u200d👦ab\nxxxxx"`. After Up, the cursor MUST be at the end of line 1. The old per-rune width code lands at rune 4, inside the cluster.
