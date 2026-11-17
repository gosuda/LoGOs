---
name: omp-provider-plugin-gotchas
description: 'Use when building an omp custom-API streamSimple provider with wrapped fetch, AuthStorage rotation, or OAuth paste-code callback livelock. Preserve host contracts and prevent registration failures. Not for replacing bespoke key pools: use omp-provider-native-credential-migration.'
---

# Build an omp provider plugin

Read the installed `node_modules/@oh-my-pi/*` source before relying on these contracts. Host versions and line numbers move.

## Rules

- Keep development scripts in `scripts/`. Discovery imports package-root `skills/`, `commands/`, `rules/`, `prompts/`, `hooks/`, and `tools/` as capabilities at session start.
- Assert `RESERVED_PLUGIN_DIRS.filter(dir => existsSync(path.join(root, dir)))` equals `[]` when the plugin declares none of those capabilities. A misplaced capture server otherwise starts every session.
- Read `pi-coding-agent/src/discovery/omp-plugins.ts` and `pi-coding-agent/src/config/model-registry.ts`. `fetchDynamicModels` must rethrow failures, not return the static catalog.
- Returning a static catalog after failure caches it as authoritative for 24 hours. Failed discovery instead writes an empty non-authoritative `model_cache` row in `~/.omp/agent/models.db`.
- Read `pi-ai/src/utils/openai-http.ts` and `pi-utils/src/fetch-retry.ts`. The host wraps fetch in `fetchWithRetry` and owns transient retries.
- The source contract uses six attempts for 5xx, 408, 429, and transient network failures. It honors `Retry-After` up to 60 seconds and races cancellation during attempts and sleeps.
- Never add plugin transient retry loops or backoff sleeps. Nested retries multiply attempts and repeat credential rotation.
- Limit plugin responsibilities to credential resolution, header/body patching, and auth/quota rotation. Return transient responses unchanged with bodies unconsumed because the host clones and reads them.
- Rethrow network rejections for host classification. Copy upstream `retry-after` onto synthesized error responses.
- Read `pi-ai/src/auth-storage.ts` for `getOAuthAccess`, `markUsageLimitReached`, `rotateSessionCredential`, `listStoredCredentials`, and `login`. Without `oauth.getApiKey`, the raw OAuth access token becomes `streamOptions.apiKey`.
- Read `pi-ai/src/registry/oauth/types.ts` for `OAuthLoginCallbacks`. Fold its `signal` and `fetch` into every authorization, token-poll, and identity-mint dependency.
- Merge plugin and callback signals with `AbortSignal.any([...])` when both exist. Ignoring callback cancellation leaves login polling until its full deadline.

## Type and credential boundaries

- Import `Effort` as a type from `@oh-my-pi/pi-catalog/effort`. Under `verbatimModuleSyntax`, declared const-enum member access such as `Effort.High` fails with TS2748.
- Use literals such as `"high" as Effort` and `["low", "medium"] as Effort[]`. Key the wire map as `Record<Effort, string>` and derive its inverse to prevent drift.
- Type injected fetch as `FetchImpl` from `@oh-my-pi/pi-catalog/types`, not `typeof globalThis.fetch`. Bun requires `preconnect` on the latter and forces unnecessary fake construction and casts.
- Let fetch fakes accept `string | URL | Request`. `FetchImpl` makes `preconnect` optional, so an async arrow suffices.
- Enable `noUnusedLocals` and `noUnusedParameters` to catch declarations left by parallel edits.
- Thread the per-call `AbortSignal` through every network call in `resolve()`, including cache-miss mints. Production pool-level dependencies carry no signal.
- Resolve session credentials before a slash command calls `UsageProvider`, using `getOAuthAccess(PROVIDER_ID, sessionId)`. A token-less credential object silently returns `null`.
- Put credential resolution inside the fetch try/catch so its failures reach the user.
- Never expose minted keys, access tokens, `payment_method`, or capture files in logs, reports, README, tests, or git. Hash secret capture headers/fields and ignore capture output.

## Custom API registration

