# Audio tags (Eleven v3)

Audio tags are bracketed directions that control vocal delivery, emotion, and non-verbal sounds in
`eleven_v3`. Speed is also controlled through tags. **They are not valid on v2 or Flash**; those
models take emotion from narrative context and punctuation only.

## The one rule that governs all tags

**The voice must be able to do it.** Tag effectiveness depends on the voice and its training
samples. A whispering voice won't suddenly `[shout]`; a serious, professional voice ignores
`[giggles]` or `[mischievously]`. Match the voice to the intended range first, then direct with
tags. Neutral voices are the most stable across styles.

Stability interacts with tags: **Creative** and **Natural** let tags land; **Robust** dampens
responsiveness to directions.

## Placement

Put a tag immediately **before** the segment it modifies, or immediately **after** it:

```text
[excited] We actually did it!
We actually did it! [laughs]
```

Combine tags for compound delivery; experiment, since results vary by voice.

## Voice-related tags (delivery + emotion)

| Category | Tags |
|----------|------|
| Laughter | `[laughs]`, `[laughs harder]`, `[starts laughing]`, `[wheezing]`, `[giggles]`, `[snorts]` |
| Breath / voice | `[whispers]`, `[sighs]`, `[exhales]` |
| Emotion / attitude | `[sarcastic]`, `[curious]`, `[excited]`, `[crying]`, `[mischievously]`, `[happy]`, `[sad]`, `[angry]`, `[annoyed]`, `[appalled]`, `[thoughtful]`, `[surprised]` |

```text
[whispers] I never knew it could be this way, but I'm glad we're here.
```

## Sound-effect tags (environmental)

`[applause]`, `[clapping]`, `[gunshot]`, `[explosion]`, `[swallows]`, `[gulps]`

```text
[applause] Thank you all for coming tonight! [gunshot] What was that?
```

## Unique / experimental tags

`[strong X accent]` (replace X, e.g. `[strong French accent]`), `[sings]`, `[woo]`, `[fart]`

```text
[strong French accent] "Zat's life, my friend — you can't control everysing."
```

**Experimental tags are less consistent across voices. Test before production use.**

## Authoring guidance (from the "Enhance" tagging prompt)

When adding tags to existing text, keep the text sacred:

- **DO** add tags that describe something *auditory* for the voice: emotion, laughter, breath,
  pauses. Place them before or after the line they color. Vary the emotional range.
- **DO** add emphasis without changing words: capitalize a word, add `?` / `!`, or add ellipses.
- **DON'T** alter, add, or remove any of the original words. Tags are *new additions*, never a
  reformatting of narrative text ("He laughed loudly" does not become "[laughing] He laughed").
- **DON'T** tag non-vocal things: no `[music]`, `[standing]`, `[grinning]`, `[pacing]`, or sound
  effects when the goal is pure voice enhancement.
- **DON'T** invent dialogue or pick tags that contradict the line's meaning.

## Remember

Tags may be **spoken aloud** by the model. Trim them (and any "she said sadly"-style guide text) in
post-production if you don't want them heard.
