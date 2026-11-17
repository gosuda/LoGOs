---
name: omp-settings-ui-workflow
description: 'Use when changing, regrouping, gating, or auditing oh-my-pi coding-agent settings across the `/settings` TUI, YAML schema, and help or docs, including surfacing config-only keys. The schema in `settings-schema.ts` is the single source of truth and `ui` blocks own reachability. Not for adding runtime setting semantics.'
---

# oh-my-pi settings UI workflow

A setting is reachable in `/settings` only when its schema entry has a `ui` block with a `tab` (and `group`). A missing `ui` block means config-file-only/YAML-only. Numbers without `options` are intentionally hidden because `pathToSettingDef` returns `null`, and there is no renderer for `array` or `record` types.

## Where the contract lives

| File | Role |
|---|---|
| `packages/coding-agent/src/config/settings-schema.ts` | Single source of truth. `SETTINGS_SCHEMA` holds every setting as `{ type, default, ui? }`, dotted keys quoted (`"speech.mode"`), simple identifiers unquoted (`shellPath`). `SETTING_TABS` is the ordered tab list, `TAB_METADATA` tab labels/icons, `TAB_GROUPS` ordered group names per tab. `getUi(path)` returns UI metadata, `getPathsForTab(tab)` filters entries whose `ui?.tab === tab`. |
| `packages/coding-agent/src/modes/components/settings-defs.ts` | UI conversion and conditions. `CONDITIONS` is a `Record<string, () => boolean>`, and `getSettingsForTab(tab)` stable-sorts by the rank in `TAB_GROUPS` while declaration order stays intact within each group. |
| `packages/coding-agent/test/modes/components/settings-layout.test.ts` | Layout guard. |

## Procedure

1. To surface or regroup a setting, add or extend its `ui` block with `{ tab, group, label, description, options?, condition? }`.
2. `ui.tab` must be in `SETTING_TABS`.
3. `ui.group` must be registered in `TAB_GROUPS[tab]`, which the layout test enforces.
4. Enum values receive labels only when `options` is present. Without `options`, raw values are shown.
5. Match the label, description, and options style of a sibling in the same group.
6. Do not physically reorder schema blocks. Rank sorting controls layout order.

## Gate dependent settings

1. Set `ui.condition` to a string key in `CONDITIONS`.
2. Each predicate is a `() => boolean` that reads `Settings.instance.get(...)` inside `try/catch` and returns `false` on failure.
3. Keep a master setting ungated and gate dependent sub-settings with a predicate that checks the master.
4. A misspelled condition key resolves to `undefined`, silently disabling the gate so the row always shows. Export `CONDITIONS` so the layout test can iterate every declared condition and catch this.

## Layout guard

- Keep `test/modes/components/settings-layout.test.ts` green and extend schema/UI changes through it.
- It asserts every `ui.group` is registered in `TAB_GROUPS`, `getSettingsForTab` produces contiguous correctly ranked groups, and every `ui.condition` resolves to a function in `CONDITIONS`.
- Adding a new predicate to `CONDITIONS` is therefore covered implicitly by the test.

## Audit schema-to-UI gaps

1. Write a throwaway script in `packages/coding-agent/src/` so workspace imports resolve. Import `SETTINGS_SCHEMA`, `getUi`, and `type SettingPath`, group keys by `path.split(".")[0]`, and list entries without `ui?.tab`:
```ts
import { getUi, SETTINGS_SCHEMA, type SettingPath } from "./config/settings-schema";

for (const path of Object.keys(SETTINGS_SCHEMA) as SettingPath[]) {
  const ui = getUi(path);
  // group by path.split(".")[0]; flag entries with no ui?.tab
}
```
2. Run it with `bun packages/coding-agent/src/<script>.ts`, then delete the script.
3. Classify YAML-only keys by family prefix. `MIXED` families, where a master or sibling already appears in the UI, are the real gap candidates. Entirely-YAML families such as `commit.*`, `thinkingBudgets.*`, and `auth.*` are usually deliberate.
4. Before surfacing a candidate, exclude numbers without `options`, secrets and tokens, arrays/records that need dedicated editors, and debug/dev flags.
5. `grep` the entry for a `Hidden from UI` comment and verify it is not a legacy key. For example `memories.enabled` is a back-compat flag superseded by the live `memory.backend` selector.
6. Do not add settings from an entirely config-only family merely because the audit listed them.
7. Treat `docs/settings.md` as a curated catalog and do not mechanically add every key. It explicitly punts on per-backend `hindsight.*`, `mnemopi.*`, and `memories.*` knobs, as well as granular `stt.*` and `skills.*` knobs.

## Fix an identified gap

1. Read an existing sibling for exact label, description, options, and tab/group style.
2. Add the sibling-shaped `ui` block, and gate dependent settings with a new `CONDITIONS` predicate that mirrors the existing `mnemopi`/`exa` gating pattern.
3. Do not surface secrets, tuning numbers, arrays/records, debug/dev flags, or deprecated back-compat keys.
4. For a setting with an explicit back-compat test (for example `mcp.discoveryMode`), preserve the key and default when the intended result is config-only. Remove only its `ui` block. Confirm the relevant tool-discovery tests still pass.

## Traps

- Substituting `tsc` for the project check: run `bun run check:ts` (Biome plus per-workspace typechecking, skips Rust), never `tsc`.
- Formatting repository-wide to fix an over-width line: Biome treats over-width lines as errors. Format only the changed files with `./node_modules/.bin/biome format --write <files>` and never rewrite unrelated work.
- Expecting re-tabbing to move the config key: the dotted config path is independent of `ui.tab` and `ui.group`, so re-tabbing changes display placement only.

## Verify

`bun run check:ts` passes, `bun --cwd packages/coding-agent test test/modes/components/settings-layout.test.ts` passes with the `ui.condition` assertion intact, and `bun --cwd packages/coding-agent test test/tool-discovery/` also passes when a back-compat setting such as `mcp.discoveryMode` was touched.
