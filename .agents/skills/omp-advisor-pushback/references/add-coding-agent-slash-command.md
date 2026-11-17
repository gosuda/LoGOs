---
name: add-coding-agent-slash-command
description: 'Use when adding a built-in slash command to oh-my-pi `packages/coding-agent`, covering `BUILTIN_SLASH_COMMAND_REGISTRY` wiring, TUI-vs-ACP gating, and the contract-test pattern. Not for built-in tools: use `add-omp-builtin-tool`.'
---

# Adding a built-in slash command to `packages/coding-agent`

All built-in slash command behavior lives in `src/slash-commands/builtin-registry.ts`. Everything derives from one array: `BUILTIN_SLASH_COMMAND_REGISTRY` (typed `ReadonlyArray<SlashCommandSpec>`).

## Procedure

1. Add one entry to `BUILTIN_SLASH_COMMAND_REGISTRY`, placed near a behaviorally-similar command (turn-control commands next to `/force`). Fields (`SlashCommandSpec` in `src/slash-commands/types.ts`):
   - `name`, `description` (required).
   - `aliases?: string[]` - hyphenated alias convention, e.g. `follow-up`, `reload-plugins`.
   - `inlineHint?: string` - dim ghost hint, e.g. `"<message>"`, rendered via `buildStaticInlineHint`.
   - `allowArgs?: boolean` - required `true` or the dispatcher rejects any invocation that includes arguments (`if (parsed.args.length > 0 && !command.allowArgs) return false`). `parsed.args` is a `string[]`.
   - `handle?` - text/ACP-mode body (`SlashCommandRuntime`). Presence of `handle` is what makes a command visible and executable in ACP.
   - `handleTui?` - TUI-only body (`TuiSlashCommandRuntime`, just `{ ctx: InteractiveModeContext }`). Supersedes `handle` in the TUI.
   - Both `handle` and `handleTui` are a union of `(...) => SlashCommandResult|Promise<...>` and `(...) => void|Promise<void>`, so handlers may simply `return;`.
2. Pick the dispatcher surface. A TUI-only command provides only `handleTui` and is automatically excluded from ACP (`ACP_BUILTIN_SLASH_COMMANDS` filters `command.handle !== undefined`, and `executeAcpBuiltinSlashCommand` returns false when `!command.handle`). Use this for selectors, wizards, and anything needing `InteractiveModeContext`. A cross-mode command provides `handle` (and optionally `handleTui`).
3. Add no other wiring. Autocomplete (`BUILTIN_SLASH_COMMAND_DEFS`/`BUILTIN_SLASH_COMMANDS`), reserved names (`BUILTIN_SLASH_COMMAND_RESERVED_NAMES`), and `BUILTIN_SLASH_COMMANDS_INTERNAL` all map over the registry array. Aliases are registered in the lookup, so alias dispatch works without further code.

## handleTui contract

- The TUI dispatcher `executeBuiltinSlashCommand` runs before the editor is cleared and before InputController's key-derived logic. `handleTui` must call `ctx.editor.setText("")` itself in every branch.
- Returning `void` or `{ consumed: true }` (never `{ prompt }`) fully consumes the line. This is how the command name stays authoritative over which key submitted it (Enter-steers vs Ctrl+Q followUp).
- Collab guests: session-mutating commands are gated host-only by the dispatcher unless the name is in `COLLAB_GUEST_ALLOWED_COMMANDS`.
- A module-level factory or helper for the handler is declared before the registry array literal (pattern: `shutdownHandlerTui`).

## Mirroring streaming submission

1. Mirror the streaming block in `src/modes/controllers/input-controller.ts` to steer or queue like the keybindings do.
2. `ctx.editor.addToHistory(msg)`, then `setText("")`, then clear `pendingImages`/`pendingImageLinks`.
3. `ctx.withLocalSubmission(msg, () => ctx.session.prompt(msg, { streamingBehavior, images }), { imageCount })`.
4. `ctx.updatePendingMessagesDisplay()` plus `ctx.ui.requestRender()`.
5. Use `ctx.queueCompactionMessage(msg, mode, images)` when `ctx.session.isCompacting`.

## Contract test

1. Drive the real dispatcher with a faked context. No real session is needed.
2. Imports:
```ts
import { describe, expect, it, mock } from "bun:test";
import type { InteractiveModeContext } from "@oh-my-pi/pi-coding-agent/modes/types";
import { executeBuiltinSlashCommand } from "@oh-my-pi/pi-coding-agent/slash-commands/builtin-registry";
```
3. Build a `{ ctx } as unknown as InteractiveModeContext` double whose mocks carry explicit parameter types (e.g. `mock(async (_m: string, _o?: {...}) => true)`). Otherwise `bun check` rejects `.mock.calls[0]` indexing as an empty tuple. Assert via `prompt.mock.calls[0]`.

## Verify

`bun check` passes and `bun test test/<file>.test.ts` asserts the real dispatcher's behavior through the faked context.
