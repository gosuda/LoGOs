---
name: omp-meta-muse-wonder-setup
description: "Use when setting up Meta Model API keys or Muse Spark, Wonder, or Wonder Full in omp through the built-in meta and muse-code providers: which credential goes where, 404 model_not_found entitlement probes, Meta's tool-schema depth-10 400, and isolated-agent-dir proof runs."
---

# Meta Model API and Muse Code in omp: keys, Wonder access, traps

Checked on omp 18.10.3, 2026-10-13. `meta` and `muse-code` are built-in providers in `@oh-my-pi/pi-catalog`. They need no custom `models.yml` block and no plugin. The plugin provider `muse` (repo `~/odin/oh-my-pi-plugin-muse-code`) is a separate thing: read `skill://omp-muse-code-plugin-workflow` for it.

## Which credential goes where

- Model API key (shape `LLM|<digits>|<token>`; pay-as-you-go, or an extra key in a Meta Model API team): provider `meta` (`https://api.meta.ai/v1`, `openai-responses`). Set `providers.meta.apiKey` in `~/.omp/agent/models.yml`, or pass `--api-key` for one run.
- Muse Code subscription: provider `muse-code`. Run `/login`, choose "Muse Code (Subscription)", approve the device code at auth.meta.com. omp stores an OAuth bundle. Meta says a subscription key works only through the Muse Code CLI, and extra keys bill pay-as-you-go (dev.meta.ai/docs/muse-code/subscriptions).
- Never put a raw key on `muse-code`. `parseMuseCodeCredential` (pi-ai `registry/oauth/muse-code.ts`) runs `JSON.parse` on the credential and expects a bundle with the OAuth token and the minted key. A raw key throws `Muse Code credential is invalid`. Both `prepareRequest` and `prepareModelDiscovery` call it. A `models.yml` key also outranks stored OAuth (docs/models.md, "Auth and API key resolution order": `--api-key`, then `models.yml`, then stored OAuth), so it would shadow a working login.
- Before the key was set, `omp models` showed no `meta` section. With it, `meta (6)` appeared.

## Procedure

1. Probe access before any edit. Use `eval` (JS `fetch`) so the key stays in a variable that you delete afterwards.
   - `GET https://api.meta.ai/v1/models` and `GET https://api.meta.ai/muse-code/models` with `Authorization: Bearer <key>`. The second carries `metadata["muse-code"]` (limits, effort variants).
   - `POST https://api.meta.ai/v1/responses` with `{"model":"muse-wonder-1.0","input":"hi","max_output_tokens":16,"stream":false}`. Repeat for `muse-wonder-1.0-contributor`, `muse-wonder-full-1.0` and `muse-wonder-full-1.0-contributor`.
   - 200 means access. `404 model_not_found` means the account has no entitlement. On 2026-10-13 a pay-as-you-go key got 404 for all four ids, and no Wonder id appeared in either list. Adding `x-api-version: 1.0.0` or using `/v1/chat/completions` changed nothing. Stop here and report the remedy: config cannot fix it.
2. Cross-check with Meta's own client. From a scratch cwd run `META_API_KEY=<key> MUSE_TRANSPORT_TRACE=1 muse exec --model muse-wonder-1.0 --reasoning-effort low --max-model-steps 1 --no-session-log "Reply with exactly: OK"`. The failure reads ``model `muse-wonder-1.0` does not exist or you lack access``. The trace prints the full prompt to stderr: scrub the key and read only the last lines. `muse model-profile show <id>` accepts any id, even a fake one, so it proves nothing. `~/.local/bin/muse` is a launcher for a ~360 MB binary (`muse-bin-*`) whose strings hold no Wonder model ids and no other API base URL: do not hunt there.
3. If access is proven, set the credential only. The catalog already holds `muse-wonder-1.0` for `meta` and `muse-code` (context 1048576, max output 131072, efforts minimal to max, $4.00 input, $0.20 cached input, $20.00 output per 1M tokens). Do not add `models:` entries: they repeat catalog rows under a second name.

   ```yaml
   providers:
     meta:
       apiKey: "<key>"
   ```

   `models.yml` is git-tracked with plaintext keys and a GitHub remote. Get the user's consent before commit or push. docs/models.md also allows `apiKey: "!<command>"` and an env-var name, which keep the literal out of the file.
