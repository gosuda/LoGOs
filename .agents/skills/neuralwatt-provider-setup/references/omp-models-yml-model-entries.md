---
name: omp-models-yml-model-entries
description: "Use when authoring omp models.yml entries: explicit models: list or modelOverrides, grounding contextWindow/maxTokens/thinking in the bundled pi-catalog, plus provider wire pins including Groq rejections, openai-responses effort ladders, and proxy discovery routing for multi-wire gateways."
---

# Per-model entries in an omp models.yml custom provider

Reseller gateways front many vendors behind one host; `/v1/models` often answers with a catalog unrelated to what the account bills for. Discovery cannot supply the model list; every model must be declared explicitly.

## Procedure

1. Confirm the live build before reading source. `omp --version` must equal `~/.omp/agent/last-changelog-version`. `~/odin/oh-my-pi` (older) and `~/exp/pi-oxidized` (Rust rewrite) are different codebases.
2. Read the two authoritative sources. The catalog `@oh-my-pi/pi-catalog/src/models.json` in global node_modules is keyed `provider -> modelId -> spec`; that is the harness's pin for the same ids. The schema lives in `~/odin/omp/packages/coding-agent/src/config/models-config-schema-bundle.ts` (`ModelOverrideSchema`, `ModelThinkingSchema`, `ProviderConfigSchema`, `OpenAICompatFields`); the `models-config-schema.ts` re-export is a barrel, so read the bundle.
3. Choose the entry form. Discovery useless or absent: declare every model as a `models:` entry. Discovery present: patch ids via `modelOverrides`; an override only changes behavior for an id with no bundled reference, and on referenced ids it only pins, which can freeze stale catalog values.
4. Ground every number in the bundled catalog; the billing portal publishes price and nothing else, and recall is stale. Read the catalog with `eval`, not `grep`, and print every provider carrying the id: they disagree, and the disagreement is the signal.

```js
const j = await Bun.file("<globalNodeModules>/@oh-my-pi/pi-catalog/src/models.json").json();
for (const id of ["grok-4.6", "claude-opus-5"]) {
  for (const [p, pv] of Object.entries(j)) {
    const m = pv?.[id];
    if (m && typeof m === "object") {
      console.log(id, p, "cw", m.contextWindow, "max", m.maxTokens,
                  JSON.stringify(m.thinking?.mode), JSON.stringify(m.thinking?.efforts));
    }
  }
}
```

5. Probe the transport before trusting any pin: correct metadata over a dead route still fails.

```bash
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $KEY" "$BASE/models"
curl -s -m 25 -o /tmp/r.json -w '%{http_code}\n' -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  "$BASE/responses" -d '{"model":"'"$M"'","input":"hi","stream":false}'
curl -s -m 25 -o /tmp/r.json -w '%{http_code}\n' -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  "$BASE/chat/completions" -d '{"model":"'"$M"'","messages":[{"role":"user","content":"hi"}],"max_tokens":16}'
# effort vocabulary probe: "bogus" -> the 400 names the accepted values; then send each enumerated value
curl -s -m 25 -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  "$BASE/chat/completions" -d '{"model":"'"$M"'","messages":[{"role":"user","content":"hi"}],"max_tokens":8,"reasoning_effort":"bogus"}'
```

    Read failures precisely: bare-text `404 page not found` (Go default mux) = wrong `api` value or base path; `401` + JSON error envelope = route exists, key not accepted on it; `200` on `/models` with unrelated ids = discovery useless here, hence explicit models; HTTP 503 `channel:protocol_unsupported` (new-api fork) = the model's channel does not serve that wire — use `proxy` discovery (below). Report an unverifiable transport as an open question; never tune `compat` around an unreached route.
6. Measure the wire pins, mode "groq rejections": Groq is a first-party omp provider (`envVars: ["GROQ_API_KEY"]`): add a custom provider only when the user asks for a named one, never named `groq` (shadows the built-in). `discovery: { type: openai-models-list }` works against Groq and has no filter field, so non-chat rows (whisper, `canopylabs/orpheus` TTS, `meta-llama/llama-prompt-guard`) reach the picker; accept or declare explicitly; working block:

