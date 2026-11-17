---
name: traycer-add-coding-agent-harness
description: 'Use when adding a coding-agent harness or provider to Traycer (`traycerai/traycer` protocol plus gui-app), including freezing the live protocol major, guarded compat schemas, provider maps, and the version-line TUI trap. Not for building a coding agent outside the Traycer host.'
---

# Adding a coding-agent harness to Traycer

Repo: `~/odin/traycer`. Bun + Nx. Open-source clients and protocol only, host daemon closed-source. Host adapter: internal PR, gitlink pin not bumped.

## Procedure

1. Confirm the work is not already done before anything else. Local `main` goes stale:
```bash
git fetch upstream main
git log --oneline main..upstream/main
git log --oneline upstream/main --grep='harness'
```
2. Fix remotes. `origin` is the fork (`metaphorics/traycer`), `upstream` is canonical (`traycerai/traycer`). A fresh clone ships `origin` at upstream. `traycer/traycer` does not exist and `gh repo view traycerai/traycer` returns `parent: null`. External contributors get `viewerPermission: READ`, so use fork mode (`--head <login>:<branch>`).
3. Copy a prior provider commit file-for-file as the template. Each is a ~30-file example, inspected with:
```bash
git show <ref> -- <path>
```

## Provider template table

| Provider | Opened |
|---|---|
| amp | v3.0 |
| devin/pi | v4.0 |
| hermes | v5.0 |
| omp | v6.0 |

## Protocol: freeze the live major, open the next

- Six methods carry the growing id enums, and each needs a new major with downgrade bridges to every older major:
  - `providers.list`, `agent.gui.listHarnesses`, `agent.list`
  - `agent.configure`, `agent.listProviderProfiles`, `agent.getProviderProfileRateLimits`
- Per method: point the live `responseSchema` at a frozen `V<n>0` schema and add `V<n+1>0` with the live schema. Add `upgradeV<n>ToV<n+1>` (identity) and `downgradeV<n+1>ToV<n..1>`, and register in `protocol/src/host/registry.ts`.

Rules:

1. Frozen shapes MUST be hand-copied. Never derive with `.extend()` / `.omit()`, because future live-only fields leak onto a shipped wire. `protocol/src/host/provider-schemas.ts` documents the incident. A failing downgrade test means derived, not hand-copied.
2. Profile and configure downgrade bridges fail closed with `DOWNGRADE_UNSUPPORTED`, not mis-decoding.
3. Keep messages provider-neutral. Naming one provider is only correct for the first id.

## TUI trap

- Do not add the id to `tuiHarnessIdSchema` (in both `protocol/src/host/agent/shared.ts` and `protocol/src/persistence/epic/foundation.ts`) or `TUI_HARNESS_ID_TO_PROVIDER_ID`. Terminal Agent needs a host-side TUI adapter that is absent, and `epic.createTuiAgent` rejects the id. Providers after OpenCode are `Terminal Agent: Not supported`.

## Compat gates

1. `protocol/scripts/compat/resolve-baselines.ts` protects only stable `host-v*`/`cli-v*`/`desktop-v*` tags (`includeReleaseCandidates: false`), so `-rc.N` tags are unprotected.
2. `guarded-files-tripwire` (`.github/workflows/protocol-compat.yml`) fires on edit (`--diff-filter=MD`) of exactly four paths. Never touch them:
   - `protocol/scripts/compat/compat-exceptions.json`
   - `protocol/scripts/compat/support-floor.json`
   - `protocol/src/host/__tests__/__fixtures__/released-method-names.ts`
   - that workflow file
3. Editing one relaxes the released-peer gate, so re-read the frozen-shape comments.
4. Regenerate, never hand-edit, fixtures:
```bash
bun run protocol/scripts/snapshot-epic-schema-surface.ts
bun run protocol/scripts/compat/snapshot-frozen-catalog-lines.ts > \
  protocol/src/host/__tests__/__fixtures__/frozen-catalog-lines.ts
```

## gui-app surface

- Per-provider maps live in `clients/gui-app/src/components/settings/panels/` and `clients/gui-app/src/lib/`:

1. Exhaustive maps are `Record<ProviderId, T>` and fail until every provider has an entry (`provider-env-name-placeholder.ts`, `terminal-agent-args-section.tsx`, `sender-display.ts`, `providers-settings-panel.tsx`).
2. Optional maps are `Partial<Record<ProviderId, T>>` (`API_KEY_DASHBOARD_URL`, `PATH_ONLY_INSTALL_GUIDES`).
3. Both use a file-local `type ProviderId = ProviderCliState["providerId"];`. Do not import `ProviderId` from the protocol.
4. `clients/gui-app/src/lib/provider-ordering.ts` has a `MissingProviderIdFromOrder` type that errors when `PROVIDER_ID_ORDER` / `GUI_HARNESS_BY_PROVIDER_ID` misses an entry.
5. Key every map by provider id, never display name, because `Oh My Pi` contains `Pi` as a substring.
6. Onboarding (`onboarding-detected-agents.tsx`) renders `ORDERED_PROVIDERS` statically, so it is the one surface showing a new provider without host support. Everything else uses `providers.list` (host-known only).

## Verify

```bash
bun install
bunx nx run @traycer/protocol:compile && bunx nx run @traycer/protocol:test
bunx nx run traycer-clients-gui-app:compile
cd clients/gui-app && bunx vitest run # ~13 min, ~7100 tests
```

- `--reporter=basic` does not exist in vitest 4. Omit the flag.
- `pre-commit` is a binary, not a git hook. Run `pre-commit run --files <changed paths>`.
- Its `build · compile · lint · format (nx affected)` hook is the real gate, and it reformats on first run, so re-run tests afterward.

## Ship

- Commit with `git commit -s`. The `dco` workflow rejects unsigned commits, and the trailer must match the author. Never pass `--author` or set env vars.
- Feature PRs do not get tracking issues (no `Closes #`). Filing issues lands in the `enhancement` plus `triage` queue.
- First-time contributors see workflows parked at `action_required` until a maintainer approves. That is a GitHub gate, not a failure.

## Verify (final)

- Protocol compile and test, gui-app compile, the vitest run, and `pre-commit run --files <changed paths>` all pass. The provider id is absent from the TUI schemas and present in every exhaustive map.
