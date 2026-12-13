---
name: tts-param-inertness-probe
description: "Text-to-speech parameter verification, voice cloning, and audio processing: probing TTS parameter inertness, speaking rate, pitch, and time stretching, Gemini audio transcription via OpenRouter, Cartesia voice recasting and blind auditions, broadcast reference voice cloning, auditioning non-reproducible TTS voices, deriving timing and pause constants from reference audio, streaming WAV placeholder header normalization, audio asset provenance verification via cross-correlation, and pause splicing without resynthesis."
---

# Probe whether a TTS parameter is honored, inert, or a time stretch

Vendor docs list parameters that the model silently ignores. Two verified inert cases exist. One provider's v3 model ships a `voice_settings.speed` that is flat across 0.7x versus 1.0x on the same text, voice, and payload. Its multilingual v2 model honors the same field. Another provider's HD voices mark `<prosody>` as unsupported in their SSML table. A probe confirmed a `pitch="-15%"` request returned about 242 Hz against a 243 Hz baseline. Never call a TTS parameter supported or working from a doc claim or a single synthesis. Measure real audio. When the question is instead whether a speed or pace control re-synthesizes speech or stretches rendered audio afterward, run the same procedure in mechanism mode.

## Procedure

1. Isolate one variable. Keep the same text, voice, and everything else except the parameter under test. Include a baseline with the parameter absent or default and the treated variant.
2. Repeat rather than single-shot. Stochastic output means identical requests differ. Run at least 4 takes per setting, because a single-take delta is confounded by take-to-take variance.
3. Measure the audio, not the request. Decode to canonical PCM WAV. Compute duration with `ffprobe` or frame count over rate. Compute median F0 for pitch from 40 ms frames at a 20 ms hop. Take the autocorrelation peak in the lag band from rate/400 to rate/70, keeping frames with energy at least 0.35 times RMS and periodicity above 0.3. numpy is enough, and no aligner is needed.
4. Compare distributions, not points. Inert means the treated distribution overlaps the baseline, for example a pitch median unchanged with overlapping ranges. Honored means the median shifts clearly beyond the inter-take spread.
5. Keep F0 and duration separate from naturalness. Inter-take spread measures consistency, not robotic quality. For naturalness or stability judgments such as a temperature knob, package the WAVs for an operator ear-check and never assert a value from numbers alone.

## Mode: mechanism

Run the same steps when the question is whether a pace or speed parameter is synthesis-side or a post-processing time stretch under a no-time-stretch invariant. The mode adds:

- Sweep to an extreme value. At `param = 0.9` the expected duration ratio 1.111 sits inside take noise; at `param = 0.5` the expected 2.0 separates the hypotheses.
- Compare duration ratios against `1/param`. A ratio landing on `1/param` is uniform time scaling, which is post-processing and forbidden under the invariant. A material departure indicates re-synthesis, which redistributes pauses and re-articulates.
- Classify the mechanism through pitch and sample rate: pitch scaling with the parameter indicates naive resampling; preserved pitch with an unchanged sample rate and scaled duration indicates phase-vocoder stretch. Both are post-processing. Only a pitch-preserving, non-uniform duration change indicates re-synthesis.
- Repeat every cell with at least 3 takes on the same body before using the sweep as evidence, because a single-take sweep can look monotone by chance.
- Record the verdict, measured ratios, pitch, and sample rate in the ADR or contract document, and keep adoption conditional while the measurements cannot separate the hypotheses.
- Treat presets and articulation as separate confounders: measure each emotion or style preset rather than assuming a calmer preset is slower; strip internal silences and compute a voiced-only rate when choosing a lever, because a slow-sounding reference may only have longer pauses. If articulation already matches, prefer pause insertion over a slower voice, as most no-time-stretch invariants allow pause insertion.

## Azure DragonHD probe wiring

