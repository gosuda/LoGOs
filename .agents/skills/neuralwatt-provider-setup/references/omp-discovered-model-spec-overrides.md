---
name: omp-discovered-model-spec-overrides
description: "Fix wrong context, max output, thinking ladder, or images for discovered models in omp models.yml via modelOverrides grounded in vendor docs."
---

# Override mismatched specs of discovered models

Use when `discovery: openai-models-list` gives wrong limits for a custom provider in `~/.omp/agent/models.yml`.

## Procedure

1. Get the real ids from the server. Do not trust the docs list alone:
   `curl -s -H "Authorization: Bearer $KEY" $BASE/models | jaq -r '.data[].id'`
   Gateways often expose aliases (for example `zro/<id>`) and retired or private ids.
2. Get the current resolved specs: `omp models <provider>` (table) or
   `omp models <provider> --json | jaq -c '.models[] | {id,contextWindow,maxTokens,reasoning,thinking,input}'`.
   The resolved JSON wraps the array in `.models`; a bare `.[]` prints nothing.
3. Read every per-model docs page. The index page often lists only context. Max output, modalities, and effort ladders are on each model's own page. Also check any retired-models page for reroutes.
4. Prefer the machine-readable catalog over prose docs when the gateway publishes one. Neuralwatt's `/v1/models` carries a `metadata` block per row: `capabilities.vision`, `capabilities.reasoning`, `reasoning.supported_efforts`, `reasoning.default_effort`, `reasoning.mandatory`, `limits.max_output_tokens`, `pricing`. Read it with one `jaq` pass into a table, then generate the YAML from that table rather than transcribing by hand.
5. Override only fields that do not match. Alias ids are separate rows, so give each one its own key. Use a YAML anchor so twins stay in sync:
   ```yaml
   modelOverrides:
     some-id: &p_some
       maxTokens: 64000
     alias/some-id: *p_some
   ```
   Share one anchor across ids whose ladder, default, and mandatory flag all match, even when the ids are unrelated models; the anchor names the shape, not the vendor.
6. Retired ids that reroute: copy the specs of the target model.
   Virtual router ids (`auto`): use the tightest limits and the effort levels that all routed models share. Say in the report that this is an inference.
   Ids not in the docs: leave them as they are and report them. Do not invent numbers.
7. Verify with `omp models <provider>`. Check that the alias rows changed too.
8. Diff the resolved listing against the live catalog programmatically, not by eye: for every id compare ladder, `reasoning`, `image` membership, and `maxTokens`, and print only the diffs. A green schema check proves the YAML parses, never that the numbers are right.

## Trap: discovery cannot see a vendor `metadata` block

`discoverOpenAIModelsList` (`model-discovery.ts`) reads only `id`, `max_model_len`, `context_length`, `input`, `input_modalities`, `output`, `output_modalities`, `architecture`, and `mode` from each row, then falls back to the bundled catalog reference. A vendor extension carries nothing. Neuralwatt publishes vision under `metadata.capabilities.vision` and the output cap under `metadata.limits.max_output_tokens`, so every id resolved to `input: [text]` and `maxTokens: 32768` — 27 rows wrong on two axes at once, with a plausible-looking table.

Consequence: for such a provider, expect to pin `input` and `maxTokens` on **every** id, aliases and canonically-named ids alike. A row whose id matches the bundled catalog is not automatically right; discovery only consults the reference for fields the vendor omitted.

## Trap: `maxTokens` above the transport clamp is a lie

`applyCommonResponsesSamplingParams` (`ai/src/providers/openai-shared.ts`) sends
`min(requested, model.maxTokens, OPENAI_MAX_OUTPUT_TOKENS = 64000)` on the `openai-responses` wire. A catalog row publishing `meta.llm`-style per-request caps of 393216 must still be pinned at 64000, because no request can ask for more. Pin the clamp, cite it in a comment, and pin a genuinely lower vendor cap where one exists.

## Trap: `off` silently becomes the lowest level

`thinking.requiresEffort` and the ladder do not control the off switch. `resolveOpenAICompatPolicy` picks a `reasoningDisableMode`; with none configured it returns `lowest-effort`, and the responses policy then sends the model's lightest real rung instead of `reasoning.effort: "none"`. `--thinking off` therefore still reasons.

`reasoningDisableMode` exists in `catalog/src/types.ts` and `compat/axes.ts` but is **not** in `ModelsConfigSchema`'s compat fields, so `models.yml` cannot set it — an unknown key fails validation. There is no config-only fix today; a correct ladder plus a comment recording the gap is the honest maximum.

Prove this per provider rather than assuming either way: a raw `curl` that returns zero reasoning tokens for `{"reasoning":{"effort":"none"}}` proves the *gateway* honors off, not that omp sends it. The acceptance test is `omp -p --model <p>/<id> --thinking off --print-thoughts "<prompt>"` printing no reasoning block. Run it; do not infer it from the direct probe.

Also probe `requiresEffort` from the live contract: Neuralwatt's `glm-5.3` returned 54 reasoning tokens for `effort: "none"`, which is what justifies `requiresEffort: true` on those ids and only those.

## Trap: the thinking override is silently dropped

`applyModelPatch` (pi-coding-agent `src/config/model-patch.ts`) applies `patch.thinking` only when `buildModel` keeps a thinking surface. If no bundled catalog reference covers the id, compat reports no effort support. In that case the `thinking` block is discarded, and the table shows `yes` instead of the ladder.
Fix: probe the wire first, then pin compat on that override (or once at provider level when every model needs it):
```yaml
compat:
  supportsReasoningEffort: true
```
To probe, send `POST $BASE/responses` with `{"model":..,"input":"hi","max_output_tokens":16,"reasoning":{"effort":"<lvl>"}}` for each level. Also send a level the docs do not list, as a negative control. If that level also returns 200, the gateway may ignore the field — a `400` naming the accepted literals is the stronger signal.

## Notes
- List efforts lowest-first. Valid order: `minimal|low|medium|high|xhigh|max`. `none` is not an omp effort word; it is the off control.
- `defaultLevel` is read by model controls and SDK selection (`session/model-controls.ts`, `sdk.ts`), so pin the vendor's published default; do not let the first list entry imply it.
- `input: [text, image]` is redundant with `text`, which is implied; write it only where vision is real.
- Leave `cost` unchanged unless the user asks. An explicit `cost` is a flat-price override. Where the gateway bills per token and publishes the numbers, pinning them is legitimate but expands scope; say so in the report.
- Put a dated comment above each override that names the docs URL or the live probe as its source.
- After editing, run the repo's own gate as well: `python3 scripts/yaml_consistency.py` in `~/.omp/agent`.