1. Register a private API identifier whenever `config.api` and `config.streamSimple` are both present. `ModelRegistry.registerProvider` forwards both to `registerCustomApi`.
2. Never register a `BUILTIN_API_IDS` value for a custom stream. `assertCustomApiName` throws `ConfigurationError: Cannot register custom API` because built-in names are reserved.
3. Exercise the real registry in a child process. Mocking `registerProvider` misses registration crashes, while process isolation keeps global OAuth/custom-API registries clean.

```ts
pi.registerProvider(PROVIDER_ID, { api: "myvendor-chat-completions", streamSimple: myStream, ... });
const storage = new AuthStorage(await SqliteAuthCredentialStore.open(":memory:"));
new ModelRegistry(storage, join(tmpdir(), `models-${crypto.randomUUID()}.yml`))
  .registerProvider(id, config, "test");
```

## Transport and stream construction

1. Implement transport and response-aware rotation at `ProviderConfig.streamSimple?: (model, context, options?) => AssistantMessageEventStream`. It is the only provider seam that sees responses.
2. Omit `apiKey` and `authHeader` when `streamSimple` owns authentication. `ProviderConfig.apiKey` is an environment-name or literal string, not a per-request resolver.
3. Rebuild the model with `buildModel` from `@oh-my-pi/pi-catalog/build` before delegating to a built-in transport. Custom identifiers are legal through `Api = KnownApi | (string & {})`.
4. For `openai-responses`, pass `compat: undefined` and `remoteCompaction: undefined` so catalog policy derives compatibility. A stale object spread can fail at `model.compat.officialEndpoint`.
5. For `openai-completions`, pass `compat: model.compatConfig`. Host dispatch checks `getCustomApi(model.api)` before `mapOptionsForApi`, where an unregistered identifier throws `Unhandled API in mapOptionsForApi`.

```ts
const responsesModel = buildModel({ ...model, api: "openai-responses", baseUrl, compat: undefined, remoteCompaction: undefined });
const completionsModel = buildModel({ ...model, api: "openai-completions", compat: model.compatConfig });
return streamSimple(completionsModel, context, { ...options, fetch: wrappedFetch });
```

6. Import the stream factory from its value subpath and the stream type separately. A root value import of `AssistantMessageEventStream` fails with TS1362.

```ts
import { createAssistantMessageEventStream } from "@oh-my-pi/pi-ai/utils/event-stream";
import type { AssistantMessageEventStream } from "@oh-my-pi/pi-ai";
```

7. Return the stream synchronously and run asynchronous work behind it. Push `start`, indexed content events, then exactly the terminal `done` or `error` event.
8. Use `text_start`/`text_delta`/`text_end`, `thinking_*`, and `toolcall_*` with `contentIndex`. Include final `AssistantMessage` fields `role/content/api/provider/model/usage/stopReason/timestamp` in `done`.
9. Use `error` reasons `"error" | "aborted"`. Supply token buckets and `Usage.cost: { input, output, cacheRead, cacheWrite, total }`, honestly zeroing costs when the backend reports no USD.
10. Preserve host module identity. The plugin runtime resolves `@oh-my-pi/pi-ai` from `~/.omp/plugins/node_modules`, including value subpaths.

## Credential rotation

- Capture `ExtensionContext.modelRegistry.authStorage` in a `session_start` handler when storage-backed rotation is needed.
- Resolve keys with `AuthStorage.getApiKey(provider, sessionId, opts)`. `getApiKeyForProvider` belongs to `ModelRegistry`, not `AuthStorage`.
- Use `markUsageLimitReached(provider, sessionId, { retryAfterMs, modelId, apiKey, signal })` to block the current credential. It returns `{ switched, retryAtMs? }`.
- Use `rotateSessionCredential(...)` for hard authentication failures. Inspect `listStoredCredentials` and remove through `removeCredential` when managing stored entries.
- Treat `set(provider, ApiKeyCredential[])` as whole-entry replacement, not append. Read-modify-write is necessary for appending, but must preserve non-key credential rows.
- For native resolver migration, use `omp-provider-native-credential-migration` rather than rebuilding a bespoke pool.
- Never retry after any content event has been pushed. A partial turn already exists on the wire, so emit a terminal error.
- Cap credential attempts at the number of distinct keys to prevent rotation cycles. The host still owns all transient retries.
- Classify vendor quota errors when they fall outside the built-in 429/402 classifier, such as status 400 with a quota message.

## OAuth manual entry

