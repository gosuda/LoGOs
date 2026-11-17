---
name: debug-omp-judge-failure
description: "Use when the eval judge() or judge_batch() call fails with \"every judge candidate failed\", when deciding why a judge-role model is unusable, or when adding a judge provider to modelRoles.judge."
---

## Recipe: why does `judge()` fail?

`judge()` runs the candidates in `modelRoles.judge` in order. The error names only the candidates that failed last, so check every candidate.

1. Read `cfg://modelRoles` and note the `judge` entry (an ordered, comma-separated list).
2. Read the error text. A 402 `billing_error` from TypeSafe means no credits. That is a provider billing problem, not a call-shape problem. Do not retry or reshape the call.
3. Probe each candidate model directly with the CLI. `completion()` in eval accepts only `smol`, `default` or `slow`, so it cannot test a specific model:
   `omp --model <provider>/<id> -p "Reply with the single word: ok"` (run with `cwd=/tmp`, not `cd`).
4. A message like `Model 'X' is a decision model and cannot be used with /v1/chat/completions. Use POST /v1/systemone.` means the model is a judge/decision model but its catalog entry uses a chat API. Judge dialects exist only for these `api` values: `typesafe` (`POST {baseUrl}/v1/systemone`), `openrouter-decisions`, `openai-decisions`, `workers-ai-systemone`.
5. Compare catalog entries in `~/.omp/agent/models.db` (table `model_cache`, column `models`). A row with `"kind":"judge"` and a decisions `api` is judge-ready. A row for the same id from another provider with `api: openai-responses` and no `kind` is not.
6. Check the source of truth for provider config in `~/.omp/agent/models.yml` and the role list in `~/.omp/agent/config.yml`.

## Known case (2026-10-31)
`neuralwatt/clef-flash` is first in `modelRoles.judge`. Neuralwatt discovery gives it `api: openai-responses`, so the chat route rejects it with HTTP 400. TypeSafe `jev` is second and had no credits. Result: every judge candidate fails.

Candidate fixes, not yet verified by a live `judge()` call:
- Add a `modelOverrides` entry for `clef-flash` under `neuralwatt` in `models.yml` with `api: typesafe` and `baseUrl: https://api.neuralwatt.com`. Whether the schema accepts a per-model `api` override is unconfirmed.
- Point the `judge` role at `openrouter/cloudflare/clef-flash`, which carries `kind: judge` and `api: openrouter-decisions`. Needs a working OpenRouter credential.

Both change user config. Ask first, and confirm with a live `judge()` call afterwards.

## Recipe: add a System One judge provider (verified 2026-10-31, SubQ)

Any server that speaks `POST /v1/systemone` (SubQ, TypeSafe, OpenJEV) uses `api: typesafe`.

1. In `models.yml` add a provider with `baseUrl` as the bare host (no `/v1`; omp appends `/v1/systemone`), `api: typesafe`, `authHeader: true`, and an explicit `models:` entry with `kind: judge`. Example: `subq` at `https://api.subq.ai`, model `subq-snap-1.1`, `contextWindow: 393216`.
2. Set `modelRoles.judge` in `config.yml` as an ordered list; the first native candidate wins and later ones are fallbacks (a chat model never stands in for a failed native judge).
3. Probe the endpoint with curl first (`POST {host}/v1/systemone`, body `{model,state,questions}`).
4. Confirm registration: `omp models --kind judge --json | grep <provider>`.
5. Prove the model that answers, in a FRESH process. The running session caches settings, so `judge()` in it can still hit the old chain and a success proves nothing. Run from `cwd=/tmp`:
   `omp -p 'run eval: b = judge_batch({"a": "x"}, {"q": {"type": "bool", "instructions": "..."}}); await b.drain(); print(b.status()["model"], b.results())'`
   `b.status()["model"]` names the selected model. `judge()` does not.

## Gate trap: scripts/yaml_consistency.py
The pre-commit `yaml-consistency` hook in `~/.omp/agent` built its provider set from `omp models --json`, which lists chat kinds only. Judge-only providers such as `typesafe` then failed as unknown. It now uses `omp models --kind all --json`. If a judge role entry fails the gate with "unknown provider", check that query first.

## Commit trap
`models.yml` and `config.yml` there often carry unrelated staged/unstaged edits. Commit only your hunks with a temporary `GIT_INDEX_FILE` (read-tree HEAD, hash-object your versions, update-index, commit), then re-apply your hunks to the real index by rewriting blobs from the real index content. `git apply --cached` of the commit patch fails on those files. Keys in `models.yml` are raw in HEAD already; warn before pushing to the GitLab origin.
