---
name: cartesia-voice-recast-trial
description: 'Use when a committed TTS voice cast is rejected by ear and must be recast from reference recordings via private reference-conditioned clones, STT-verified spoken text, and blind level-matched auditions with a human listening gate.'
---

# Cartesia Voice Recast Trial (reference-conditioned, blind)

Use when a committed TTS voice cast is rejected by ear and must be re-grounded on reference recordings. Core rule: the user's ear is the only selection gate. Scalar metrics (duration, syl/s distance-to-target, loss scores) are evidence, never the pick. A prior duration-nearest-target pick was rejected outright by the user.

## 1. Ground the references first (STT-verify everything)

- Printed/published text is NOT spoken text. Run STT on every reference clip before using its transcript: item numbers are spoken ("1번,"), grouped announcements change spoken order (notice line first, then title), digits may be verbalized.
- Files often open with a vendor cue/ident block (~0.9-1.4 s). Exclude it structurally; label it "cue/ident block, identity unresolved": spectral evidence alone cannot prove music vs speech.
- One identity = one reference year/folder. Never mix years or speakers into one clone. Check whether folder year = administration year vs exam 학년도 and record the mapping.
- Select conditioning clips: narrator-only, single speaker, complete utterances, no music, ≤ vendor max (Cartesia Sonic: 60 s), dry (pause floors well below speech level).

## 2. Build the trial (bounded, paid-safe)

- One private clone per identity: deterministic name `<project>-<trial>-<year>-<sha12-of-source>` for idempotent recovery; `find_owned_voice` by name before any POST; never delete provider voices.
- Clone with the correct `language` code (copying an English cast script hardcodes `"en"`); Korean narrator conditioning rides SSML (`<speed ratio="0.6"/>`), NOT `generation_config.speed`.
- Controls = STT-verified spoken texts, production-identical conditioning, including one deployment-check text (the real production opening) and held-out prompts sharing no text with conditioning clips (else you measure content memory, not voice).
- Blind the labels: shuffle A/B/C assignment over identities; keep the mapping only in a 0600 input file.
- Paid-call safety: persist evidence as `pending` BEFORE each POST, complete after atomic WAV install; on resume reuse only when request_sha256 AND wav_sha256 both match; ambiguous or mismatched → fail closed with operator instructions. Never retry a POST automatically.
- Level-match comparison copies (gain-only loudnorm to one LUFS, frame-count equality enforced) so loudness feel can't sway the listener.

## 3. Human gate and cutover

- Produce a listening sheet: per control row, real reference first, then A/B/C level-matched files, absolute paths, what to judge by ear (timbre vs real announcer, number/title clarity, artifacts, pacing).
- Unblind ONLY after the user picks; reject-all → second candidate per identity from alternate clean clips, same protocol.
- Cutover binds the user-picked voice ID from trial state, never a secondhand/relayed ID, and beware prior cast artifacts recommending the rejected voice (they read as authoritative).
- Swap the ID in the voice-cast module, update its docstring + cast ADR evidence, run the affected unit suites; full re-render only on explicit user go.

## Failure modes seen

- Advisor claims about in-flight agents/stale code: verify against the tree (hub roster, git status, grep) before acting; most were false or stale.
- Reading a routed synthesis method and fearing it ignores an injected voice: check whether voice resolution reads the constructor-injected mapping before assuming the default cast leaks in; confirm with distinct per-voice render durations.
- Surgical line-range edits on small owned artifacts: one clean overwrite beats three patch rounds.
