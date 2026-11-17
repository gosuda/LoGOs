---
name: normalize-streaming-wav-placeholder-header
description: 'Use when a streamed audio WAV fails a strict canonical-WAV validator with an absurd declared size, or before trusting any streamed RIFF. Rewrites the two placeholder length fields without touching a sample. Not for auditing a whole provider migration. Use verify-tts-provider-swap-live-per-path.'
---

# Normalize a streaming WAV placeholder header

A writer that streams cannot know the total RIFF size or the `data` chunk size up front. It therefore emits a placeholder and never seeks back. Tolerant decoders and players such as ffmpeg ignore this. Strict canonical-WAV validators, such as Python's `wave` module, reject it, and the failure is silent rather than a crash.

## Procedure

1. Confirm the placeholder before fixing. Fetch the probe to a local path and inspect the first 64 bytes with a hex tool such as `xxd`:
```bash
curl -s ... -o probe.wav && xxd -l 64 probe.wav
# 00000000: 5249 4646 ffff ffff 5741 5645 666d 7420  RIFF....WAVEfmt
```
2. Require `RIFF` followed by the placeholder value. Bytes that are not `RIFF`/`WAVE` are a different problem, so fail closed.
3. Rewrite exactly two 4-byte little-endian length fields after streaming and before validation. Never touch a sample:
```python
def _finalize_streaming_wav_header(wav_path: Path, label: str) -> None:
    raw = bytearray(wav_path.read_bytes())
    if len(raw) < 12 or bytes(raw[0:4]) != b"RIFF" or bytes(raw[8:12]) != b"WAVE":
        raise RuntimeError(f"non-RIFF WAVE body for {label}")
    offset = 12
    while offset + 8 <= len(raw):
        chunk_id = bytes(raw[offset : offset + 4])
        declared = int.from_bytes(raw[offset + 4 : offset + 8], "little")
        payload_start = offset + 8
        if chunk_id == b"data":
            actual = len(raw) - payload_start
            if declared == actual:
                return                      # already well-formed
            raw[offset + 4 : offset + 8] = actual.to_bytes(4, "little")
            raw[4:8] = (len(raw) - 8).to_bytes(4, "little")
            wav_path.write_bytes(bytes(raw))
            return
        if declared > len(raw) - payload_start:
            raise RuntimeError(f"chunk {chunk_id!r} declares an impossible size for {label}")
        offset = payload_start + declared + (declared % 2)   # chunks are word-aligned
    raise RuntimeError(f"no data chunk for {label}")
```
4. Walk the chunks rather than hardcoding an offset. Real responses carry a `LIST`/`INFO` chunk between `fmt ` and `data`, so the data offset is not fixed.
5. Fail closed when a placeholder size appears on a chunk before `data`. The layout is unwalkable there, and guessing where audio starts is never acceptable.
6. Prove the rewrite changed no audio. This matters when a project forbids editing synthesized speech, where container normalization is allowed and a sample edit is not:
```python
assert len(new) == len(raw)
changed = [i for i in range(len(raw)) if raw[i] != new[i]]
# walk chunks to find data_start, then:
assert all(i < data_start for i in changed)
assert raw[data_start:] == new[data_start:]
```
7. Expect roughly 6 changed bytes, all below the data payload.
8. Pin the fix with a mutation-verified test. Build a fixture with real PCM behind placeholder length fields and run it through the client. Assert the installed file's trailing bytes equal the input PCM exactly. Assert also that a strict reader accepts the file.
9. Verify the test is load-bearing. Replace the finalize call with `pass`, confirm the test fails with the declared-size error, restore, and confirm it passes again. A test that passes both ways proves nothing.
10. Add a non-RIFF body case asserting the fail-closed path, so a truncated or HTML error body cannot slip through as audio.

## Traps

- Green unit tests on a placeholder header: mocked transports return whatever bytes the fixture author wrote, usually a well-formed WAV. Only a live call reveals the placeholder.
- Unchecked container after integration: run one real synthesis end to end before declaring a provider integration done, and check the container with `ffprobe -v error -show_entries stream=codec_name,sample_rate,channels`.

## Verify

One live render passes the strict validator. The byte-level proof shows changes only below the data payload. The mutation check flips the test red and then green.
