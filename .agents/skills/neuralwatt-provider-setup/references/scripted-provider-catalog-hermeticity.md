---
name: scripted-provider-catalog-hermeticity
description: Diagnose agent wire tests whose scripted inference still performs live model discovery during session opening.
---

# Isolate catalog discovery in scripted-provider tests

Use when tests configure scripted inference but session/open, session/new, or an HTTP request stalls before returning its first response.

## Diagnose before changing timeouts

1. Retain the exact failing test, awaited reply ID, and unfiltered exit status. A serial pass does not prove parallel safety.
2. Trace session opening through default-route resolution and provider catalog loading. Scripted turn execution may not replace catalog discovery.
3. Inspect the fixture's captured environment. A fake API key can activate real discovery against a vendor's default URL. Never use a real credential to repair this fixture.
4. Check history before attributing the failure to a recent patch. A nearby alias-resolution change may merely reuse an existing catalog call.

## Repair the fixture boundary

- Keep the real Host and protocol path. Serve catalog requests on an ephemeral loopback listener owned by the fixture.
- Put the loopback base URL in the existing configuration defaults layer. Let explicit test configuration override it. Do not detect TOML tables with substring searches or append duplicate tables.
- Match the intended catalog contract. A successful catalog response can make unlisted model IDs invalid; include the models the fixture actually uses. Do not substitute synthetic routes merely to bypass the discovery behavior under test.
- Serialize catalog rows with the existing JSON library, including any supplied model ID.
- Give accept and connection tasks an owner. Drain completed connection tasks and cancel remaining work when the fixture drops.
- Find every fixture constructor before adding a lifetime field. Specialized catalog tests may already own an external listener and must not acquire a redundant server.

## Verification

Run the original parallel suite with unchanged timeouts and normal test concurrency. Also exercise explicit provider-endpoint overrides. Keep the failed run as negative evidence. Do not call the repair complete from a serial rerun or a larger deadline.

In a dal-wire repair, this traced first-reply timeouts to fake OpenAI credentials activating live `/models` requests despite scripted inference. A loopback catalog in the configuration defaults layer preserved custom endpoints and allowed all 269 tests to pass in parallel. The reusable lesson is the separate discovery boundary, not a particular test count or model roster.
