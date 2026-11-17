# Text normalization

Complex items (phone numbers, currency, dates, times, addresses, URLs, unit abbreviations,
shortcuts) get mispronounced when the model hasn't generalized how to read them. Normalization is
on by default, but smaller models still fail.

## Why models diverge

The larger **Multilingual v2** reads `$1,000,000` as *"one million dollars"*. The smaller **Flash
v2.5** reads the same as *"one thousand thousand dollars"*, because it can't generalize numeric reading.

**First mitigation: pick v2 for number-heavy text.** When latency forces Flash, normalize the input
yourself before sending.

## What commonly breaks

Phone numbers (`123-456-7890`), currency (`$47,345.67`), dates (`2024-01-01`), time (`9:23 AM`),
addresses (`123 Main St, Anytown, USA`), URLs (`example.com/link`), unit abbreviations (`TB`,
`100km`), shortcuts (`Ctrl + Z`).

## Number formats read differently

| Type | Input | Spoken |
|------|-------|--------|
| Cardinal | `123` | one hundred twenty-three |
| Ordinal | `2nd` | second |
| Money | `$45.67` | forty-five dollars and sixty-seven cents |
| Phone | `123-456-7890` | one two three, four five six, seven eight nine zero |
| Decimal | `3.5` | three point five |
| Fraction | `⅔` | two-thirds |
| Roman | `XIV` | fourteen (or "the fourteenth" if a title) |
| Date | `2024-01-01` | January first, two-thousand twenty-four |
| Time | `14:30` | two thirty PM |
| Unit | `100km` | one hundred kilometers |
| Symbol | `100%` | one hundred percent |
| URL | `elevenlabs.io/docs` | eleven labs dot io slash docs |
| Abbrev | `Dr.` / `Ave.` / `St.` | Doctor / Avenue / Street (but "St. Patrick" stays) |

## Ready-to-paste LLM prompt

When an LLM generates the text, prepend this to normalize before TTS:

```text
Convert the output text into a format suitable for text-to-speech. Ensure that numbers, symbols,
and abbreviations are expanded for clarity when read aloud. Expand all abbreviations to their full
spoken forms.

Example input and output:

"$42.50" → "forty-two dollars and fifty cents"
"£1,001.32" → "one thousand and one pounds and thirty-two pence"
"1234" → "one thousand two hundred thirty-four"
"3.14" → "three point one four"
"555-555-5555" → "five five five, five five five, five five five five"
"2nd" → "second"
"XIV" → "fourteen" - unless it's a title, then it's "the fourteenth"
"3.5" → "three point five"
"⅔" → "two-thirds"
"Dr." → "Doctor"
"Ave." → "Avenue"
"St." → "Street" (but saints like "St. Patrick" should remain)
"Ctrl + Z" → "control z"
"100km" → "one hundred kilometers"
"100%" → "one hundred percent"
"elevenlabs.io/docs" → "eleven labs dot io slash docs"
"2024-01-01" → "January first, two-thousand twenty-four"
"123 Main St, Anytown, USA" → "one two three Main Street, Anytown, United States of America"
"14:30" → "two thirty PM"
"01/02/2023" → "January second, two-thousand twenty-three" or "the first of February,
two-thousand twenty-three", depending on locale of the user
```

## Regex preprocessing (optional, in code)

For deterministic control before an LLM ever sees the text, normalize with regex. Sketch (needs a
number-to-words library: `inflect` in Python, `number-to-words` in TS):

```python
# Money: "([$£€¥])(\d+(?:,\d{3})*(?:\.\d{2})?)"  → words + currency (+ "and N cents")
# Phone: "(\d{3})-(\d{3})-(\d{4})"               → digits spelled out, grouped by comma
# "$1,234.56" → "one thousand two hundred thirty-four dollars and fifty-six cents"
# "555-555-5555" → "five five five, five five five, five five five five"
```

Dates and times need locale rules (`01/02` is Jan 2 in the US, Feb 1 elsewhere); state the target
format explicitly rather than guessing.
