---
name: cast-tts-clone-from-broadcast-reference
description: 'Use when cloning a voice with an instant voice-cloning provider from broadcast or reference recordings to match a specific announcer or narrator rather than a studio session. Clip register sets the cloned persona, and candidates are judged on rendered output.'
---

# Cast a TTS voice clone from broadcast reference audio

Clip register sets the cloned persona, not clip brightness. A clone built from question-reading delivery differs from one built from opening-announcement delivery even for the same speaker in one session. Measured on one broadcast: an opening-narration clip cloned to F0 201 Hz while question-prompt clips from the same speaker cloned to 190 and 186 Hz. The brightest source clip, at spectral centroid 908 Hz, produced the older-sounding clone.

## Procedure

1. Map the reference for unusable regions before selecting. Broadcast openings often sit over a music bed, and cloning from one bakes the bed into the voice. Detect with the 5th-percentile envelope floor over sliding windows:
```python
env = np.abs(x); win = int(sr*0.03)
sm  = np.convolve(env, np.ones(win)/win, 'same')
floor   = 20*np.log10(np.percentile(sm, 5)/32768 + 1e-12)
dynamic = 20*np.log10(np.percentile(sm,95)/32768 + 1e-12) - floor
```
2. Require both a low floor and a high dynamic range. Clean speech shows a floor near -90 dB with 45-75 dB of dynamic range. Bedded audio shows a floor near -32 dB with under 10 dB of dynamic range.
3. Treat lead-in silence as a false clean window. A window holding lead-in silence shows a low floor while containing no clean speech. A window with a dynamic range near 1 dB is pure silence.
4. Transcribe the surviving windows with any speech-to-text tool and select the one holding the target register.
5. Select one continuous span and respect the provider cap. One provider caps clone input at 10 s and reproduces the pauses present in the clip. Stitched spans teach it every seam and every inter-span pause.
6. Prefer the qualifying span with the least internal pause:
```python
quiet = sm < np.percentile(sm,95)*0.04   # longest interior run = worst pause
```
7. Trim leading and trailing silence from the chosen span:
```bash
ffmpeg -i in.wav -af "silenceremove=start_periods=1:start_threshold=-45dB:start_silence=0.05,areverse,silenceremove=start_periods=1:start_threshold=-45dB:start_silence=0.05,areverse" clip.wav
```
8. Do not pad toward the cap by default. Filling the remaining seconds with off-register material degrades the clone. One measured swap: clip centroid 834 to 708 Hz, output F0 201 to 197 Hz. Top up only when the added audio shares the target register.
9. Clone, then A/B on rendered output. Render every candidate on identical text at identical settings and compare F0, spectral centroid, and energy above 4 kHz against the real reference as control.
10. Level-match before any listening test:
```bash
ffmpeg -i in.wav -af loudnorm=I=-16:TP=-1.5:LRA=11 -ar 44100 out.wav
```
11. Render at least 3 takes per candidate and report medians when the provider has no seed. A single take cannot rank two voices or settle a pace constant.
12. Re-validate pace after cloning. A clone inherits the reference cadence, so a speed constant tuned against a catalog voice may now be wrong.

## Voiced articulation rate

- Measure voiced articulation rate, syllables over voiced seconds, not span-inclusive rate. Reference windows cut for cloning include arbitrary padding, so span rate measures the window rather than the speaker.
- One measured case: span rate varied 2.72-5.00 syl/s across questions of one broadcast and produced the opposite verdict from articulation rate.
- Fix a duration mismatch that articulation rate does not explain with boundary pause insertion, not a speed change. The gap is pause, not speaking speed.

## Rules

- Judge candidates by measuring the rendered output, never the source clip. Source spectra describe the material, not the persona the provider builds.
- Never substitute a catalog voice when cloning is blocked. That substitution is the defect the clone exists to fix.
- Never persist a voice ID the operator has not accepted.

## Traps

- Plan-gated cloning: one provider returns HTTP 402 `plan_upgrade_required` from `POST /voices/clone` while `POST /tts/bytes` still returns 200. Only the account owner can clear it, so report and stop.
- Tagline cap: one provider rejects `tagline` longer than 32 characters with HTTP 400. Shorten the tagline.

## Verify

Every candidate was rendered on identical text at identical settings and level-matched before listening. F0, spectral centroid, and high-frequency energy were compared against the real reference, with medians over at least three takes.
