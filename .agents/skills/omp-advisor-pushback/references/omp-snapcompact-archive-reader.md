---
name: omp-snapcompact-archive-reader
description: 'Use when changing snapcompact dispatch in oh-my-pi coding-agent (`compact()`, auto compaction, rescue, plan-approval compact-and-execute, over-context model switch): the archive reader is `CompactOptions.consumerModel` and every render must pass the obfuscation plus `convertToLlmForSideRequest` boundary. Not for LLM (non-snapcompact) compaction.'
---

# Snapcompact archive reader

Settled contract for `packages/coding-agent` snapcompact dispatch. Do not re-open these forks without new evidence.

## Procedure

1. The model that reads the archive is `CompactOptions.consumerModel`, defaulting to the live session model:
```ts
const reader = options?.consumerModel ?? activeModel;
```
2. Use `reader` for vision eligibility (`input.includes("image")`), `preferredDialect(reader.id)`, `resolveShapeForText`, `#computeSnapcompactMaxFrames(..., reader)`, and `snapcompact.compact({ model: reader })`.
3. Leave `prepareCompaction` on the live session model. Cut points stay on the current transcript, and the reader-sized projection rejects an archive the next model cannot hold.
4. Callers that compact before switching models must pass the post-switch model: plan-approval compact-and-execute uses `executionModel?.model ?? #planModePreviousModelState?.model`, and over-context model switch uses the picked model.
5. Do not switch the session model before compact. `beforeFlush` still applies the switch so queued input lands on the new model.
6. `handleCompactCommand` already has four positionals (`customInstructions`, `mode`, `beforeFlush`, `internalGuidance`). Thread `consumerModel` as a fifth optional, folded into `CompactOptions` inside `command-controller`. Do not collapse `internalGuidance` into an options bag.
7. Auto compaction has no deferred switch. Its reader is the live session model.

## Secret boundary

- Every snapcompact render (manual, auto, rescue) goes through the same pair as LLM compact. `this.#host.obfuscatePreparationForProvider(preparation)` rewrites `previousSummary` and `previousPreserveData`, and the archive text lives in preserve-data.
- `convertToLlm: messages => this.#host.convertToLlmForSideRequest(messages)` is the only converter that obfuscates message bodies.
- Probe and render must share one obfuscated source, owned by `#runSnapcompact` / `#snapcompactProbeText` in `session-maintenance.ts`. Do not pass the bare `convertToLlm` import from `./messages`.
- Rescue rebuilds from `previousPreserveData`. A partial prep (`messagesToSummarize: []` only) does not type as agent-core `CompactionPreparation`. Either complete the prep (`recentMessages: []`, `isSplitTurn: false`, `settings`) and call `#runSnapcompact`, or call `snapcompact.compact` directly with the snapcompact package's narrower prep.
- The direct `snapcompact.compact` path must still obfuscate the whole object plus `convertToLlmForSideRequest`.
- Do not obfuscate `previousSummary` while leaving `previousPreserveData` raw.
- Anthropic readers need `includeThinking: preferredDialect(reader.id) !== "anthropic"` so rebuilt frames do not replay `¶think:`.

## What snapcompact cannot honor

- `snapcompact.Options` has no `extraContext` or `promptOverride`. Do not add them. Do not prepend hook material inside the snapcompact package.

| Signal | Effect |
|---|---|
| `customInstructions` (user focus) | Skip snapcompact, summarizer must honor it |
| `internalGuidance` (plan distillation) | Do not skip. Snapcompact keeps the transcript, and the approved plan re-injects from its pinned path (`agent-session-plan-compact-hook-instructions.test.ts` pins this) |
| `compactionPrep.hookPrompt` (`session.compacting`) | Skip snapcompact, LLM path uses it as `promptOverride` |
| `compactionPrep.hookContext` | Summarizer `extraContext` only. Do not fold into the archive unless a later change proves a consumer |

`wantsSnapcompact`: `compactionPrep.kind !== "fromHook" && !compactionPrep.hookPrompt && selectedMethod === "snapcompact"`.

## Tests that must fail pre-fix

- Text-only live model plus vision `consumerModel` means snapcompact runs.
- Vision live model plus text-only `consumerModel` means summarizer runs.
- `snapcompact.compact` `options.model` is the consumer, not the session model.
- Harness `hasHandlers("session.compacting")` returns true and `emit` returns `{ prompt }`, so snapcompact is skipped while the summarizer still gets `internalGuidance`.
- A `session.compacting` test needs the extension shim to answer `session.compacting`, not only `session_before_compact`.
- Do not assert `options.convertToLlm !== convertToLlm` (any wrapper passes). Do not assert `consumerModel === undefined \|\| typeof consumerModel === "object"` (tautology).

## Traps

- Editing the main checkout while intending the worktree: confirm with `stat -c '%d:%i'` on both files before assuming aliasing.
- Treating `bun test` harness `AuthStorage.create` failures with rotating SQLite errors (`auth_change_revision`, `SQLITE_IOERR_WRITE`, `auth_credential_refresh_leases`) as a snapcompact regression: that flake is out of scope. Do not edit `packages/ai` for it.

## Verify

The pre-fix tests above fail against the current code, pass after the change, and no test asserts wrapper identity or tautological option shapes.