```yaml
groq-cloud:
  baseUrl: https://api.groq.com/openai/v1   # ends at /v1; omp appends /chat/completions
  api: openai-completions                   # Groq has no /v1/responses
  authHeader: true
  discovery: { type: openai-models-list }
```

    Enumerate per-model effort vocabularies with the bogus-value probe, then send each value the 400 names (a listed variant can still 400 per model); ship only survivors; bisect `max_output_tokens` the same way. Measured facts discovery gets wrong: `enable_thinking` and `chat_template_kwargs` 400 as unsupported, so pin `compat.thinkingFormat: openai` on every qwen id (omp auto-derives `qwen` for `qwen/*`) and never enable `qwenTemplateReasoningEffort` (`buildModel` already resolves it false here; verify, do not assume); reasoning text arrives in `message.reasoning`/`delta.reasoning`, so pin `reasoningContentField: reasoning` (default `reasoning_content` drops it); discovery mirrors the context window into `maxTokens`, so pin the reported `/v1/models` cap (measured gpt-oss 65536, qwen3.x-27b 16384) instead. Effort sets are per model, not per family: `openai/gpt-oss-120b|20b|safeguard-20b` accept `low|medium|high` only; `qwen/qwen3.8-27b` yields the ladder `[low, medium, high]` (`minimal` 400s); `qwen/qwen3.6-27b` accepts `none|default` only, so pin `compat.supportsReasoningEffort: false`; `groq/compound` and `groq/compound-mini` reject `reasoning_effort` and tool calling with string-only content, so pin `reasoning: false` and `supportsTools: false`. Image input: gpt-oss and compound reject array content (`messages[0].content must be a string`); qwen3.6/3.8 accept multimodal parts. Groq validates unknown properties before the rate-limit check (a 400 arrives even with an 80k-token body); once the payload validates, failure flips 400 -> 413, proving the request shape without a successful completion: free `on_demand` is 8000 TPM vs a 63k-82k-token turn, so the account is capped, not the provider. omp writes rejected payloads to `~/.omp/logs/http-400-requests/*.json` (4xx generally); inspect with `jaq -c 'del(.body.messages)|del(.body.tools)' <file>` for the emitted body and `errorResponse`.
7. Ground the thinking ladder, mode "anthropic effort ladders on the `openai-responses` wire": the native modes (`anthropic-adaptive`, `anthropic-budget-effort`, `budget`) execute only on `anthropic-messages` and `bedrock-converse-stream`; on the responses wire the sole thinking control is `reasoning.effort`, so pin `mode: effort` and take the ladder from an effort-mode sibling entry for the same id (`aimlapi`, `venice`, `nanogpt` usually carry one): the sibling supplies only the shape, the ladder stays the first-party one. Read the baked catalog rows, not derivation code:

```py
cat = json.load(open('<globalNodeModules>/@oh-my-pi/pi-catalog/src/models.json'))['anthropic']
cat['claude-opus-4-6']['thinking']   # -> {'mode':'anthropic-adaptive','efforts':[...]}
```

    Ladders are per model, not per generation: `minimal, low, medium, high, xhigh` is the 4.5 family (opus-4-5, sonnet-4-5, haiku-4-5 + dated aliases), `low..high` sonnet-4-6, `low..max` opus-4-6, `low..xhigh,max` opus-5, sonnet-5, fable-5, opus-4-7, opus-4-8. `minimal` belongs to the 4.5 budget ladder only; the original table puts `xhigh` in that same 4.5 row while its own gloss calls `xhigh` 4.7+ on the adaptive side: contradiction preserved, follow the table, do not narrow it. `FOUR_TIER_EFFORTS_LOW_TO_MAX` is `[low, medium, high, max]`, not the 4.5 budget ladder; `getAnthropicAdaptiveEfforts` derives; `variant-collapse.ts` is Antigravity's (different provider).
7b. Multi-wire gateways (new-api / one-api forks, e.g. openlux, apikey.fun): when `/v1/models` rows carry `supported_endpoint_types`, use `discovery: { type: proxy }` instead of `openai-models-list`. `discoverProxyModels` (model-discovery.ts) routes per model: `["anthropic",...]` -> `anthropic-messages` (native thinking modes preserved via `inheritReferenceThinking`, so NO effort-ladder overrides are needed for Claude), `["openai"]` -> `openai-completions` with compat `supportsStore:false, supportsDeveloperRole:false, supportsReasoningEffort:false` (overridable via provider-level `compat`, which wins per-key in `mergeCompat`), otherwise -> provider-level `api` fallback. Keep `api: openai-responses` as the provider api so `openai-response`-only ids (typically newest GPT/pro tiers) still get `reasoning.effort`. Set provider `compat.supportsReasoningEffort: true`; completions channels that tolerate a bogus `reasoning_effort` will simply use it. Beware `effortRouting` in catalog rows (google-antigravity, cursor, nanogpt): it retargets the request to `-low`/`-high` suffixed ids the gateway likely does not serve — check the advertised id list and override `thinking` with a plain effort ladder to drop routing. On the anthropic-messages wire omp NEVER sends `context-1m-2025-08-07` (buildClaudeCodeBetas), so pin `contextWindow: 200000` on claude *-4-5 ids that resolve to 1M.
8. Validate offline, then prove the wire.

