---
name: omp-test-compaction-continuation
description: 'Use when a bun unit test must drive real auto-compaction and post-compaction auto-continuation in AgentSession (oh-my-pi `packages/coding-agent`) and assert on the resumed provider request. Works with zero usage events, a `compact` spy, and a streamFn waiter instead of timers or network. Not for testing the snapcompact dispatch contract.'
---

# Driving auto-compaction and auto-continuation in an AgentSession unit test

Goal: in `packages/coding-agent/test/*.test.ts`, trigger a real threshold compaction and the auto-continuation turn it schedules, then assert on the continuation's provider request (messages, toolChoice). No network, no wall-clock timers.

## Procedure

1. Set settings with `Settings.isolated({...})`: `compaction.enabled: true`, `compaction.autoContinue: true`, `compaction.strategy: "context-full"`. Add `todo.reminders: false` to avoid stray todo-reminder continuations. Do not bother lowering `thresholdTokens`, because the high-usage emit below exceeds the default ~80% of a 200k-context model (`getBundledModel("anthropic","claude-sonnet-4-5")`).
2. Capture provider calls via the `Agent`'s `streamFn`: push `{ toolChoice: getToolChoiceName(options?.toolChoice), messageTexts: context.messages.map(getMessageText) }` to an `observedCalls[]`. Then return an `AssistantMessageEventStream` that pushes `start` and `done` with a zero-usage assistant message. Zero usage means the continuation turn will not re-trigger compaction, so there is no loop.
3. Short-circuit the LLM summary to avoid a real `compact()` network call: `import * as compactionModule from "@oh-my-pi/pi-agent-core/compaction"`, then `vi.spyOn(compactionModule, "compact").mockImplementation(async prep => ({ summary: "compacted", shortSummary: undefined, firstKeptEntryId: prep.firstKeptEntryId, tokensBefore: prep.tokensBefore, details: {} }))`. The `context-full` strategy reaches `compact()` (snapcompact is skipped), so the spy intercepts. Call `vi.restoreAllMocks()` in `afterEach`.
4. Trigger after a first `await session.prompt(...)`: build a high-usage assistant message (`usage.input: 190_000`, `totalTokens: 191_000`) and emit `session.agent.emitExternalEvent({ type: "message_end", message })` then `{ type: "agent_end", messages: [message] }`. The post-turn `agent_end` handler runs `#checkCompaction` with `autoContinue` defaulting true, which reaches threshold compaction and `#scheduleAutoContinuePrompt`.
5. Await the continuation without timers: register a deferred before or just after the emit that resolves when a streamFn call matches a predicate. The auto-continue developer message contains the marker `Resume work on the user's most recent intent` (from `prompts/system/auto-continue.md`), so find the continuation call by that substring. A streamFn-driven waiter is race-free: resolve matching `Promise.withResolvers` on each captured call and also check already-observed calls on registration. This obeys the `ts-no-test-timers` rule (no `Bun.sleep` polling), and bun's per-test timeout catches genuine hangs.

## Gotchas

- `#scheduleAutoContinuePrompt` fires only when `shouldAutoContinue` (`compaction.autoContinue !== false` and the option). It has exactly 3 call sites, all willRetry-safe: handoff hardcodes `willRetry:false`, and context-full and shake guard `!willRetry`. Overflow and incomplete retry recoveries resume via `agent.continue()`, not this hook.
- To seed a todo that survives compaction (exercising the `getTodoPhases().length > 0` gate), call `sessionManager.appendCustomEntry(USER_TODO_EDIT_CUSTOM_TYPE, { phases: [{ name, tasks: [{ content, status: "pending" }] }] })`. Pass that entry id as the spy's `firstKeptEntryId` so the compaction keeps it. `TodoPhase` shape is `{ name, tasks: [{ content, status }] }`.
- Custom (`role:"custom"`) prelude messages with string content surface in the converted LLM context as `role:"developer"` (via `convertToLlm`). Assert on `messageTexts`, not on a `"custom"` role.

## Reference

- Working example: `packages/coding-agent/test/agent-session-eager-compaction.test.ts`.
- First-message prelude harness it borrows from: `agent-session-eager-task.test.ts`.
- Emit recipe origin: `agent-session-auto-compaction-queue.test.ts`.
- `compact` spy origin: `agent-session-handoff.test.ts`.

## Verify

The test observes a continuation provider request whose messageTexts contain the auto-continue marker, with no timers, no network calls, and no compaction re-trigger loop.
