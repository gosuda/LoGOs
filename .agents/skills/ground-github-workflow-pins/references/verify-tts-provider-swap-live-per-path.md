---
name: verify-tts-provider-swap-live-per-path
description: 'Use when swapping a TTS or media provider, or any binary-response HTTP API, behind an existing pipeline. One live render per distinct request-building code path before calling migration done. Not for probing whether a single parameter is honored, inert, or a time stretch. Use tts-param-inertness-probe.'
---

# Verify a provider swap with one live render per code path

A provider swap behind an existing pipeline covers TTS, speech-to-text, image generation, and any API returning binary media. The symptom that this skill is needed: the suite is green, types check, and the migration is about to be called done. Green gates prove nothing here. Mocked transports return the caller's idea of the response, and real defects ship past the full lint, type, and test suite. One live call per distinct request-building code path, not per library.

Migrations grow several places that build the same request:

| Path | Typical owner |
|---|---|
| The client class | the provider client module |
| The publisher or validator | re-derives text or hashes from recorded evidence |
| Operator scripts | audition, A/B, probes, often re-implement the POST to send literals the builder refuses |
| Resume and retake loops | mutate the payload before re-sending |

Exercising the client live and stopping is the trap. An operator script that duplicates the POST is different code against the same API and needs its own live proof.

## Procedure

1. Probe the wire contract with a raw client before writing the wrapper. Inspect bytes and do not trust docs for any of the following.
2. Check container header integrity. Streaming endpoints emit placeholder length fields. A `RIFF` size of `ffffffff` means unpatched. The consequence is silent rather than a crash: a 1.36 s file reported 89,478,485 ms.
3. Check field polymorphism. A field may accept several shapes, for example a bare ID string and an object form. Prefer the shape that keeps recorded evidence a superset of the wire body.
4. Check fail-open parsing. Send a deliberately malformed control tag. If the provider synthesizes cleanly instead of erroring, it swallows unknown input and an allowlist is required before any paid call.
5. Watch for fields the schema lacks, such as `seed`. Never record evidence the provider never received.
6. Prove any byte-level normalization. If a container header is rewritten, prove it touched no samples:
```python
diff = [i for i in range(len(raw)) if raw[i] != new[i]]
assert all(i < data_payload_start for i in diff)
assert raw[data_payload_start:] == new[data_payload_start:]
```
7. Mutation-verify the regression test after a header fix: revert the fix, confirm the test fails, restore.
8. Live-render each path in the table with one real request. Assert against an independent measurement, such as `ffprobe` duration versus the pipeline's own reader or transcription versus expected text. A self-consistent number proves nothing.
9. Sanity-check human-facing output. An operator report that dumps raw detector output is unusable. Sub-threshold sample runs inside speech produce hundreds of sub-millisecond rows that bury the one real boundary. Add a domain floor and label it, then ask whether a human could actually rule on the table.

## Delegating bulk test migration

- Brief workers to stop and report production bugs rather than patch around them. Real findings surface this way, such as a publisher calling the wrong provider's text derivation or a script whose help text contradicts its code.
- Audit deletions by comparing the test-function count before and after. Workers delete tests naming a retired contract, and the subject usually still matters and needs an equivalent asserting the new contract.

## Traps

- Live billed calls from tests: `api_key=None` falls back to the real environment key. A test constructing a client that way makes a live billed call, and a hanging test is almost always this. Delete the key env var and install a transport that raises.

## Verify

Every distinct request-building code path made one live call asserted against an independent measurement, and no path relies on mocked transport evidence.
