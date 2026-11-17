---
name: recover-audio-asset-provenance
description: 'Use when a committed audio clip cut from a larger source recording has no recorded source interval, or re-extraction fails to reproduce the committed bytes and the documented interval must be verified. Cross-correlates instead of hashing. Not for detecting music beds before cloning. Use cast-tts-clone-from-broadcast-reference.'
---

# Recover audio asset provenance by cross-correlation

A repo commits derived audio assets, such as cue sounds, SFX, and sample clips, cut from a larger source recording. Byte hashes are the wrong test for provenance. Re-extracting a documented interval with a different decoder version does not reproduce the committed bytes. MP3 decoder priming shifts the output by a few samples, and resampler differences change low-order bits. A hash mismatch therefore proves nothing. Measure alignment instead: cross-correlate committed against re-extracted to find the best lag, then re-compare after shifting by that lag. Correlation above 0.98 with a positive diff-SNR at a lag of a few samples means the interval is correct and the difference is decoder noise. Real content drift shows low correlation at every lag.

## Procedure

1. Verify a documented interval by comparing at the best lag:
```python
import numpy as np

def best_lag(a, b, search=5000):
    n = min(len(a), len(b))
    A = a[:n] - a[:n].mean()
    B = b[:n] - b[:n].mean()
    L = 1 << int(np.ceil(np.log2(2 * n)))
    cc = np.fft.irfft(np.fft.rfft(A, L) * np.conj(np.fft.rfft(B, L)), L)
    cc = np.concatenate([cc[-search:], cc[:search + 1]])
    return np.arange(-search, search + 1)[np.argmax(cc)]
```
2. Locate an unknown source interval with normalized cross-correlation of the asset as the needle against each candidate source as the haystack. Normalize by local energy or loud passages win regardless of match quality:
```python
def find(needle, hay):
    n = needle - needle.mean()
    h = hay - hay.mean()
    L = 1 << int(np.ceil(np.log2(len(h) + len(n))))
    cc = np.fft.irfft(np.fft.rfft(h, L) * np.conj(np.fft.rfft(n, L)), L)
    cc = cc[:len(h) - len(n) + 1]
    energy = np.sqrt(np.convolve(h ** 2, np.ones(len(n)), "valid"))
    score = cc / (energy * np.sqrt((n ** 2).sum()) + 1e-9)
    i = int(np.argmax(score))
    return i, float(score[i])
```
3. Run the search in two stages or it will not finish. Full-rate correlation across a whole corpus times out. Search at 4 kHz to find the coarse hit. Refine at the real rate inside a narrow window around the coarse hit, spanning plus or minus 1.5 s plus the asset duration.
4. Decode to mono at the search rate with a decoder or resampler such as `ffmpeg -ac 1 -ar <rate>`. Use `-ss`/`-to` on the refine pass so only seconds decode rather than minutes.
5. Treat a score above 0.99 as a true match. Guess the likely source first from the asset's role instead of scanning everything. An opening chime lives in the opening file, and an inter-question cue lives at the end of a question file.
6. Record what was found. Write the interval, the source path, the source SHA-256, and the asset SHA-256 into the provenance file. Record the correlation score as the evidence the interval is right, because the next re-extraction will fail the byte check too.
7. Recompute asset hashes from the files actually produced when the repo re-encodes assets at a new sample rate. Never predict a hash.

## Traps

- Hidden provenance files: check the package directory, not just the repo root.
- Duration-pinned assets: an asset whose duration is exact-checked by a validator constrains re-extraction, and the interval must reproduce the pinned duration in ms.
- Contaminated candidate source: verify a source is clean before cloning or re-cutting from it. A continuous music bed shows up as a noise floor that never drops. Its dynamic range stays under roughly 10 dB across a window that should contain pauses.

## Verify

The documented interval re-extracts to bytes matching at the measured lag with correlation above the threshold. The unknown interval is recorded with source path, hashes, and correlation score in the provenance file.
