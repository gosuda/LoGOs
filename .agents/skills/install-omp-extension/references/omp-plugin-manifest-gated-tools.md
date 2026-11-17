---
name: omp-plugin-manifest-gated-tools
description: 'Use when adding optional TUI-toggleable tools to an oh-my-pi plugin through `omp.settings` in package.json, gating `registerTool` on `getPluginSettings` with test stubs and a real-host loader smoke.'
---

# Manifest-gated tools in an omp plugin

Manifest settings make a plugin's tools individually switchable from `/settings` under Plugins. A disabled capability registers nothing, so it costs no tokens in the tool list.

## Procedure

1. Declare each toggle in `package.json` beside `omp.extensions`:

   ```json
   "omp": {
     "extensions": ["./src/index.ts"],
     "settings": {
       "my_tool": { "type": "boolean", "default": true, "description": "..." }
     }
   }
   ```

   The schema type is `Record<string, PluginSettingSchema>` from `@oh-my-pi/pi-coding-agent/extensibility/plugins/types`, covering `boolean`, `string`, `number`, and `enum` with optional `description`, `secret`, `env`.

2. Move the import into `peerDependencies` and keep the devDependency pin when the plugin newly imports a runtime value from `@oh-my-pi/pi-coding-agent` that was previously type-only.
3. Read settings through `getPluginSettings(pluginName, cwd)` from `@oh-my-pi/pi-coding-agent/extensibility/plugins/loader`. It merges global and project settings but does not apply manifest defaults, so absent keys come back missing.
4. Supply the fallback as a pure function so it stays testable, and gate registration on it:

   ```ts
   export function selectCapabilities(raw: Record<string, unknown>): Record<Key, boolean> { /* typeof value === "boolean" ? value : DEFAULTS[key] */ }
   export function registerCapabilityTools(pi: ExtensionAPI, enabled: Record<Key, boolean>): void { /* if (enabled.x) pi.registerTool(createX(pi)); */ }

   export default async function plugin(pi: ExtensionAPI): Promise<void> {
     // ... provider registration first
     const raw = await getPluginSettings(PACKAGE_NAME, process.cwd()).catch(() => ({}) as Record<string, unknown>);
     registerCapabilityTools(pi, selectCapabilities(raw));
   }
   ```

5. Make the factory `async`, because the extension loader awaits it.
6. Keep the `.catch`, because `omp -e src/index.ts` has no plugin runtime config and must fall back to defaults rather than throw.
7. Remember that settings are read once at load. A toggle takes effect at next start or `/reload-plugins`, which is inherent to registering nothing for a disabled capability.
8. One tool may be `loadMode: "essential"` to stay top-level. Extension tools otherwise default to `"discoverable"`.

## Traps

- `/plugins` cannot render setting rows, since its `handleTui` prints a text list only. An extension cannot register its own `plugins` command, because `runner.getRegisteredCommands` drops any name in `BUILTIN_SLASH_COMMAND_RESERVED_NAMES` (`extensibility/extensions/runner.ts`). Rows appear only under `/settings` Plugins or via `omp plugin config <pkg> set <key> <value>`. Do not attempt it from the plugin.
- Project overrides use a fixed directory, not `PI_CONFIG_DIR`: `loadProjectOverrides` reads `<cwd>/.omp/plugin-overrides.json` then `.pi/`, with shape `{ "settings": { "<pkg-name>": { "<key>": value } } }`.
- Credentials resolve per provider through `ctx.modelRegistry.getApiKeyForProvider(providerId, undefined, { forceRefresh })`. Never branch on `ctx.model`, so tools work under any session model.
- A shared retry deadline masks the real error. One `AbortSignal.any` built outside the retry closure lets a slow first attempt spend the whole budget, so the retry aborts instantly. Build the signal per attempt, and test by asserting the two captured signals are distinct objects rather than sleeping.
- `status in RECORD` matches `"constructor"` and `"toString"` through the prototype chain. Use `RECORD[key] === true`.

## Test stubs

- Stub `ExtensionAPI` with the typebox shim and logger:

  ```ts
  import * as typebox from "@oh-my-pi/pi-coding-agent/extensibility/legacy-typebox";
  import { logger } from "@oh-my-pi/pi-utils";

  const api = { typebox, logger } satisfies Partial<ExtensionAPI> as ExtensionAPI;
  ```

- `pi.typebox` is the shim at `extensibility/legacy-typebox`, exported through the `./extensibility/*` subpath.
- `registerTool` is generic (`<TParams extends TSchema>`), so an arrow annotated `(tool: ToolDefinition) => void` fails assignability. Use method shorthand inside a `Partial<ExtensionAPI>` literal and let contextual typing supply the generic.
- For `ExtensionContext`, declare a narrow structural interface covering only what the tools touch (`cwd`, `modelRegistry.getApiKeyForProvider` with the exact signature). `ExtensionContext` is assignable to it, so `ctx as ExtensionContext` is a single legal cast with no `as unknown as`.
- A `package.json` JSON import widens literals to `string`, so `PluginSettingSchema` annotations fail. Assert the manifest shape at runtime and pin manifest `default` against the code `DEFAULTS`, since they are two copies of one truth.

## Verify

1. Spawn the harness with a config root that cannot exist, for example `PI_CONFIG_DIR` set to `.omp-test-${crypto.randomUUID()}`. A harness that loads the real plugin otherwise reads the developer's `~/.omp` settings and produces nondeterministic assertions. Every capability then falls back to its manifest default.
2. Prove the real wiring with a throwaway script run from the repo root. Write a genuine `.omp/plugin-overrides.json`, call the real `getPluginSettings` and the real default export, and record which tool names register. Re-`import` with a distinct query string per case, because the loader memoizes config reads.
3. Expect no overrides to give defaults only, all-on to give every tool, and primary-off to give none. Refuse to run when `.omp/plugin-overrides.json` already exists, and delete it in a `finally`.
4. Mutation-check each new guard: revert the fix, run the single test by name and watch it fail, restore, and re-run the suite.
