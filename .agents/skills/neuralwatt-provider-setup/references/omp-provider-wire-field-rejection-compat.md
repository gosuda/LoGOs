---
name: omp-provider-wire-field-rejection-compat
description: 'Use when an omp custom provider in models.yml returns HTTP 400 rejecting a request field omp emits (image_url.detail "original", tool_choice, reasoning_effort): map the error to a compat flag, pin it at provider level, and prove the wire change offline with a before/after builder probe instead of a live call.'
---

# Pinning an omp provider compat flag for a rejected wire field

A reseller gateway validates a field omp sends and answers 400. Host detection cannot recognize the reseller, so the catalog resolves the permissive default and every turn fails. The fix is a provider-level `compat` pin in `~/.omp/agent/models.yml`, proven offline: the live route costs a paid turn and rate-limits under fan-out.

## Procedure

1. Read the 400 for the rejected field name and the accepted value set. Pydantic gateways name both: `image_url.detail … Input should be 'auto', 'low' or 'high' [type=literal_error, input_value='original']`. omp also writes rejected payloads to `~/.omp/logs/http-400-requests/*.json`; inspect with `jaq -c 'del(.body.messages)|del(.body.tools)' <file>`.
2. Find the compat flag that gates the field. Grep the live sources, not recall:

```bash
grep -rn "<fieldName>" ~/odin/omp/packages/ai/src/providers ~/odin/omp/packages/catalog/src
grep -n "<flagName>" ~/odin/omp/packages/coding-agent/src/config/models-config-schema-bundle.ts
```

   The flag must appear in `OpenAICompatFields` (or the anthropic block) in the schema bundle, and a provider file must read `model.compat.<flag>` on the request-building path. No schema entry means no pin is possible, so never invent a key.
3. Pin it once at provider level, with a comment naming the gateway's accepted set and the observed 400. Provider-level `compat` reaches every discovered model through `ModelRegistry#applyProviderCompat`; `modelOverrides` would need one entry per id.
4. Validate the whole file against the live schema:

```bash
cd ~/odin/omp/packages/coding-agent && bun -e '
import { ModelsConfigSchema } from "./src/config/models-config-schema.ts";
import { ArkErrors } from "arktype";
const YAML = await import("yaml").then(m=>m.default??m);
const r = ModelsConfigSchema(YAML.parse(await Bun.file("/home/alpha/.omp/agent/models.yml").text()));
process.stdout.write((r instanceof ArkErrors ? r.summary : "VALID") + "\n");'
```

5. Prove the wire change with a before/after probe: build a discovered-shaped model, apply the provider compat exactly as the registry does, and serialize both through the same builder the provider calls. Report the two emitted values, never just the flag.

```js
import { buildModel } from "@oh-my-pi/pi-catalog/build";
import { mergeCompat } from "./src/config/model-patch.ts";          // NOT the catalog package
import { buildResponsesInput } from "@oh-my-pi/pi-ai/providers/openai-shared";

const before = buildModel(discoveredSpec);                            // provider/api/baseUrl/input as discovery yields
const after  = buildModel({ ...before, compat: mergeCompat(before.compatConfig, providerCompat) });
const wire = m => buildResponsesInput({
  model: m, context, strictResponsesPairing: false,
  supportsImageDetailOriginal: m.compat.supportsImageDetailOriginal, // mirror openai-responses.ts
  nativeHistory: { replay: false, filterReasoning: false },
});
```

   A pass shows the rejected value before and the accepted value after. Identical values mean the flag is not on that code path, so keep looking.
6. Confirm the provider survives loading: `omp models 2>&1 | grep -iE '<provider>|error'`. A provider that vanished failed validation.

## Rules

- Import `mergeCompat` from `~/odin/omp/packages/coding-agent/src/config/model-patch.ts`. `@oh-my-pi/pi-catalog/compat` exports no such symbol and the import fails.
- Put a wire quirk in provider-level `compat`, never per model. Per-model `compat` is for one id's behavior.
- Write the probe without `as unknown as T`, `x!`, or `console.log`; repo rules reject all three. Use `process.stdout.write` and plain typed values.
- Never print `models.yml` wholesale: it carries plaintext API keys with a GitHub remote, so a leak means rotation. Echo only the inserted block.
- `models.yml` is git-tracked; get explicit user consent before `git add`/commit/push, and stage only that file.

## Known flags

| Symptom (HTTP 400) | Flag | Effect when `false` |
| --- | --- | --- |
| `image_url.detail` rejects `original` | `supportsImageDetailOriginal` | `clampResponsesImageDetail` degrades the hint to `auto` (`openai-shared.ts`) |
| only `tool_choice: "auto"` accepted | `supportsToolChoice` | early `return undefined`, server default applies; `supportsForcedToolChoice` is not enough |
| `reasoning_effort` unsupported | `supportsReasoningEffort` | effort omitted from the payload |
| `enable_thinking` / `chat_template_kwargs` unsupported | `thinkingFormat: openai` | qwen-style thinking keys dropped |

## Traps

- The permissive default is invisible in `models.yml`: the catalog resolves `supportsImageDetailOriginal` to `true` for every unrecognized host, so an absent key is an active `true`, not "unset".
- Mirror the provider's own argument when probing. `openai-responses.ts` passes `model.compat.supportsImageDetailOriginal`, while `agent/src/compaction/compaction.ts` uses a stricter `=== true` test. A probe that hard-codes the option proves nothing about the pin.
- Live probing these gateways rate-limits: one turn at `low` effort is the whole proof, and a timeout measures throttling, not the fix.
