# Model matrix

The model decides which controls are valid. Every model-conditional rule in this skill resolves
from the table below.

| | Eleven v3 | Multilingual v2 | Flash v2.5 |
|---|-----------|-----------------|------------|
| `model_id` | `eleven_v3` | `eleven_multilingual_v2` | `eleven_flash_v2_5` |
| Best for | Expressive delivery, multi-speaker dialogue | Long-form, stable narration | Low-latency, real-time / conversational |
| Char limit | 5,000 | 10,000 | 40,000 |
| Languages | 70+ | 29 | 32 |
| Audio tags (`[laughs]`…) | **Yes** | No | No |
| SSML `<break>` | **No**: use ellipses / tags | Yes | Yes |
| Phoneme tags (`<phoneme>`) | No (use IPA in `/slashes/`) | No | No |
| Number normalization | Good | **Best** | Weak: normalize input first |
| Latency | Higher | Higher | ~75 ms |
| Price | — | — | ~50% lower per character (API) |
| Stability on long text | Variable (research preview) | **Most stable** | — |

**Phoneme tags** (`<phoneme alphabet="cmu-arpabet" …>`) are compatible only with the older
`eleven_flash_v2` model, *not* `eleven_flash_v2_5` and *not* v2/v3. See
[pronunciation.md](pronunciation.md).

## Speed

`speed` setting: default `1.0`; range `0.7` (slower) to `1.2` (faster). Extreme values degrade
quality. Available in Text to Speech (site + API) and Studio. Pacing can also be shaped by natural,
narrative writing.

## Cross-cutting facts

- **Nondeterminism**: output varies between runs. Pass `seed` for more consistent results; subtle
  differences may still occur.
- **Free regenerations**: up to 2 per generation, only for *exactly the same* text and parameters.
  Resolves roughly half of quality/distortion issues.
- **Ownership**: you own generated audio; commercial use and monetization require a paid plan and
  IP rights to the input.
- **Voice library**: not available via the API on the free tier.
- **Large text**: split into segments; use `previous_text` / `next_text` (or previous/next request
  IDs) to keep prosody natural across chunks. Stream for real-time playback.
- **Output formats**: default `mp3`; also `pcm` (S16LE), `μ-law` / `A-law` (8 kHz, telephony),
  `opus`. Higher-quality options are paid-tier only.

## Request shape (non-executable reference)

The convert endpoint takes, at minimum:

- `voice_id`: the chosen voice (path parameter on `POST /v1/text-to-speech/{voice_id}`)
- `model_id`: one of the IDs above
- `text`: your authored input, within the model's char limit

Optional: `seed` (consistency), `voice_settings` (stability, similarity, speed), `previous_text` /
`next_text` (prosody continuity), output-format selection. This skill authors the `text`; it does
not run the call.
