# Pronunciation control

How you fix a mispronounced word depends on the model. Apply pronunciation control **selectively**:
only wrap the specific words that need it.

## Eleven v3: IPA in slashes

`eleven_v3` natively understands International Phonetic Alphabet transcription across 70+ languages,
no XML tags. Wrap the transcription in forward slashes, inside double quotes:

```text
The term "/ˌbaɪoʊˈkemɪstri/" refers to the study of chemical processes.
```

Multiple transcriptions in one string are fine:

```text
The medication "/ɡluːˈkoʊs/" and "/ˌɪnsjəˈlɪn/" manage conditions like "/ˌdaɪəˈbiːtiːz/".
```

- Use standard IPA symbols. Include stress markers: primary `ˈ`, secondary `ˌ`, for multi-syllable
  words.
- Consistency is ~80–90%, not perfect. The same IPA may occasionally read differently; if it
  matters, generate a few times and pick the best. Different voices interpret IPA slightly
  differently.
- Do **not** use XML `<phoneme>` tags with v3: IPA-in-slashes is the mechanism.

## v2 / Flash: phoneme tags, aliases, dictionaries

Multilingual v2 and Flash v2.5 do **not** support phoneme tags. Phoneme tags work only on the older
`eleven_flash_v2` model. For everything else, use aliases or a pronunciation dictionary.

### Phoneme tags (`eleven_flash_v2` only)

CMU Arpabet is recommended over IPA for predictable results. One tag per word (a first + last name
needs two). Mark stress correctly.

```xml
<phoneme alphabet="cmu-arpabet" ph="M AE1 D IH0 S AH0 N">Madison</phoneme>
```

```xml
<!-- Correct: stress digits present -->
<phoneme alphabet="cmu-arpabet" ph="P R AH0 N AH0 N S IY EY1 SH AH0 N">pronunciation</phoneme>
<!-- Incorrect: stress digits missing -->
<phoneme alphabet="cmu-arpabet" ph="P R AH N AH N S IY EY SH AH N">pronunciation</phoneme>
```

### Alias tricks (any model, no phoneme support needed)

Respell phonetically, or lean on capitals, dashes, apostrophes, or single quotes to shift emphasis:
`trapezii` → `trapezIi`. Simple, model-agnostic, worth trying first for Multilingual v2.

### Pronunciation dictionaries (Studio / Dubbing / API)

Upload a lexicon (`.pls` or TXT) mapping a **grapheme** (word to match) to a **phoneme** or an
**alias** (replacement words). Whenever the grapheme appears, the model substitutes the replacement.
Searches are **case-sensitive**; the dictionary is scanned top-to-bottom and only the **first** match
applies.

```xml
<lexeme><grapheme>Claughton</grapheme><alias>Cloffton</alias></lexeme>
<lexeme><grapheme>UN</grapheme><alias>United Nations</alias></lexeme>
<lexeme><grapheme>apple</grapheme><phoneme>AE P AH L</phoneme></lexeme>
```

Full `.pls` files use the W3C pronunciation-lexicon schema with `alphabet="cmu-arpabet"` or
`alphabet="ipa"` and `xml:lang`. Only phoneme and alias replacements are supported. Tools to
generate `.pls`: Sequitur G2P, Phonetisaurus, eSpeak, CMU Pronouncing Dictionary.
