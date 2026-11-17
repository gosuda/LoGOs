---
name: omp-provider-native-credential-migration
description: 'Use when an omp provider extension keeps its own credential layer, such as an `AuthStorage.set` key pool or a bespoke `/keys` command, and must migrate to native `/login`, `/logout`, and `ApiKeyResolver`.'
---

# Migrate a provider extension to native credentials

The trigger is an `auth.set()` key pool, a bespoke `/keys` command, or `streamSimple` plus `authStorage.getApiKey()`. `AuthStorage.set(provider, entry)` replaces the whole entry, so a pool-append from api_key rows calls only `set()` and deletes every non-api_key row.

## Procedure

1. Delete the hand-rolled pool and the bespoke `/keys` command: the pool must go, not be rewritten.
2. Map each credential need to its native path:

   | Need | Native path |
   |---|---|
   | Add key | `/login` then `upsertAuthCredentialForProvider` appends a new key and updates an identical one in place (exact key equality) |
   | List or remove | `/logout` builds from `getOAuthProviders()` filtered by `authStorage.has(id)`, rows labelled `API key #<id>` with active first |
   | Pick or rotate bearer | `AuthStorage.resolver(provider, { sessionId, modelId })` returns an `ApiKeyResolver` implementing the a/b/c policy |
   | Session identity | `ctx.sessionManager.getSessionId()` from the read-only session manager |

3. Keep `oauth` in `pi.registerProvider(id, { oauth })` so the provider stays listed in `getOAuthProviders()`.
4. Delete the dead `typeof options.apiKey === "string"` branch. omp passes `getApiKey: requestModel => modelRegistry.resolver(...)`, so `options.apiKey` is a function, and `--api-key` already exists upstream as `setRuntimeApiKey` with no fallback needed:

   ```ts
   import { AUTH_RETRY_STEPS, isApiKeyResolver, resolveApiKeyOnce } from "@oh-my-pi/pi-ai";
   import type { ApiKey, ApiKeyResolver } from "@oh-my-pi/pi-ai";

   function keyResolver(apiKey, auth, modelId, sessionId): ApiKeyResolver | undefined {
       if (isApiKeyResolver(apiKey)) return apiKey;
       if (typeof apiKey === "string" && apiKey !== "") return () => apiKey;
       return auth?.resolver(PROVIDER_ID, { sessionId, modelId });
   }
   ```

5. Import the auth helpers from the `@oh-my-pi/pi-ai` root, whose `index.ts` re-exports `./auth-retry`: `ApiKey`, `ApiKeyResolver`, `ApiKeyResolveContext`, `isApiKeyResolver`, `resolveApiKeyOnce`, `AUTH_RETRY_STEPS`.
6. Resolve once before the retry loop. Re-reading per retry makes transient throttling consume a rotation, so for rate-limit and retryable 5xx back off and `continue` with the same key.
7. Bound the auth walk by `AUTH_RETRY_STEPS`, not a local boolean. `[false, true]` means step (b) refreshes the same credential and step (c) rotates to a sibling:

   ```ts
   const nextAuthKey = async (error: unknown, previousKey: string) => {
       while (authStep < AUTH_RETRY_STEPS.length) {
           const lastChance = AUTH_RETRY_STEPS[authStep] ?? true;
           authStep += 1;
           const next = await resolver({ lastChance, error, previousKey, signal });
           if (next !== undefined && next !== previousKey) return next;
       }
       return undefined;
   };
   ```

8. Do not use `lastChance` after `markUsageLimitReached`. The `createApiKeyResolver` lastChance branch calls `rotateSessionCredential`, which for a usage-limit error delegates back into `markUsageLimitReached` and causes a second rotation. Re-resolve with `resolveApiKeyOnce`, never `lastChance`:

   ```ts
   const next = await resolveApiKeyOnce(resolver, signal);
   if (next !== undefined && next !== key) { key = next; continue; }
   ```

9. Drop any direct `rotateSessionCredential` call, since step (c) performs it and a direct call double-rotates and skips a key.
10. In the 401 branch call `nextAuthKey(body, key)`, retry on a different bearer, and fail terminally otherwise.
11. Never mint a `randomUUID()`. Read `ctx.sessionManager.getSessionId()` per request and use `|| undefined` so the AuthStorage sticky key stays absent rather than `""`.
12. Keep `markUsageLimitReached`. Only the plugin can read its vendor reset window, and the call records the window while moving the sticky pointer.
13. Update the README in the same change. Remove sections for the deleted command and prose claiming `getApiKey` resolves keys, and add a `/logout` section so users can list and remove keys.

## Test seam

- A `stubAuthStorage` with only `getApiKey`, `markUsageLimitReached`, `rotateSessionCredential`, and `listStoredCredentials` throws `auth.resolver is not a function` on switch. Add a `resolver` mirroring `createApiKeyResolver`:

  ```ts
  resolver: (): ApiKeyResolver => async ({ lastChance, error, previousKey, signal }) => {
      if (error !== undefined && lastChance) {
          await base.rotateSessionCredential(PROVIDER_ID, undefined, { error, apiKey: previousKey, signal });
      }
      return base.getApiKey(PROVIDER_ID, undefined);
  },
  ```

- An ordered-keys `getApiKey` stub keeps pre-existing quota, exhaustion, and rate-limit tests passing. Apply the same fix to any `AuthStorage` stub reached only through `getApiKey`.
- `ProviderConfig` is exported from `@oh-my-pi/pi-coding-agent`, not `pi-ai`. `AuthApiKeyOptions` is unexported, so pass object literals.
- Assert the 401 path records `[{lastChance:false, previousKey:undefined}, {lastChance:false, previousKey:K1}, {lastChance:true, previousKey:K1}]`.
- For a fake `ExtensionAPI`, use a narrow interface (`on`, `registerProvider`, `registerCommand`) and a single cast (`base as ExtensionAPI`). Avoid `as unknown as T`.

## Verify

1. `bun run typecheck && bun test` passes, running `bun test` and `bun run typecheck` separately when the combined command masks a failure.
2. `grep -rn "cc-keys\|readPool\|appendKey\|removeKeyAt\|auth.set(\|getApiKey(" --include=*.ts .` returns zero production hits.
3. `cd /tmp && omp -e /abs/path/to/index.ts --no-extensions models list | grep <provider-id>` prints `<provider-id> (<n>)` when registration works.
4. The interactive pass cannot be automated and must not be skipped. With two real keys, `/login` twice shows two in `/logout`, and re-login of a stored key still shows two through in-place upsert. Removing one leaves one. Report as unverified until a human runs it.
