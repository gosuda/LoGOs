---
name: analyze-audio-via-openrouter-gemini
description: 'Use when tone, accent, pacing, or transcription of a local audio file is needed and harness tools fail with NUL-byte output or `AUDIO ACCESS: FAILED`. Call OpenRouter Gemini directly with `input_audio` parts and a grounding probe.'
---

# Analyze local audio when harness tools fail

Perceptual analysis of local audio needs a multimodal model. The standard readers reject audio: `read` on an MP3 returns a NUL-byte block and image tools report audio as unreadable. OpenRouter chat completions with a Gemini multimodal model ingests audio when given the right content part shape.

## Key facts

- OpenRouter `chat/completions` with a Gemini multimodal model such as `google/gemini-3.5-flash` or `google/gemini-3.1-pro` ingests audio.
- The working content part is the OpenAI `input_audio` shape. The `image_url` data-URI shape is silently dropped, and the model then hallucinates over missing audio.
- Prefer small clips, 2-8 MB per-question splits, over a full mix to avoid payload-limit failures.

## Procedure

1. Load `OPENROUTER_API_KEY` from the project secret store. The CLI and renderer do not auto-load dotenv files.
2. Base64-encode the clip and POST it to `https://openrouter.ai/api/v1/chat/completions` with this content part shape:
```python
payload = {"model": "google/gemini-3.5-flash", "messages": [{"role":"user","content":[
  {"type":"text","text": PROMPT},
  {"type":"input_audio","input_audio":{"data": b64, "format":"mp3"}}]}]}
```
3. Run the grounding probe first and treat it as mandatory. Ask the model to transcribe the first three spoken sentences with rough timestamps. Trust deeper tone analysis only when the transcription matches reality, for example a known split.
4. Treat a failed transcription as a dropped audio part. Fix the request shape instead of using the analysis.
5. Parallelize multiple clips with a thread pool that calls the HTTP API directly, for example through `urllib`. The agent model helper fails on this model, so keep it out of the loop.

## Traps

- Silent drop: the `image_url` data-URI part yields no error while the model hallucinates over missing audio. Use the `input_audio` shape.
- Ungrounded analysis: tone claims on dropped audio read as confident nonsense. Require the transcription probe before any deeper claim.
- Loudness guesswork: no model measures BS.1770 gated loudness. Get LUFS from `ffmpeg ebur128` and use the model only for subjective and perceptual traits.

## Verify

The grounding-probe transcription matches the known text of the clip, and every deeper analysis claim follows that check.