```bash
cd ~/odin/omp/packages/coding-agent && bun -e '
import { ModelsConfigSchema } from "./src/config/models-config-schema.ts";
import { ArkErrors } from "arktype";
const YAML = await import("yaml").then(m=>m.default??m);
const r = ModelsConfigSchema(YAML.parse(await Bun.file("/home/alpha/.omp/agent/models.yml").text()));
console.log(r instanceof ArkErrors ? r.summary : "VALID");'
```

    Resolved-compat probe:

```bash
cd ~/odin/omp/packages/catalog && bun -e '
import { buildModel } from "./src/build.ts";
const m = buildModel({ /* the same spec your override produces */ } as any);
console.log(JSON.stringify(m.compat, null, 1));'
```

    Wire-payload probe: `buildParams` from `packages/ai/src/providers/openai-responses.ts` shows whether `tool_choice`, `reasoning.effort`, and `include` are serialized.
9. Gate the commit. `~/.omp/agent/models.yml` is git-tracked with live plaintext API keys and a GitHub remote, so recovery is rotation only. Get explicit plain-prose user consent before `git add models.yml`/commit/push. Stage only `models.yml`.

## Rules

- Take the first-party catalog entry for each id: the one under the vendor that owns the model (`openai`, `anthropic`, `xai`). Entries under `github-copilot`, `cursor`, `opencode-zen`, `venice`, `aimlapi` describe a different serving surface with its own caps. Lifting one produces a number that looks sourced and is not. Measured: `grok-4.6` is `maxTokens: 500000` under `xai` and `128000` under `github-copilot`, the Copilot resale tier cap.
- Treat `maxTokens == contextWindow` as a sentinel, not a cap. The entry means the surface publishes no per-request output limit. The `openai-responses` wire clamps the request to `min(requested, model.maxTokens, OPENAI_MAX_OUTPUT_TOKENS=64000)` (`pi-catalog/src/provider-models/openai-compat.ts`), so the honest pin on that transport is `64000`. Cite that line in a comment so the next reader does not undo it.
- Normalize `thinking.mode` to the transport. `anthropic-adaptive`, `anthropic-budget-effort`, and `budget` are `anthropic-messages` wire shapes. Behind an `openai-responses` or `openai-completions` gateway they have no representation. Ladders are per model, not per family: `grok-4.5` omits `xhigh` because xAI clamps it to `high`. The GPT-5.6 line adds `max` where 5.4 and 5.5 stop at `xhigh`. On `anthropic-messages` (incl. via `proxy` discovery), keep the catalog's native mode; do not downgrade to `effort`.
- Take price from the portal, only price; the biller wins over the catalog on `cost`. Portals render decimals with a comma (`$25,000/1M` is $25.00). An all-zero row is a free tier, not a missing price. Portal-unroutable rows are unroutable on that account. Fast-mode multipliers and long-context tiers affect displayed cost only; do not model them.
- Override only what discovery misses. Cost is always zeroed for custom providers, even on a referenced id, so a cost-only override is still needed. Never hand-copy `thinking` effort arrays onto referenced models.
- Put an api-wide wire quirk in provider-level `compat`, not per model. `model-registry.ts` `#applyProviderCompat` applies it to discovered models, and `mergeCompat(model, provider)` gives the provider value precedence per key — so a provider-level flag overrides even per-model compat baked by `discoverProxyModels`. `modelOverrides` fields shape one id, and provider-level `compat` shapes the whole provider.
- Map vendor fields onto the schema keys only. `modelOverrides.<id>` accepts name, reasoning(bool), thinking, input (`["text","image"]`), supportsTools, cost, premiumMultiplier, contextWindow, maxTokens, omitMaxOutputTokens, headers, compat, contextPromotionTarget, compactionModel, remoteCompaction. No `temperature`, no `budgetTokens`. `maxOutputTokens` maps to `maxTokens`, `modalities.input` to `input`. A `thinking` block must carry `mode` plus one of `efforts`/`levels`/`minLevel`+`maxLevel`.

