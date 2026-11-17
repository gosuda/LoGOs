---
name: omp-keybinding-default-change
description: 'Use when adding, changing, or adding a second chord to an oh-my-pi coding-agent keybinding default: `KEYBINDINGS` in `keybindings.ts` is the source of truth and `DEFAULT_ACTION_KEYS` in `custom-editor.ts` must stay in sync. Not for user-level runtime keybinding customization.'
---

# Changing an oh-my-pi keybinding default

Two identical clones exist (`~/odin/oh-my-pi` and `~/odin/omp`, same HEAD, separate git dirs). `~/odin/oh-my-pi` is the active dev tree.

## Procedure

1. Update the source of truth, the `KEYBINDINGS` map in `packages/coding-agent/src/config/keybindings.ts`. `defaultKeys` takes a single `KeyId` or a `KeyId[]`: `defaultKeys: ["alt+up", "shift+up"]`.
2. Keep the pre-wiring fallback in sync: `packages/coding-agent/src/modes/components/custom-editor.ts` holds `DEFAULT_ACTION_KEYS`. Runtime uses `KEYBINDINGS` because `input-controller.ts` calls `editor.setActionKeys(action, keybindings.getKeys(action))` at wire time, but the editor unit tests exercise `DEFAULT_ACTION_KEYS`.
3. Check for conflicts before adding a chord:
```
grep "<chord>" packages/coding-agent/src/modes packages/tui/src/components/editor.ts
```
4. Do not hardcode the hint. `KeybindingsManager.getDisplayString(action)` joins keys with `/` via `formatKeyHints`, so a two-key default renders `Alt+Up/Shift+Up` on its own, and call sites like `modes/utils/ui-helpers.ts` (`${dequeueKey} to edit`) need no edit.
5. Update the docs row: `docs/keybindings.md` lists every chord for the action.
6. Add a CHANGELOG entry under `## [Unreleased]` in `packages/coding-agent/CHANGELOG.md`.

## Overlay bindings are not conflicts

- `packages/tui/src/components/scroll-view.ts` binds `shift+up`/`shift+down` to fast scroll, but that handler serves overlays (transcript viewer, plan-review) which do not route keys through the prompt editor.
- Overlay bindings do not conflict with prompt-editor actions.

## Tests

1. Defaults and hint in `test/keybindings-display.test.ts`:
```ts
const kb = KeybindingsManager.inMemory();
expect(kb.getKeys("app.message.dequeue")).toEqual(["alt+up", "shift+up"]);
expect(kb.getDisplayString("app.message.dequeue")).toBe("Alt+Up/Shift+Up");
```
2. Real chord dispatch through `editor.handleInput(<raw seq>)` with a `vi.fn()` on the handler in `test/custom-editor-keybindings.test.ts`. Raw sequences: `shift+up` is `\x1b[1;2A` (also legacy `\x1b[a`), `alt+up` is `\x1b[1;3A`, `alt+r` is `\x1br`, `alt+shift+r` is `\x1bR`. Construct a fresh `CustomEditor(getEditorTheme())` per chord and `await initTheme()` in `beforeAll`.
3. Mutation-probe the new test: revert the default to the old single key, confirm the test fails, restore.

## Verify

`cd packages/coding-agent && bun run check:types` passes (tsgo, there is no `typecheck` script), `bunx @biomejs/biome check <touched files>` from the repo root passes, and the two keybinding test files pass including the mutation probe.
