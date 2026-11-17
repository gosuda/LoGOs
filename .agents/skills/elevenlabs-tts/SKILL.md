---
name: elevenlabs-tts
description: 'Use when writing text for ElevenLabs Text to Speech, adding emotion with audio tags, or scripting multi-speaker dialogue. Also for choosing Eleven v3, Multilingual v2, or Flash, or fixing mispronounced acronyms.'
license: MIT
metadata:
  author: metaphorics
  version: "1.0.0"
allowed-tools: Read
---

# elevenlabs-tts: author expressive text for ElevenLabs speech

ElevenLabs reads your text *literally and emotionally*: punctuation, capitalization, and
`[audio tags]` are the controls. This skill helps you write input text that speaks the way you
intend, on the right model, without emitting tags the model can't honor.

The **audio tag**, a bracketed direction like `[whispers]` or `[laughs]`, is the primary lever
for Eleven v3. Most of this skill is about placing them well and knowing which controls each model
actually supports.

## Pick the model first

The model decides which controls are valid. Choose before you write.

| Model | `model_id` | Best for | Char limit | The rule that bites |
|-------|-----------|----------|-----------|---------------------|
| **Eleven v3** | `eleven_v3` | Expressive delivery, performance, multi-speaker dialogue | 5,000 | **No SSML `<break>`.** Emotion comes from `[audio tags]` + punctuation. |
| **Multilingual v2** | `eleven_multilingual_v2` | Long-form, stable narration, best number reading | 10,000 | Most stable on long generations. SSML `<break>` works. No audio tags. |
| **Flash v2.5** | `eleven_flash_v2_5` | Low latency (~75 ms), real-time / conversational | 40,000 | **Misreads numbers** ("one thousand thousand"). Normalize input first. |

Default to **v3** for anything expressive or conversational. Switch to **v2** for long-form or
heavy numeric text; to **Flash v2.5** when latency matters more than nuance.

Full matrix (languages, phoneme support, speed setting, `seed`, pricing, ownership) →
[references/models.md](references/models.md). **Load when** the choice is non-obvious, you need a
language count, or you're wiring the actual API call. **Skip when** you already know it's v3.

## Author for v3

1. **Pick a voice that already matches the delivery.** The voice is the most important parameter.
   A calm voice won't convincingly `[shout]`; a hyped voice won't `[whisper]`. Match first, direct
   second.
2. **Set stability to the expressiveness you want.** Creative = most emotional (and most likely to
   hallucinate), Natural = balanced default, Robust = stable but ignores most directions. Use
   Creative or Natural for audio tags to land.
3. **Write in natural, narrative prose.** Real punctuation and sentence rhythm drive pacing more
   than any tag. Structure the text the way it should sound.
4. **Place `[audio tags]` on the segment they modify**: immediately before it, or right after.
   `[excited] We did it!` or `We did it! [laughs]`.
5. **Use ellipses and CAPS for pacing and emphasis.** `It was a VERY long day … nobody listens
   anymore.` Ellipses add weight and pause; capitals push emphasis.
6. **For dialogue, label speakers** `Speaker 1:` / `Speaker 2:` and give each line its own tags.
   Assign a distinct voice per speaker.

## Three caveats that cause most bad output

- **Tags and emotion-guide text get SPOKEN.** `[laughs]` and prose like *"she said sadly"*
  influence delivery but the model may also voice them. Trim guide text in post-production if you
  don't want it heard.
- **v3 has no SSML `<break>`.** Pauses come from ellipses (`…`), audio tags, and text structure.
  Only v2 / Flash honor `<break time="1.5s" />`.
- **Output is nondeterministic.** Pass a `seed` for repeatable results; subtle variation can still
  occur, but it's the only consistency lever.

## Reference material

Load a file only when the task reaches into it; otherwise the rules above are enough.

- [references/audio-tags.md](references/audio-tags.md): full v3 tag catalog (voice, sound effects,
  special) + placement and voice-matching rules. **Load when** scripting emotion/effects for v3.
  **Skip when** the text needs no directed delivery.
- [references/models.md](references/models.md): per-model matrix and the non-executable API request
  shape. **Load when** choosing a model, needing a limit/language/`model_id`, or calling the API.
- [references/pronunciation.md](references/pronunciation.md): v3 IPA (in `/slashes/`) and v2
  phoneme/alias/pronunciation-dictionaries. **Load when** a name, brand, or acronym is
  mispronounced. **Skip when** everything reads correctly.
- [references/normalization.md](references/normalization.md): making numbers, dates, currency,
  URLs, and units read right; the ready-to-paste LLM prompt and regex. **Load when** the text is
  number-heavy or targets Flash v2.5.
- [references/examples.md](references/examples.md): worked single- and multi-speaker v3 scripts,
  annotated with why each tag sits where it does. **Load when** you want a pattern to adapt.
