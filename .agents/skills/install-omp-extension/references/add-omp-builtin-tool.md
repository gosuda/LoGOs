---
name: add-omp-builtin-tool
description: 'Use when adding a first-party built-in tool to oh-my-pi `packages/coding-agent/src/tools/` (BUILTIN_TOOLS wiring, native pi-ast/pi-natives extractor, or the `Cannot access ''*ToolRenderer'' before initialization` cycle). Covers schema, wiring, renderer, tests, and verify for the whole tool. Not for slash commands: use `add-coding-agent-slash-command`.'
---

# Adding a built-in tool to oh-my-pi coding-agent

## Procedure

1. Create `src/tools/<name>.ts`: mirror `ast-grep.ts` (read-only, scope, renderer) or `ast-edit.ts` (two-phase).
2. Export `class <Name>Tool implements AgentTool<typeof schema, <Name>ToolDetails>` and `export const <name>ToolRenderer`. Schema uses `z`/`zod/v4` with `strict = true`.
3. Metadata: `name`, `label`, `summary` (non-empty, required for `discoverable`), `loadMode = "discoverable" as const`, `deferrable = true` when staging resolves a preview, `description = prompt.render(<name>Description)`.
4. The prompt lives at `src/prompts/tools/<name>.md`, imported `with { type: "text" }` (for example `import x from "../prompts/tools/<name>.md" with { type: "text" }`). `.md` only, never code strings.
5. Approval: read-only tools get `"read"`, write tools get `"write"` unless every `path` is internal (`isInternalUrlPath`), then `"read"`. Mirror `ast-edit.ts` `approval`/`formatApprovalDetails`.
6. Scope: `resolveToolSearchScope({ rawPaths, cwd, internalUrlAction, settings, signal, localProtocolOptions, surfaceExactFilePaths, fanOutFileTargets })`. It needs `rawPaths: string[]`, so normalize `path` (`undefined` to `["."]`, string to `[s]`, array as-is) into `{ searchPath, scopePath, globFilter?, isDirectory, multiTargets?, exactFilePaths? }`.
7. Enumeration calls `glob({ pattern, path, fileType: FileType.File, gitignore: true, maxResults })` and `grep({ pattern, path, glob, ignoreCase, mode: GrepOutputMode.FilesWithMatches, maxCount })` from `@oh-my-pi/pi-natives`. No default cap. `glob` takes `maxResults`, `grep` takes `maxCount` (not maxResults). Brace globs like `**/*.{ts,rs}` work. `GlobMatch.path` is relative to the search root, so join it with the base.
8. Result: `toolResult(details).text(modelText).done()` (`toolResult` from `./tool-result`, `ToolError` from `./tool-errors`). Wrap `execute` in `untilAborted(signal, async () => {...})`. Sanitize TUI text with `replaceTabs`, `truncateToWidth`, `PREVIEW_LIMITS`.

## Wiring (5 sites, exact tool-name keys)

1. `src/tools/builtin-names.ts` - add `"<name>"` to `BUILTIN_TOOL_NAMES`.
2. `src/tools/index.ts` - `import { <Name>Tool } from "./<name>"`, add `<name>: s => new <Name>Tool(s)` to `BUILTIN_TOOLS`, add `if (name === "<name>") return session.settings.get("<name>.enabled");` to `isToolAllowed`, add `export * from "./<name>"` to the barrel.
3. `src/config/settings-schema.ts` - `"<name>.enabled": { type: "boolean", default: true, ui: { tab: "tools", group: "Available Tools", label: "...", description: "..." } }` (mirror `astGrep.enabled`).
4. `src/tools/renderers.ts` - `import { <name>ToolRenderer }` and add `<name>: <name>ToolRenderer as ToolRenderer` to `toolRenderers`.

## Native extractor

1. Put the logic in `crates/pi-ast/src/<mod>.rs`, reusing `summary::{resolve_language, node_start_line, node_content_end_line}` plus `language::SupportLang`, and never error: return empty / `parsed:false` on parse failure. Add `pub mod <mod>;` to `crates/pi-ast/src/lib.rs`.
2. Mirror it in `crates/pi-natives/src/<mod>.rs` on `summary.rs`: `#[napi(object)]` structs plus `From` impls plus `#[napi] pub fn`. Add `pub mod <mod>;` to `crates/pi-natives/src/lib.rs`. napi camelCases TS fields (snake_case Rust to camelCase TS). Use a flat `Vec` with `parent: i32` and `depth` (no recursive `Vec<Self>`). For containers with no emitted parent (Rust impl items, Go method receivers) add an optional `container`, not `parent`.
3. Run `bun run build:native` after every Rust change. It compiles the addon and regenerates `packages/natives/native/index.d.ts`/`index.js` (generated files, never hand-edit them). Test and check load the prebuilt `.node` without rebuilding. On some workstations the checked-in addon hangs on import until it is rebuilt.

## Two-phase apply (preview, then resolve, then apply)

1. Preview: `computeHashlineDiff({ input }, cwd, getFileSnapshotStore(session))` from `../edit/hashline/diff` returns `{ diff }` or `{ error }`.
2. Stage: `queueResolveHandler(session, { label, sourceToolName, apply: async () => {...} })` from `./resolve`.
3. Apply (which commits): `executeHashlineSingle({ session, input, signal, batchRequest, writethrough: createEditWritethrough(session), beginDeferredDiagnosticsForPath: p => this.#diagnostics.beginDeferredDiagnosticsForPath(p) })`. Construct `#diagnostics = new EditDiagnosticsTracker(session)` (both from `../edit`). Tag via `recordFileSnapshot(session, abs)` (tag or undefined above 4MiB).
4. `input` format: `[<relpath>#<tag>]` plus one op (`SWAP a.=b:`, `DEL a.=b`, `INS.PRE a:`, `INS.POST b:`) plus `+`-prefixed body rows. Ranges re-resolve at apply time (identity is authoritative, drift is rejected), and plan-mode, stale-tag, and LSP write-through are inherited, not reimplemented.

