---
name: compare-nonreproducible-tts-voices
description: 'Use when auditioning or A/B-comparing TTS voices from a non-reproducible provider that returns a different take for the same request, or filtering a provider catalog with no language field. Measure take variance first and compare same-session renders only.'
---

# Compare TTS voices when the provider is non-reproducible

Many TTS providers return a different take for identical request bodies. A voice comparison that ignores this reports noise as signal.

## Procedure

1. Measure take variance before comparing candidates. Render the same voice, text, and settings twice, ideally in separate sessions, and treat the spread as the noise floor. One provider returned 4.62 then 4.98 syllables per second for identical payloads, a 0.36 syl/s swing. Cadence differences below that are meaningless.
2. Re-render the incumbent in the same session as the baseline. A candidate rendered now against an incumbent rendered earlier is an uncontrolled comparison even with identical text and settings.
3. Label a comparison uncontrolled when re-rendering is impossible, and do not present it as A/B. Re-rendering the incumbent is usually a handful of calls and removes the caveat entirely.
4. Inspect the catalog key set before filtering. Some providers expose no language attribute at all, and the request language field drives the reading, so a language filter is an ear judgement.
5. Filter on what the catalog carries: model version, gender, `use_cases`, and advertised presets. Model version filters server-side, for example `?model=ssfm-v30`, and `use_cases` is the strongest objective register signal.
6. Require both `Announcer` and `News Reporter` for a formal announcer, and treat voices that also carry `Conversational`, `Audiobook/Storytelling`, or `E-learning/Explainer` as warmer. A voice tagged only conversational reads informally, which is predictable from the catalog before spending anything.
7. State the limit of what the comparison proved. Tags, age, and cadence narrow the field and do not prove formality, authority, or absence of vocal mannerisms. The final choice is a listening decision by the operator.
8. Deliver controlled same-session same-preset file pairs, and name which claim rests on measurement and which rests on classification.
9. Re-measure any downstream duration gate with the chosen voice. A voice swap changes program duration, and an old number carried forward silently breaks the gate.

## Verify

- The noise floor was measured by repeating one voice.
- The incumbent was re-rendered in the same session as the baseline.
- The catalog key set was inspected before filtering, and register filtering replaced language filtering unless a language field exists.
- Differences within the noise floor were reported as equivalent.
- Controlled file pairs were handed over for the ear judgement.
- Downstream duration effects were flagged for re-measurement.
