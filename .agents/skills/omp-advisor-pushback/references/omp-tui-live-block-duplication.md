---
name: omp-tui-live-block-duplication
description: 'Use when a live or streaming tool block in the oh-my-pi TUI shows duplicated or overlapping transcript rows (worse under rapid concurrent updates): the renderer must opt into `provisionalPartialResult` commit-stability. Not for static transcript rendering or scrollback loss bugs.'
---

# Fixing duplicated live tool blocks in the oh-my-pi TUI

## Symptom

- A live or streaming tool's transcript block shows duplicated, overlapping, or repeated rows in the TUI. Duplication worsens under heavy or rapid concurrent updates (many subagents ticking progress, a long-running command streaming output). Reported as `overlapping/infinite-dup-rendered tui` or similar.

## Mechanism

- `ToolExecutionComponent.isTranscriptBlockCommitStable()` (`packages/coding-agent/src/modes/components/tool-execution.ts`) decides whether the transcript's stable-prefix promotion may move a still-live block's rows into native terminal scrollback. By default, a partial result (`options.isPartial === true`) is treated as commit-stable once any result exists. That is fine when the partial render is byte-identical to the eventual final render, and wrong when it is not.
- A partial render can insert or remove rows, for example a conditional `current tool` line that appears and disappears.
- It can also mutate already-rendered row content (ticking stats, duration, status icon) or swap chrome (pending icon or frame vs final).
- `deriveLiveCommitState` (`transcript-container.ts`) can promote such rows once they look stable for a window (`STABLE_PREFIX_COMMIT_FRAMES`), even though they are not byte-identical to the final render.
- When they mutate again after promotion (a slow ticker), the engine's committed-prefix audit in `packages/tui/src/tui.ts` detects the divergence.
- It re-anchors or re-shows the frame tail under its explicit duplication-never-loss resync contract (comment near the `frameLength<=committedRows || committedRowsResynced` branch).
- That resync is what produces the visible duplicate or overlapping rows.

## Procedure

1. Add `provisionalPartialResult: true` to the offending tool's entry in the `ToolRenderer` type (field documented in `packages/coding-agent/src/tools/renderers.ts`). This makes `isTranscriptBlockCommitStable()` return `false` for the whole block while `isPartial` holds, keeping all its rows in the live, repaintable region (never promoted, never resync-duplicated). Once the result settles (`isPartial === false`), the block becomes commit-stable again and finalizes normally.
2. Use the related flag `provisionalPendingPreview` (`true` or `"collapsed"`) for the same problem on the PENDING call preview (before any result exists). It applies when the pending-call chrome differs from the result chrome.
3. Do not patch the resync logic in `packages/tui/src/tui.ts`. It is an intentional, heavily-tested policy (`packages/tui/test/render-stress*.ts`, `streaming-scrollback-defer.test.ts`), so fix the source renderer instead.

## Verification pattern

1. Mirror `packages/coding-agent/test/tools/ssh-commit-stability.test.ts` or `eval-commit-stability.test.ts`. Construct `new ToolExecutionComponent(toolName, args, {}, undefined, uiStub)` with `uiStub = { requestRender() {} }`.
2. `component.updateResult(partialResultShape, /* isPartial */ true)` then assert `isTranscriptBlockCommitStable() === false` (and `isTranscriptBlockFinalized() === false`).
3. Vary the partial result across two `updateResult(..., true)` calls to reproduce the actual churn (row count change, content mutation) and assert `false` both times.
4. `component.updateResult(finalResultShape, false)` then assert both flip to `true`.
5. Negative sanity case: a tool not opted in (e.g. `bash`) stays commit-stable while partial, proving the fix is renderer-scoped.
6. Setup requires `resetSettingsForTest()` plus `await Settings.init({ inMemory: true })` plus `await initTheme()` in `beforeAll`, and `vi.restoreAllMocks()` in `afterEach`.

## Known instances

- Fixed: `sshToolRenderer` (`packages/coding-agent/src/tools/ssh.ts`), pending SSH header vs final glyph.
- Fixed: `evalToolRenderer` (`packages/coding-agent/src/tools/eval-render.ts`), `agent()`/`parallel()` subagent progress-tree row churn under heavy concurrent fan-out.
- Not fixed (latent): `taskToolRenderer` (`packages/coding-agent/src/task/renderer.ts`). `renderAgentProgress` (`task/render.ts`) has the identical current-tool-line insert/remove pattern plus duration-based re-sort of finished subagents, with no `provisionalPartialResult` opt-out. Apply the same fix if this duplication bug is reported against the `task` tool specifically.

## Verify

The stability test above passes: partial updates with churn assert `isTranscriptBlockCommitStable() === false`. The final update flips both flags to `true`, and an unopted tool stays stable while partial.