4. Edit surgically. A `read` of `models.yml` shows some `apiKey` values as placeholder tokens that start with `CREDENTIAL_`; the real values are on disk. Insert after the last line with `edit`. Never rewrite the file from a read view. Prove it: `git diff --numstat -- models.yml` shows `N 0` (zero deleted lines) and `grep -c 'CREDENTIAL_' models.yml` prints 0. Then run the `ModelsConfigSchema` check from `skill://omp-models-yml-model-entries` (step 8). It prints `VALID`.
5. `omp models` lists `meta/muse-wonder-1.0` from the bundled seed even when the gateway returns 404. A listing proves nothing about access.
6. Prove the wire in an isolated agent dir, not the real one. The real dir loads MCP tools and rules that can break a request for unrelated reasons.
   - `mkdir /tmp/omp-clean`. Write a `models.yml` there with only the `meta:` block.
   - `PI_CODING_AGENT_DIR=/tmp/omp-clean omp -p --no-session --thinking low --model meta/muse-spark-1.3 "Reply with exactly the two words: MUSE OK"` prints `MUSE OK`.
   - Same env, plus `--auto-approve`, with the prompt `Use the bash tool to run: echo TOOL_OK . Then reply with only the command output.` prints `TOOL_OK`.
   - Clean up: `shred -u` the temp `models.yml`, then `rip -f /tmp/omp-clean`.

## Facts from the docs (dev.meta.ai, read 2026-10-13)

- Index: `https://dev.meta.ai/llms.txt`. Each page has a `.md` twin.
- Muse Wonder (`muse-wonder-1.0`): preview. Text, image, video, audio and PDF in. 1,048,576 context. Efforts `minimal` to `max`. Model API: Standard mode only, no Contributor mode. Rate limit 3,000 RPM and 4M TPM per team.
- Muse Wonder Full: Muse Code subscription only, on the Power Usage and Maximum Usage plans. Effort `max` on Wonder does not select it. The public docs give no model id. omp's compat rules (`pi-catalog/src/compat/rules/providers/muse-code.kdl`) name `muse-wonder-full-1.0` and the `-contributor` variants. The bundled catalog has no Full row.
- [INFERENCE] After `/login` on a qualifying plan, `omp models refresh muse-code` lists the Wonder ids, because `muse-code` discovery is authoritative. Not executed yet.

## Traps

- Meta rejects tool schemas nested deeper than 10 levels: `400 JSON schema exceeds the maximum nesting depth of 10 levels (type=invalid_request_error param=parameters)`. The catalog has no compat flag for it. One bad tool breaks every turn on `meta` and `muse-code`. On 2026-10-13 the real agent dir sent 151 tools. The only offender was `mcp__rea_compare_web_captures` (schema depth 16 by node count; depth 11 passed). `--no-tools` removes built-in tools only, so MCP tools still go out.
- Find offenders from the saved 400. `~/.omp/logs/http-400-requests/*.json` holds `.body.tools`. Select the file by `.provider == "meta"`: failures of other providers (b.ai) land in the same directory all the time. Compute schema depth over `properties`, `items`, `anyOf`, `oneOf`, `allOf`, `prefixItems`, `additionalProperties` and `$defs`. Then POST each deep tool alone (`tools: [tool]`) to `/v1/responses` with a model id that 404s. Schema validation runs before model routing: 404 means the schema passed, and a 400 that names "nesting depth" means it failed. This needs no entitlement.
- Fix by dropping the tool or the server: `/mcp disable <server>` or `disabledServers` (docs/mcp-config.md). `omp config list` shows `disabledExtensions` entries such as `mcp:semgrep:semgrep`. A per-tool effect is unverified. A `--config` overlay may replace that array instead of merging it (reviewer claim about docs/context-files.md:253, unverified).
- Key hygiene. A key pasted into the prompt lives in the first user message. On 2026-10-13 two `b.ai` helper requests (`glm-5.3-flash`, `qwen3.8-flash`) carried it in the request body. The 400 logs redact the `Authorization` header but not bodies, so a body leak shows only through `grep -l <key fragment>` on the log directory. Report such a leak with its evidence: provider, model, log file. Do not name a mechanism that you did not prove. Do not delete the logs: they hold the user's debug history, and the provider already has the key. The user decides about rotation.
- State left on 2026-10-13: a `meta:` block (`apiKey` only) at the end of `~/.omp/agent/models.yml`, uncommitted. Reuse it; do not add a second one. Wonder still returned 404 at that time.

## Verify

The `models.yml` schema check prints `VALID`. `omp models` shows `meta (N)`. The isolated-dir turns print `MUSE OK` and `TOOL_OK`. A Wonder id counts as working only when its POST returns 200 and a real `omp -p --model meta/muse-wonder-1.0` (or `muse-code/...`) turn answers.
