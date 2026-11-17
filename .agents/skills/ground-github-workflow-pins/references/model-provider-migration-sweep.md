---
name: model-provider-migration-sweep
description: 'Use when swapping an LLM model slug, provider route, or API-key scope in an agent codebase, to find every stale site and prove the new route live. Not for general dependency upgrades.'
---

# Model and provider migration sweep

A model swap looks like a config edit and is not. The slug lives in one
registry; the *claims about* the slug live in prompts, docstrings, operator
docs, ADRs, and the env template. A green test suite proves none of them.

## The grep gap that survives every suite

Searching the slug alone is the dominant miss. Search both forms, always:

```bash
# slug form
grep -rn "gemini-3\.7-flash" src/ tests/ scripts/ docs/ --exclude-dir=__pycache__
# prose form — the one that gets missed
grep -rn "Gemini 3\.7\|3\.7 Flash" src/ tests/ scripts/ docs/ --exclude-dir=__pycache__
```

Prose sites are not cosmetic. A model label inside prompt text is an identity
the running model reads: leave it stale and the agent is told it is a model it
is not. Check specifically:

- prompt fragment bodies and role overlays
- the orchestrator's member roster / delegation text
- package and factory docstrings
- registered agent display names

Agent ids and judge ids are contracts: never rename them. Only human-readable
labels change.

## Sites outside the obvious directories

A sweep scoped to `docs/` misses the files a human copies first. Check every
one on every provider or key-scope change:

- `.env.example`: key-scope comments go stale silently and cost a failed
  startup before anyone opens the deployment guide
- `render.yaml` / deploy manifests: confirm the key is declared
- operator deployment docs: credential scope, billing, incident routing
- the boot-time registry guards themselves

Phrase key scope against the *pin set name*, never a slug list:

> required on every worker; the pinned slugs in `OPENROUTER_ROUTED_MODELS` route here

A slug list restales on the next pin. A set name does not.

## Correcting an ADR without erasing it

ADRs are append-only. When a prior amendment's rollback procedure becomes
wrong:

1. Append a new amendment carrying the corrected state and procedure.
2. Put a `> SUPERSEDED — do not follow.` blockquote **directly above** the
   stale paragraph, pointing at the new amendment.
3. Leave the stale prose verbatim.

Stating the correction only downstream is not stating it: an operator reads
top-down and reaches the trap first. Deleting the old paragraph is worse: the
corrected procedure then has nothing to correct, and the next reader cannot
tell whether the requirement was always there or was learned.

Do not restate a mechanism owned by another ADR. Point at it. Duplicated
facts are what drift.

## Prove the route live, not on the object

Asserting `model.service_tier == "flex"` proves a field was set. Two further
proofs are cheap:

```bash
# 1. the parameter reaches the outgoing request body
model.get_request_params().get("service_tier")

# 2. the provider actually serves it
curl -s $BASE/chat/completions -H "Authorization: Bearer $KEY" \
  -d '{"model":"<slug>","service_tier":"flex","max_tokens":300,...}' \
  | jaq '{served: .service_tier, provider, finish: .choices[0].finish_reason}'
```

Reasoning models spend the budget before emitting: a 16-token cap returns
empty content and reads like a failure. Use ~300 tokens for a probe.

Then construct the real agent and assert identity end to end: name, model id,
base URL, tier, and that the prompt text contains the new label and not the
old.

## Kill the mutant before trusting coverage

Claiming a guard is covered is a mutation question. Break it and watch:

```bash
sed -i 's|("openai/", "google/")|("openai/",)|' src/models/openrouter.py
pytest -q     # expect a named failure
git checkout src/models/openrouter.py
```

A test that stays green under the mutation tests nothing. Do not bolt the same
assertion onto a second test "for safety": one mutant, one grave, or triage
gets noisy.

## Alias and registry tables

When a slug pins to a provider outside the default route, it usually has no
wire ID in the default provider's catalog. A placeholder entry satisfies a
key-set guard while being unverifiable; that is a lie the guard keeps green.
Exempt pinned slugs from the alias table instead, and make the boot guard
subtract the pin set. Keep the reverse sweep strict so a re-added alias is
flagged.