## Traps

- Effort is stripped unless the provider opts in. `openai-shared.ts` resolves `omitReasoningEffort` from `compat.omitReasoningEffort || !compat.supportsReasoningEffort`, and host detection cannot recognize a reseller, so pin `compat.supportsReasoningEffort: true` once at provider level. Per id write only `thinking: {mode: effort, efforts: [...]}` and leave `requiresEffort` unset so `off` stays selectable. Anchor repeated ladders with YAML anchors: `claude-opus-5: &five_tier` and `claude-opus-4-8: *five_tier`.
- Sonnet 4.5 advertising 1M context: pin `contextWindow: 200000`. That tier is beta-gated behind `context-1m-2025-08-07`, which omp never sends on any wire (including `anthropic-messages` via proxy discovery). 4.6+ and 5 are natively 1M and keep it. Leave cost zeroed: the reseller tariff is not the Anthropic list price.
- Do not fan out probes: these gateways rate-limit, so parallel or top-effort (`max`/`xhigh`) turns time out, and timeouts measure throttling, not availability. One turn at `low` or `high` is the whole proof. HTTP 400 `not available in the model catalog` = the gateway advertises ids its router will not serve, an upstream defect rather than an effort rejection; check the 400-request log before concluding anything. Bogus `reasoning_effort` returning 200 means the channel tolerates/ignores the field — it cannot enumerate the accepted ladder; take the ladder from the first-party catalog instead.
- Before deleting any override, prove it inert: strip it, re-run the listing, restore. An identical listing means dead config, so cut it. A different listing means it is load-bearing even if the id is currently unserved.
- `omp models <provider> --json` returns `{"models":[{id,name,contextWindow,maxTokens,reasoning,thinking},...]}`, not a bare array — and exposes no per-model `api` field, so verify wire routing with a live `omp -p --model <provider>/<id>` smoke call instead. Id sets differ per gateway (dated/undated aliases, missing generations); never copy another provider's block. Unreferenced ids show the fallback (`contextWindow: 128000`, `maxTokens: 32768`, `reasoning: false`, `thinking: null`); that diff is the override work-list. Cross-check `~/odin/omp/packages/catalog/src/models.json` against `provider-models/openai-compat.ts`; the generated file can lag.
- Vendor accepts only `tool_choice: "auto"`: pin `compat: { supportsToolChoice: false }` at provider level. `supportsForcedToolChoice: false` is not enough, because `isForcedToolChoice()` in `ai/src/utils/tool-choice.ts` exempts `undefined`/`"auto"`/`"none"`. A literal `"none"` still reaches the wire: `agent-session.ts` `setForcedToolChoice` pushes `[forced, "none"]`, and `coding-agent/src/utils/tool-choice.ts` `buildNamedToolChoice` ignores compat. `supportsToolChoice: false` hits the early `return undefined` in `mapOpenAIResponsesToolChoiceForTools`, so the server default applies.
- `includeEncryptedReasoning` is missing from `OpenAICompatFields` on purpose. `catalog/src/compat/openai.ts` defaults it to `spec.provider !== "xai-oauth"` via `buildOpenAIResponsesCompat` inside `buildModel`. Prove a claim that a resolved compat field is wrong with a `buildModel` probe, not call sites in the wrong package.
- `*-thinking` ids collapse: omp folds `X`/`X-thinking` pairs into the bare id, so overrides on the suffixed member change nothing.

## Verify

`omp models` reports per-provider counts and validates the schema; `omp models list` renders resolved context, max-out, thinking ladder, and image support:

```bash
omp models 2>&1 | grep -E '<provider>|error'
omp models list 2>&1 | grep -A12 '^<provider>'
omp models <provider> --json
python scripts/yaml_consistency.py   # in ~/.omp/agent
```

Key hygiene:

```py
keys = yaml.safe_load(open('models.yml'))['providers'][p]['modelOverrides']
ids  = {m['id'] for m in listing(p)}
keys - ids            # orphaned override keys -> must be empty
claude_ids - keys     # ids left without a dial -> must be empty
```

One bogus-property curl returning the 400 naming the property proves route + key.

Finish with one real end-to-end run that exercises each routed wire: `omp -p --model <provider>/<id> --no-pty "Reply with exactly: ok"` — do it once for an anthropic-routed id, once for a completions-routed id, and once for a responses-fallback id. A 503 `channel:protocol_unsupported` under `openai-models-list` discovery is the signature that `proxy` discovery was needed.