## Renderer cycle trap

- `src/tools/renderers.ts` builds a module-scope table (`export const toolRenderers = { goal: goalToolRenderer as ToolRenderer, ... }`).
- If the imported tool module transitively reaches a runtime, the table evaluates before the tool module finishes. The renderer binding is still in its temporal dead zone: `ReferenceError: Cannot access 'missionToolRenderer' before initialization`.
- The chain looks like `tools/renderers.ts -> missions/tools/mission-tool.ts -> missions/runtime.ts -> task/executor.ts -> ... -> tools/*`.
- This is an unhandled module-load error: every test file importing the registry reports `0 pass / 1 error` instead of a normal assertion failure. It surfaces first as some unrelated-looking suite breaking.

## Leaf renderer module fix

1. Split presentation from behavior in `<domain>/tools/<name>-render.ts`, holding the `*ToolDetails` discriminated-union type, `coerce*RenderArgs(args: unknown)` and any `describeOp`/`sanitizeMeta` helpers, and the exported `*ToolRenderer`.
2. That module may import only leaves: `@oh-my-pi/pi-tui`, `@oh-my-pi/pi-utils`, `tools/render-utils`, `../../tui`, and `import type` of domain types / `tools/output-meta` / `modes/theme/theme` / `extensibility/custom-tools/types`.
3. It must never import the runtime, the session, `task/*`, or the `tools` barrel as a value.
4. Then `<name>-tool.ts` does `import type { *ToolDetails } from "./<name>-render"`, `tools/renderers.ts` imports the renderer from `./<name>-render`, and the domain `index.ts` barrel re-exports both (`export * from "./tools/<name>-render"` before the `export * from "./tools/<name>-tool"` line).
5. A renderer dragging in the runtime is wrong on its own merits. Use this shape whether or not the cycle has bitten yet.

## BUILTIN vs HIDDEN registration

1. A tool activated explicitly by a runtime via `setActiveToolsByName([...])` belongs in `HIDDEN_TOOLS`.
2. It must also be pre-registered into the session registry (`sdk.ts`) while excluded from the default active set. `setActiveToolsByName` silently drops names absent from the registry.
3. Renderer args arrive as `unknown` from streamed or partial calls, so narrow every field, then `replaceTabs()` and `truncateToWidth()` model-supplied strings.

## Tests (`test/tools/<name>.test.ts`)

1. Session: `{ cwd, settings: Settings.isolated(), enableLsp: false, ... } as unknown as ToolSession`. Use real fixtures in a temp dir, never `mock.module()`. Result text: `result.content.find(c => c.type === "text")?.text ?? ""`.
2. WRITE and apply paths: `resetSettingsForTest(); await Settings.init({ inMemory: true });` in `beforeAll` and `resetSettingsForTest()` in `afterAll` (`Settings.isolated()` is per-session, the write path reads global settings).
3. Two-phase apply: pass `getToolChoiceQueue: () => queue` (`new ToolChoiceQueue()` from `session/tool-choice-queue`), `buildToolChoice: () => ({ type: "tool" as const, name: "resolve" })`, `steer: () => {}`. After `execute`: `queue.nextToolChoice(); const invoker = queue.peekInFlightInvoker()!; await invoker({ action: "apply", reason: "..." })`.
4. Plan-mode guard: `getPlanModeState: () => ({ enabled: true, planFilePath })` makes apply throw or return an error with the file unchanged.
5. Wiring tests: extend `test/tools/index.test.ts` so "creates all builtin tools by default" adds `toContain("<name>")` and "filters disabled builtin tools by settings" uses `"<name>.enabled": false` plus `not.toContain("<name>")`. `test/tool-discovery/initial-tools.test.ts` enforces that every builtin declares `loadMode` and every discoverable has a non-empty `summary`.
6. HIDDEN_TOOLS registration needs a non-tautological guard: the defect is a silently dropped name, and a naive `toContain` is vacuous. `applyActiveToolsByName` filters out names absent from the registry. Build the registry so the tool is genuinely registrable, keep the session's initial active set without it, then assert activation succeeds. Mutation-verify: remove the registry entry, confirm the test fails, restore.
7. Prompt files are never built in code: the prompt goes in `src/prompts/tools/<name>.md`, imported `with { type: "text" }`.

## Gate C: the sweep that catches renderer cycles

1. Running only the new tool's own suite proves nothing, because it does not import the registry table the way other suites do. Find every affected suite by symbol, not by guess:
```bash
grep -rl "HIDDEN_TOOLS\|BUILTIN_TOOLS\|toolRenderers\|getAllToolNames" \
  packages/coding-agent/test --include=*.ts | sort
```
2. Run all of them (about 21 files).
3. Classify every failure against the parent commit instead of assuming pre-existing:
```bash
git worktree add --detach ../base<PR> HEAD~1
# bun install + copy packages/natives/native/*.node + tool-views.generated.js
bun test <the failing files>   # compare pass/fail counts on both sides
```
4. Identical counts on both sides means pre-existing. Anything else belongs to this change.

## Verify

1. `cargo nextest run -p pi-ast`, `bun run build:native`.
2. `bun --cwd=packages/coding-agent test test/tools/<name>.test.ts test/tools/index.test.ts test/tool-discovery/initial-tools.test.ts`.
3. `bun --cwd=packages/coding-agent run check:types`. `bun run check`'s biome step is broken at baseline (biome.jsonc `preset` vs pinned biome), so use `check:types`.
4. Gate C ran over all affected suites.
