---
name: omp-cursor-connect-unary-rpc
description: 'Use when implementing, auditing, or debugging a Cursor Connect unary RPC in oh-my-pi (GetServerConfig, GetUsableModels, bidi probes): pins the bare-message request framing, the envelope-first response decode, and the transport layout under packages/ai/src/providers/cursor/.'
---

# Cursor Connect unary framing in oh-my-pi

Grounded against the `can1357/oh-my-pi` upstream source. A wrong framing assumption here shipped a probe that could never succeed against a conforming endpoint, and no fixture caught it.

## Procedure

1. Read the in-repo precedent before writing a new call. On the request side, `packages/catalog/src/discovery/cursor.ts` builds the body with `toBinary(GetUsableModelsRequestSchema, requestPayload)`. On the response side, `decodeGetUsableModelsResponse` tries `decodeConnectUnaryBody` first, then falls back to `fromBinary(Schema, payload)`.
2. Keep the catalog discovery pool separate from the `packages/ai` pool. The separation avoids a cross-package import on purpose, so do not unify them without the maintainer's call.
3. Change protocol definitions through regeneration, because the proto is hand-rolled rather than `protoc-gen-es` output. Edit `packages/ai/src/providers/cursor/proto/*.proto`, register the file in `packages/catalog/scripts/generate-protocols.ts`, run `bun --cwd=packages/catalog run gen:proto`, and commit the regenerated `packages/catalog/src/discovery/cursor-proto.ts`. Never hand-edit the generated file.

## Rules

- Send a Connect unary request as the bare serialized message under `content-type: application/proto`, with no five-byte envelope. Streaming endpoints use the envelope grammar. Wrapping a unary request in an envelope is the defect: a conforming server may reject it, and a lenient one hides the bug.
- Decode responses envelope-first with a raw protobuf fallback, never unframed on both sides. The real Cursor server envelopes unary responses, so the request and response halves are asymmetric.
- Dispatch envelope-or-raw on byte 0. The dispatch is unambiguous, not a heuristic. Legal envelope flags are `0x00` to `0x03` (bit 0 compressed, bit 1 end-stream), which are illegal protobuf tags. Legal protobuf tags are `>= 0x08`, which would set reserved envelope flag bits. connect-go rejects any other flag byte with `protocol error: invalid envelope flags %d`.
- Negotiate streaming compression through `connect-content-encoding` / `connect-accept-encoding`, not through the plain HTTP headers.
- Decompress the EndStream envelope before parsing its JSON, because the envelope may itself be compressed.
- Keep the `grpc-status` trailer fallback on a Connect endpoint. It is a legitimate gateway-compat path, not a bug.
- Decode `grpc-message` defensively, so a malformed percent-encoding never throws away a nonzero `grpc-status`.

## Code map

| Concern | File |
|---|---|
| Frame codec | `packages/ai/src/providers/cursor/connect-frame.ts` |
| Pooled HTTP/2 | `packages/ai/src/providers/cursor/h2-pool.ts` |
| Bidi probe and HTTP/1 fallback | `packages/ai/src/providers/cursor/server-config.ts` |
| Session and rotation state | `packages/ai/src/providers/cursor/conversation-store.ts` |
| Discovery with its own local pool | `packages/catalog/src/discovery/cursor.ts` |

## Traps

- Proxy. Any direct fetch must resolve `getProxyForUrl("cursor", url)`, the same helper the pooled path uses. A probe that skips it dies exactly in the proxy environments it was meant to rescue.
- Shared in-flight coalescing. Give a fetch shared by waiters its own cancellation. Binding it to the first caller's `AbortSignal` lets one cancellation poison the survivors, and the poisoned verdict gets cached.
- Unbounded handshakes. Bound session establishment with a deadline independent of the optional caller signal, or one stalled handshake wedges every later request sharing the pool key. Bun cannot destroy a stalled peer socket (`ERR_HTTP2_NO_SOCKET_MANIPULATION`). Assert teardown through settlement, an emptied `connecting` reservation, and a reconnect.
- Leaking proxy tests. `getProxyForUrl` memoizes per provider id in a module-level `Map`. A test that touches proxy env must snapshot and restore `PI_PROXY_CURSOR`, `PI_PROXY`, `NO_PROXY`, `no_proxy`, and call `__resetProxyCache()` on both sides. Otherwise it poisons whichever sibling file lands in the same Bun worker.

## Verify

Run `bun test` on these files together, because separately-verified slices have passed alone and failed combined:

```
packages/ai/test/cursor-server-config.test.ts
packages/ai/test/cursor-h2-pool.test.ts
packages/ai/test/cursor-http1-fallback.test.ts
packages/ai/test/cursor-transport-lifecycle.test.ts
packages/ai/test/cursor-transport-e2e.test.ts
packages/catalog/test/cursor-discovery.test.ts
```

Then run `bun run --cwd packages/ai check:types` and the same for `packages/catalog`. Never `tsc`.

The HTTP/1 bidi fallback triggers only on an authoritative `FORCE_BIDI_DISABLED`, which no test account reports, so it ships fixture-proven only. State that plainly rather than implying live coverage.
