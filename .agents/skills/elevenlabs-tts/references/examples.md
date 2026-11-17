# Worked v3 examples

Patterns to adapt, not transcripts to copy. Each note explains *why* a tag or mark sits where it
does. All obey the v3 caveats: no `<break>`, tags matched to voice character, pauses from ellipses.

## Single speaker: expressive monologue

```text
Okay, you are NOT going to believe this.

You know how I've been totally stuck on that short story? Like, staring at the screen for HOURS,
just... nothing? [frustrated sigh] I was seriously about to trash the whole thing.

But then! Last night, I was just doodling, and this one little phrase popped into my head. Just...
completely out of the blue. And it was like... the FLOODGATES opened!

It all just CLICKED. [happy gasp] I stayed up till 3 AM typing like a maniac. [laughs] And it's...
it's GOOD! Like, really good.
```

**Why:** CAPS carry the emotional spikes (`NOT`, `HOURS`, `FLOODGATES`, `CLICKED`) instead of tags,
so delivery stays natural. Ellipses do the pausing (v3 has no `<break>`). Tags are sparse and land
on real beats (`[frustrated sigh]` at the low point, `[happy gasp]`/`[laughs]` at the turn).

## Single speaker: customer service

```text
[professional] "Thank you for calling Tech Solutions. My name is Sarah, how can I help you today?"

[sympathetic] "Oh no, I'm really sorry to hear you're having trouble with your new device. That
sounds frustrating."

[questioning] "Okay, could you tell me a little more about what you're seeing on the screen?"

[reassuring] "Alright — based on what you're describing, it sounds like a software glitch. We can
definitely walk through some troubleshooting steps."
```

**Why:** one delivery tag per line sets a consistent, controlled register, ideal for a neutral,
professional voice. No CAPS, no effect tags: restraint matches the persona.

## Multi-speaker dialogue

```text
Speaker 1: [excitedly] Sam! Have you tried the new Eleven v3?

Speaker 2: [curiously] Just got it! The clarity is amazing. I can actually do whispers now —
[whispers] like this!

Speaker 1: [impressed] Ooh, fancy! Check this out —
[dramatically] "To be or not to be, that is the question!"

Speaker 2: [giggling] Nice! Though I'm more excited about the laugh upgrade — [genuine belly laugh]
Ha ha ha!
```

**Why:** `Speaker 1:` / `Speaker 2:` labels split the voices (assign a distinct voice to each). Tags
sit at the start of the clause they color; a mid-line em-dash hands off into an inline tag
(`— [whispers] like this!`) so the shift happens exactly where intended.

## Overlapping timing

```text
Speaker 1: [starting to speak] So I was thinking we could —

Speaker 2: [jumping in] — test our new timing features?

Speaker 1: [surprised] Exactly! How did you —

Speaker 2: [overlapping] — know what you were thinking? Lucky guess!
```

**Why:** trailing and leading em-dashes stitch interruptions together; `[jumping in]` /
`[overlapping]` cue the model to collide the lines rather than pause between them.
