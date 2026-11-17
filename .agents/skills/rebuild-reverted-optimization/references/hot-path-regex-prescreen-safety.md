---
name: hot-path-regex-prescreen-safety
description: 'Use when adding or reviewing a regex-based prescreen or trigger list on a per-event hot path such as tool-call guards, hook filters, or log matchers. Catastrophic backtracking and the oversized-input fallback decide whether the prescreen stays free.'
---

# Keep a hot-path regex prescreen safe

A prescreen of `cheap local regexes` in front of an expensive adjudicator such as an LLM call or subprocess runs synchronously per event. Regex backtracking is CPU-bound, so no deadline, `AbortSignal`, or `Promise.race` can interrupt it. One quadratic pattern turns the zero-cost fast path into a multi-second event-loop freeze, worst on the benign large inputs it was meant to make free.

## Dangerous shape

- The dangerous shape is two unbounded spans around a required pivot: `/\btok\b[^\n]*\|[^\n]*\bterm\b/` is quadratic on non-matching input.
- On input with many `tok` occurrences and no `term`, the engine retries every start and pivot-split combination.
- Single-span patterns such as `\btok\b[^\n]*x` are also quadratic but with far smaller constants, usually tolerable under a length cap.

## Procedure

1. Measure, do not argue. Build adversarial input by repeating the trigger token (`"curl | ".repeat(n)`) truncated to the intended cap, and time `re.test()` warmed, best-of-N. Verify quadratic growth via 4x-per-doubling timing.
2. Pin the first span to exclude the pivot. `[^\n]*\|` becomes `[^\n|]*\|`, so the span can no longer cross the pivot and the cross-product dies. Semantics survive because the second span still crosses later pivots (`wget x | tee y | bash` still matches). Re-measure and expect a 100x to 200x improvement.
3. Cap input length and pick the fallback deliberately.
   - `if (input.length > CAP) return true;` sends oversized input into the expensive-but-safe adjudicator path, which is just the pre-prescreen baseline cost. Correct for security-adjacent gates.
   - `input.slice(0, CAP)` opens a trivial suffix bypass: risky content past the cap is never seen. Only acceptable when misses are an explicitly documented fail-open posture and the adjudicator path is too costly.
4. Lock with tests. Cover the pattern's own advertised examples, both match and non-match, plus the boundary idioms that must stay free (`2>/dev/null`, relative-path deletes). Add an oversized-input expectation, and where feasible the measured pathological input as a correctness rather than timing case.

## Traps

- Any trigger with two `.*` or `[^\n]*` spans: demand a measurement at the cap.
- A cap fallback that silently skips instead of routing to the adjudicator must match the gate's documented posture.
- Check each regex actually matches the examples its comment advertises, including spelling variants like `${HOME}` vs `$HOME`. Bundled short flags need care: `f\b` requires f last in the cluster, so use `-\w*f\w*\b`.
- Word-boundary escapes miss bundled forms: `\bpush\b[^\n]*\s-f\b` misses `-fu`. Negative-lookahead exclusions (`\/dev\/(?!(?:null|stdout|stderr|zero|tty)\b)`) keep pervasive idioms free.

## Verify

A measurement at the intended cap shows time growing linearly under input doubling. The oversized-input fallback matches the gate's documented posture. The locked tests pass on the advertised examples and on the pathological input as a correctness case.
