---
name: omp-muse-code-plugin-workflow
description: 'Use when working on `~/odin/oh-my-pi-plugin-muse-code` (Meta Muse Code provider plugin): live-verified wire contract (key mint, model catalog, subs_usage), gates and live probes, and the plugin-authoring traps: reserved `tools/` dir, `FetchImpl` typing for injected fetch, `OAuthController` signal and fetch folding, const-enum `Effort`, per-commit isolated verification.'
---

# Muse Code plugin workflow

Repo `~/odin/oh-my-pi-plugin-muse-code`, provider id `muse`, private api id `meta-muse-responses`. `streamSimple` rebuilds each model onto the host's `openai-responses` transport via `buildModel` (`@oh-my-pi/pi-catalog/build`) with `compat: undefined` and `remoteCompaction: undefined`. It then injects a wrapped fetch that mints and rotates credentials.

## Procedure

1. `bunx tsc --noEmit -p tsconfig.json`. `noUnusedLocals` and `noUnusedParameters` are on, so zero output lines means clean.
2. `bun test` over all files.
3. Run the live probes, printing no secrets, because they read the muse CLI token in-process from `~/.config/muse/auth.json`:

- `bun scripts/live-probe.ts` shows the mint shape plus the `subs_usage` block.
- `bun scripts/live-models.ts` shows the mapped catalog through `fetchMuseModels`.
- `bun scripts/live-device-flow.ts` runs the device-flow first leg and aborts after the first poll.
- Live turn: `omp -p --model muse/muse-spark-1.3-contributor --api-key "$(jaq -r '.providers.meta.access_token' ~/.config/muse/auth.json)" "Reply with exactly the two words: MUSE OK"`

4. Inspect discovery state in `~/.omp/agent/models.db` table `model_cache` (`provider_id`, `updated_at`, `authoritative`). Force a refresh with `omp models refresh muse`. Plugin warnings land in `~/.omp/logs/omp.<date>.<pid>.log` as `muse: live model discovery failed`.

## Live-verified contract

- Auth (verified on a real account): `https://auth.meta.com` device flow (`/oidc/device/authorization/`, `/oidc/device/token/`), form-encoded. `slow_down` was observed on the second poll (interval 5s to 10s). Grants carry no `expires_in` and no refresh token, so store them as non-expiring and let the auth ladder handle rejection.
- Mint: `POST https://api.meta.ai/muse-code/key` with `authorization: Bearer <oauth access token>`, `content-type: application/json`, and body `{}`. A bodiless POST is rejected with 400 `Request body is required but was empty or null`. The response carries `api_key` (48 chars, the model-API bearer), `base_url` (`https://api.meta.ai/v1`), subscription flags, `user_email`, `user_full_name`, `subs_tier_id/name`, and `payment_method`. `payment_method` is card brand with last4: type it, never surface it.
- `subs_usage` reports `{ window: { used_percent, window_duration_mins: 300, resets_at (epoch s) }, weekly: { used_percent, resets_at }, tier }`.
- Catalog: `GET https://api.meta.ai/muse-code/models` with the MINTED key returns `{ object: "list", data: [ { id, object, created, owned_by, metadata: { "muse-code": { name, family, release_date, is_hidden, attachment, reasoning, temperature, tool_call, modalities: { input, output }, limit: { context: 1007997, output: 128000 }, options: { reasoningEffort: "high", forceReasoning: true, include: ["reasoning.encrypted_content"], temperature, top_p }, variants: { minimal, low, medium, high, xhigh } } } } ] }`.
- `GET /v1/models` returns bare entries without `metadata`, so drop them. Four ids: `muse-spark-1.2`, `muse-spark-1.2-contributor`, `muse-spark-1.3`, `muse-spark-1.3-contributor`.
- Efforts: wire `minimal|low|medium|high|xhigh|ultra`, thinking-off maps to `none`, and `ultra` maps to omp `max`. Derive the inverse map from `EFFORT_WIRE` in `src/config.ts`, and never hand-write it.

## Traps

- `tools/` (also `hooks/`, `commands/`, `skills/`, `rules/`) is a reserved plugin capability dir. The host's `discovery/omp-plugins.ts` loads every `tools/*.ts` as a custom tool at session start. Dev scripts live under `scripts/`, and `test/wiring.test.ts` pins the reserved dirs absent.
- Type an injectable fetch as `FetchImpl` from `@oh-my-pi/pi-catalog/types` (optional `preconnect`), never `typeof globalThis.fetch`. Bun's fetch requires `preconnect`, which forces `Object.assign(fake, { preconnect })` in every test. Give fake arrows an explicit `: Promise<Response>` return type, because otherwise TS binds undici-types' Response and reports `Property 'textStream' is missing`.
- `OAuthLoginCallbacks` extends `OAuthController`, which carries `signal` and `fetch`. A plugin `login` must fold them into its deps with `AbortSignal.any([deps.signal, callbacks.signal].filter(defined))` and `fetch: deps.fetch ?? callbacks.fetch`, or host cancel is ignored.
- `Effort` is an ambient const enum. Under `verbatimModuleSyntax` use `import type { Effort }` and string-literal casts (`"high" as Effort`), never `Effort.High`.
- `OAuthLoginIdentity` is exported from the `@oh-my-pi/pi-ai` root (auth-storage), not `registry/oauth/types`. `ctx.ui.input` returns `string | undefined`, so `onPrompt` must throw on `undefined`.
- Every host entry point hands the plugin the resolved credential string (`apiKey` to `streamSimple`/`fetchDynamicModels`, `params.credential.accessToken` to usage). `omp models` never fires `session_start`, so the account pool must resolve from that token. `AuthStorage` is optional (rotation, refresh, listing only).
- Parallel slices share `src/types.ts`. When a commit swallows a sibling's hunks, rebuild intermediate file variants by slicing sections in `eval`. Land with `git commit --fixup=<sha>` plus `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <sha>~1`, then prove each commit alone. Proving alone: save the working tree, run `git checkout -q <ref> -- . && bunx tsc --noEmit -p tsconfig.json && bun test`, run `git checkout -q HEAD -- .`, and restore the tree.
- A hand-written `meta-muse` provider (openai-completions) also exists in `~/.omp/agent/models.yml` and is unrelated to the plugin's `muse` provider. Do not confuse the two.

## Verify

`bunx tsc --noEmit -p tsconfig.json` prints nothing, `bun test` is green, and the live turn replies exactly `MUSE OK`.
