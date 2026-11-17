---
name: neuralwatt-provider-setup
description: "Use when the task is one of the Model and provider configuration procedures: Procedure configures omp models, provider credentials, wire fields, capabilities, or provider plugins. Read the matching references/<slug>.md for the situation detail."
---

# Pin the neuralwatt provider in omp

Neuralwatt is an OpenAI-compatible reseller. `openai-models-list` discovery reads only `max_model_len`, `context_length`, `input`, `input_modalities` (`model-discovery.ts`), so every id resolves text-only, `maxTokens: 32768`, `reasoning: false`, `thinking: null`. The real contract lives in a `metadata` block the list schema does not describe. Read it, do not recall it.

## Read the live catalog

`GET https://api.neuralwatt.com/v1/models` with the Bearer key, then check the top-level `scope` and the `X-Models-Scope` header. `customer` is your catalog; `public` means the request silently lost its credential and you are looking at a catalogue you cannot call.

Per entry, `metadata` carries:

| Need | Field |
| --- | --- |
| vision | `capabilities.vision` |
| audio | `capabilities.audio_input` (not expressible in models.yml) |
| reasoning flag | `capabilities.reasoning` (the default, not the dial) |
| real levels | `reasoning.supported_efforts` |
| default depth | `reasoning.default_effort` |
| cannot turn off | `reasoning.mandatory` |
| thinker at all | `reasoning.default_enabled` |
| output cap | `limits.max_output_tokens` (`null` = no separate cap) |
| alias target | `huggingface_id` |
| price | `pricing.*_per_million` |

`accepted_efforts` is the full seven-value scale every model accepts; it is not the ladder. Only `supported_efforts` gives distinct behavior. `metadata.reasoning` sits under `metadata` — a top-level lookup returns empty for every model.

The `nw-large` / `nw-flash` / `nw-small` family (plus `-flex` twins) are tracking aliases that move to a newer model with no config change. Pin from the alias's own row, and revisit when `huggingface_id` changes.

## Write the overrides

Provider level, once:

```yaml
neuralwatt:
  baseUrl: https://api.neuralwatt.com/v1
  api: openai-responses          # the responses endpoint downgrades to chat internally
  authHeader: true
  discovery: { type: openai-models-list }
  compat:
    supportsReasoningEffort: true    # without it applyModelPatch drops every thinking block
    supportsDeveloperRole: false     # every model reports developer_role: false
```

Per id: `input: [text, image]` only where vision is true, the ladder from `supported_efforts` lowest-first, `defaultLevel` from `default_effort`, `maxTokens: 64000` (the responses serializer clamps to `min(requested, maxTokens, 64000)`; a bigger pin changes no request), and `cost` from `pricing` — omp otherwise reports a custom provider's cost as zero.

## Wire omp's `off` selector to `none`

The models.yml compat schema has no `reasoningDisableMode`, so `resolveOpenAICompatPolicy` (`ai/src/providers/openai-shared.ts`) takes its `lowest-effort` disable mode: `off` sends `mapOpenAIReasoningEffort` of `getSupportedEfforts(model)[0]`. Without a mapped rung, `off` means the lightest real depth, and on a one-rung ladder such as gemma-4-31b it means `max` — the opposite of off.

Neuralwatt honors `reasoning.effort: "none"` as thinking-off. Reach it by prefixing the ladder with a `minimal` rung that is not one of its levels:

```yaml
thinking: &ladder_low_high_max
  mode: effort
  efforts: [minimal, low, high, max]
  defaultLevel: max
  effortMap: {minimal: "none"}
```

Then `off` and `minimal` both send `none`, and `low` stays real. Anchor the ladder and reference it with `*anchor` across aliases that share a contract.

Skip the mapped rung where the template drops `none` — the GLM 5.3 pair, verified by `effort: "none"` still spending reasoning tokens. Those rows keep `requiresEffort: true`, so `off` clamps to their lowest real level instead of claiming thinking stopped.

## Verify

```bash
# schema
cd ~/odin/omp/packages/coding-agent && bun -e '
import { ModelsConfigSchema } from "./src/config/models-config-schema.ts";
import { ArkErrors } from "arktype";
const YAML = await import("yaml").then(m=>m.default??m);
const r = ModelsConfigSchema(YAML.parse(await Bun.file("/home/alpha/.omp/agent/models.yml").text()));
console.log(r instanceof ArkErrors ? r.summary : "VALID");'
python3 ~/.omp/agent/scripts/yaml_consistency.py
```

Then diff resolved against live, asserting ladder, `reasoning`, image input and `maxTokens` per id — `omp models neuralwatt --json` wraps its array in `models`. Finally prove the dial on one alias with three runs: `--thinking off` and `--thinking minimal` must print no reasoning block under `--print-thoughts`, `--thinking low` must print one. A curl probe does not prove omp serializes the override.

## Key hygiene

`models.yml` is git-tracked with live plaintext keys. Difftastic drives `git diff` here, and its side-by-side realignment prints context lines from other providers — a `git diff -- models.yml` during prep leaked two unrelated provider keys into the transcript and the session record. Use `git --no-pager diff --numstat` and `git diff --no-ext-diff` when touching this file, stage `models.yml` alone, and rotate any key that reaches a transcript.

Consent: the file holds live keys on a remote. Get explicit plain-prose consent before `git add` / commit.

## Absorbed situations

- skill://neuralwatt-provider-setup/references/omp-discovered-model-spec-overrides.md (references/omp-discovered-model-spec-overrides.md): Fix wrong context, max output, thinking ladder, or images for discovered models in omp models.yml via modelOverrides grounded in vendor docs."
---

# Override m
- skill://neuralwatt-provider-setup/references/omp-meta-muse-wonder-setup.md (references/omp-meta-muse-wonder-setup.md): Use when setting up Meta Model API keys or Muse Spark, Wonder, or Wonder Full in omp through the built-in meta and muse-code providers: which credential goes wh
- skill://neuralwatt-provider-setup/references/omp-models-yml-model-entries.md (references/omp-models-yml-model-entries.md): Use when authoring omp models.yml entries: explicit models: list or modelOverrides, grounding contextWindow/maxTokens/thinking in the bundled pi-catalog, plus p
- skill://neuralwatt-provider-setup/references/omp-provider-native-credential-migration.md (references/omp-provider-native-credential-migration.md): Use when an omp provider extension keeps its own credential layer, such as an `AuthStorage.set` key pool or a bespoke `/keys` command, and must migrate to nativ
- skill://neuralwatt-provider-setup/references/omp-provider-wire-field-rejection-compat.md (references/omp-provider-wire-field-rejection-compat.md): Use when an omp custom provider in models.yml returns HTTP 400 rejecting a request field omp emits (image_url.detail "original", tool_choice, reasoning_effort):
- skill://neuralwatt-provider-setup/references/scripted-provider-catalog-hermeticity.md (references/scripted-provider-catalog-hermeticity.md): Diagnose agent wire tests whose scripted inference still performs live model discovery during session opening.
---

# Isolate catalog discovery in scripted-prov