- Endpoint `https://{region}.tts.speech.microsoft.com/cognitiveservices/v1`, header `Ocp-Apim-Subscription-Key`, `X-Microsoft-OutputFormat: riff-24khz-16bit-mono-pcm`, body `application/ssml+xml`.
- Params ride on the `<voice>` element: `<voice name='...' parameters='temperature=0.7;enhancePronunciation=true'>`. Temperature 0 to 1 is DragonHD's one knob, and `cfg_scale`/`top_p`/`top_k` are DragonHD Omni-only.
- HD SSML table limits: `<prosody>` is No, `<mstts:express-as>` and styles are English-only, `<break>` is DragonHD-only, and `<mstts:silence>` is No.
- Never print the key. Load it from a gitignored `.env.local`. Azure synthesis is cheap at cents per million characters, so probing is fine. ElevenLabs is credit-metered, so keep v3 probes tiny.

## Reporting

- Report per setting: n, median, inter-take spread, min-max, and duration with spread.
- State plainly which parameters are honored and which are inert.
- Gate any naturalness claim behind an ear-check.

## Verify

Each probed parameter has at least 4 takes per setting with reported distributions. The honored-versus-inert verdict comes from the measured audio rather than the request or the docs. A mechanism verdict cites duration ratios against `1/param` plus pitch and sample rate, and adoption stays conditional while the measurements cannot separate the hypotheses.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | Absorbed Trigger | Reference Link |
|---|---|---|
| `skill://tts-param-inertness-probe/references/analyze-audio-via-openrouter-gemini.md` | 'Use when tone, accent, pacing, or transcription of a local audio file is needed and harness tools fail with NUL-byte... | [skill://tts-param-inertness-probe/references/analyze-audio-via-openrouter-gemini.md](references/analyze-audio-via-openrouter-gemini.md) |
| `skill://tts-param-inertness-probe/references/cartesia-voice-recast-trial.md` | 'Use when a committed TTS voice cast is rejected by ear and must be recast from reference recordings via private refe... | [skill://tts-param-inertness-probe/references/cartesia-voice-recast-trial.md](references/cartesia-voice-recast-trial.md) |
| `skill://tts-param-inertness-probe/references/cast-tts-clone-from-broadcast-reference.md` | 'Use when cloning a voice with an instant voice-cloning provider from broadcast or reference recordings to match a sp... | [skill://tts-param-inertness-probe/references/cast-tts-clone-from-broadcast-reference.md](references/cast-tts-clone-from-broadcast-reference.md) |
| `skill://tts-param-inertness-probe/references/compare-nonreproducible-tts-voices.md` | 'Use when auditioning or A/B-comparing TTS voices from a non-reproducible provider that returns a different take for ... | [skill://tts-param-inertness-probe/references/compare-nonreproducible-tts-voices.md](references/compare-nonreproducible-tts-voices.md) |
| `skill://tts-param-inertness-probe/references/ground-timing-constants-on-reference-audio.md` | 'Use when deriving pause, gap, or duration constants for an audio pipeline from reference recordings. Proves which se... | [skill://tts-param-inertness-probe/references/ground-timing-constants-on-reference-audio.md](references/ground-timing-constants-on-reference-audio.md) |
| `skill://tts-param-inertness-probe/references/normalize-streaming-wav-placeholder-header.md` | 'Use when a streamed audio WAV fails a strict canonical-WAV validator with an absurd declared size, or before trustin... | [skill://tts-param-inertness-probe/references/normalize-streaming-wav-placeholder-header.md](references/normalize-streaming-wav-placeholder-header.md) |
| `skill://tts-param-inertness-probe/references/recover-audio-asset-provenance.md` | 'Use when a committed audio clip cut from a larger source recording has no recorded source interval, or re-extraction... | [skill://tts-param-inertness-probe/references/recover-audio-asset-provenance.md](references/recover-audio-asset-provenance.md) |
| `skill://tts-param-inertness-probe/references/splice-pauses-without-resynthesis.md` | 'Use when a delivered render needs repair without re-synthesizing it: inter-sentence, inter-turn, or inter-phrase pau... | [skill://tts-param-inertness-probe/references/splice-pauses-without-resynthesis.md](references/splice-pauses-without-resynthesis.md) |
