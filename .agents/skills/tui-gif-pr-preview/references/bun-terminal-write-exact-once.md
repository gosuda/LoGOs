---
name: bun-terminal-write-exact-once
description: 'Use when a Bun PTY wrapper interprets `Terminal.write()` return values or adds backpressure retries: short or zero returns still queue and copy the full argument, so manual retries duplicate bytes and reorder later writes. Not for diagnostic PTY harnesses without a write-semantics question.'
---

# Bun Terminal write semantics

For Bun 1.3.14, a non-throwing `Terminal.write(data)` queues and copies the complete argument even when it returns a short positive value or zero. The return reports synchronous flush progress, not an accepted prefix.

## Procedure

1. Call `Terminal.write` exactly once per non-empty logical write. Do not retry a suffix, and do not retry a zero-progress chunk. Manual retries duplicate already accepted bytes and can reorder later writes.
2. Keep any existing closed-terminal or error handling required by the surrounding lifecycle. Do not silently broaden error swallowing.

```ts
function writeTerminal(terminal: Bun.Terminal, data: string | Uint8Array): void {
	if (terminal.closed || data.length === 0) return;
	void terminal.write(data);
}
```

## Empirical probe

1. Spawn a PTY child that prints `READY`, pauses reads long enough to create backpressure, then reads until an `END` marker.
2. Submit at least eight deterministic 256 KiB chunks immediately.
3. Record every `Terminal.write` return. Expect short positives and zeros under pressure.
4. Have the child report received length and SHA-256.
5. Confirm the child received the exact concatenated payload despite short and zero returns.
6. Re-run a diagnostic variant that retries reported suffixes or zero-return chunks. It should produce length inflation or a hash mismatch, proving retries corrupt the stream.

## Regression test

- use a delayed reader and multiple chunks so the zero and short path is exercised.
- assert exact total length and SHA-256, not merely completion.
- mutate caller-owned buffers immediately after submission and still expect the original hash, proving ownership isolation.
- run repeatedly to expose timing flakes.

## Mutation proof

1. Temporarily change the implementation to call `write(data)` again when the first return is `<= 0`.
2. Confirm the exact-length and hash regression test fails.
3. Restore the exact-once implementation and re-run the same test green before continuing.
4. A byte-dropping mutation that survives means the test did not create real backpressure. Strengthen the delayed-reader and multi-chunk witness rather than certifying the test.

## Traps

- Length inflation or hash mismatch in the probe: a retry loop re-submitted accepted bytes. Remove the retry and call `Terminal.write` once per logical write.

## Verify

The exact-length and SHA-256 regression test passes with the exact-once implementation and fails under the retry mutation.