1. Honor caller-supplied `onManualCodeInput`. `AuthStorage.login` supports it for any provider.
2. Never cast and mutate `PASTE_CODE_LOGIN_PROVIDERS`, a `ReadonlySet` derived from static `PROVIDER_REGISTRY` entries with `pasteCodeFlow: true`.
3. Account for the TUI selector, setup wizard, and `auth-broker-cli` gating manual input on that set. Neither runtime `OAuthProviderInterface` nor `ProviderConfig.oauth` exposes that flag.
4. Synthesize manual input inside plugin `login` only when the caller lacks it and supplies `onPrompt`.

```ts
const flowCallbacks = callbacks.onManualCodeInput || !callbacks.onPrompt
  ? callbacks
  : { ...callbacks, onManualCodeInput: lateManualCodePrompt(callbacks.onPrompt, () => settled, callbacks.signal) };
```

5. Offer the prompt once, then return a promise that never settles on subsequent calls. `OAuthCallbackFlow.#waitForCallback` repeatedly races HTTP callbacks against manual input.
6. Preserve that one-shot guard on rejection or unusable input. An immediately failing prompt otherwise spins and starves the callback.
7. Avoid racing a prompt with a healthy loopback callback. Wait a grace period around 20 seconds, then stand down if login settled or aborted.

```ts
if (isSettled() || signal?.aborted) return pending;
```

8. Do not shorten the grace period to two or three seconds. Normal browser approval can take longer and would open an unnecessary prompt.
9. Account for `promptLine` restoring raw mode only through `finish()`, reached by the question callback or Ctrl-C/Esc. `runLocalLogin` calling `rl.close()` does not trigger that callback.
10. Prevent pending prompts from surviving login completion, which leaves the terminal raw.

## Live probes and test proof

1. Capture request contracts through a local stub server using the real CLI with `--base-url http://127.0.0.1:<port>`. Probe responses live rather than guessing parsers.
2. Never record real SSE responses to disk because they may contain proprietary system prompts and tokens.
3. Use `scripts/live-*.ts` probes that read stored CLI tokens in-process. Print status, content type, and body shape only: keys, value types, and lengths, never values.
4. Probe mint, catalog, and the first OAuth leg by polling once then aborting. Record the verified contract in a `local://` artifact before rebuilding guessed parsers.
5. Mutation-check each regression guard: restore the old source temporarily, run the specific test, observe failure for the stated reason, and restore the final source.
6. Do not trust string `toBe` assertions to prove one-time computation. Use a call counter or consumed `ReadableStream` body, whose second read throws in Bun.
7. Flush timer-dependent pending checks with bounded `setTimeout(resolve, 0)` turns, never a tuned sleep. `setImmediate` alone may starve timers and falsely pass broken code.
8. Expose login delay as an optional trailing parameter so pasted-code tests run in milliseconds.

## Headless commit splitting

1. When concerns share a file without a TTY, do not use `git add -p`. Construct each intermediate file from base/final slices between known anchors.
2. Stage and commit the intermediate content, then restore the final content. Verify each intermediate commit builds and tests green before continuing.
3. Alternatively filter file hunks and apply them with `git apply --cached`. Keep contract reshapes, type cutovers, and behavior fixes separate even within one test file.
4. Fold a layout correction non-interactively with `git commit --fixup=<sha>` and `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <sha>~1` when that history edit is authorized.

## Verify

Use the package check script, `bun run --cwd <pkg> check:types`, and the relevant test suite.
Run `omp plugin link .`, `omp plugin doctor`, and `omp models ls <provider>` before one real print-mode turn.
`omp models ls <provider>` needs a credential stored under that provider identifier. Print-mode `--api-key` bypasses that discovery prerequisite.
Run `omp -p --model <provider>/<model> --api-key "$(jaq -r ... auth.json)" "Reply with exactly: OK"`, keeping the token in a subshell and never echoing it.
Whitelist package files with `files: ["index.ts", "src", "README.md", "LICENSE"]` to exclude tests.
Declare `omp.extensions: ["./index.ts"]` and publish TypeScript sources directly because omp loads `.ts` files.
Inspect `npm pack --dry-run` before publication.
Finish with `omp plugin install .` and `omp models <provider> --json` against the real host, not only unit tests.
