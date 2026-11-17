---
name: verify-text-fitting-renderer
description: 'Use when a text-fitting renderer (`lengthAdjust`, canvas, PDF) emits unreadable text despite valid output and green tests, after font-floor, box-width, or adaptive-sizing changes. Not for proofing a finished document. Use rendered-artifact-workflow.'
---

# Measure text distortion in a fitting renderer

A renderer that squeezes text into a fixed box can pass XML validation, pass its test suite, and still emit an unreadable smear. Font-size numbers do not prove readability, so measure the distortion.

## Rules

- For each rendered text run compute `ratio = rendered_textLength / natural_width(text, rendered_font_size)`.
- `1.00` means undistorted glyphs at natural proportions, and about `0.75` means noticeable compression that is still legible. Below `0.75` is a defect because glyphs blur together.
- With SVG `lengthAdjust="spacingAndGlyphs"`, `textLength` is a hard override: the renderer crushes glyphs to hit it no matter how large `font-size` claims to be. That is how a 5px font still renders illegibly.

## Procedure

1. Write a throwaway probe test, not a permanent one, that renders a matrix of inputs. Cover short, medium, long, non-Latin (CJK, Hangul), and pathological (hundreds of characters) inputs.
2. Regex the output for the font size and the length-override attribute together, so each pair belongs to the same text run.
3. Compute the ratio against the project's own measurement function, reusing the renderer's width function so the comparison is apples-to-apples.
4. Print `width, font_size, textLength, natural, ratio` per case and flag any ratio below 0.75.
5. Delete every probe file before final verification and confirm with `git status --short`.

## Checks other tests miss

| Check | What it misses |
|---|---|
| `xmllint --noout`, `xml.Unmarshal` | Well-formed but semantically wrong paths. A degenerate path (`h177 1h-177` instead of `h177v1h-177`) validates and renders nothing. |
| Green test suite | Tests asserting structure (`contains "<text "`) never look at rendered proportions. |
| Raising the font floor | The floor and the box width can be jointly unsatisfiable, and the scaler absorbs the conflict by squishing. |
| `go test ./... \| head -N` | Reports `head`'s exit status, so use `set -o pipefail` or drop the pipe. |

## Measurement size versus render size

- When sizing a container to its text, the font size used for measurement is a width budget, not the size that gets rendered. Adaptive sizing picks the largest font that fits up to its own maximum. Measuring at the maximum therefore inflates the container with no change to the final font.
- Before raising a measurement constant, render both ways and compare the emitted font size. If it is identical, the larger constant is pure waste.
- Measure the string in the form it is rendered. If the renderer uppercases, measure the uppercased string, or the box is sized for the wrong glyphs.

## When the constraint is unsatisfiable

- A hard max width plus a hard font floor plus full-content preservation cannot all hold for arbitrary input.
- Do not resolve it unilaterally by adding silent truncation, because that destroys user data and usually breaks an existing full-content contract.
- Measure the boundary, state where it breaks, and put the choice (raise the cap, wrap to multiple lines, or accept truncation) to the user.

## Verify

The probe matrix prints a ratio per case, and every ratio is at or above 0.75 or reported as a defect with the boundary measurement. `git status --short` shows no leftover probe files.
