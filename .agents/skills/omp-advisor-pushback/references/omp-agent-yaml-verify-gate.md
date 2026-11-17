---
name: omp-agent-yaml-verify-gate
description: 'Use when adding or renaming a `verify.yml` or `pre-commit` gate in the .omp/agent suite for YAML consistency, TTSR verification, or the verify workflow name. Not for authoring TTSR rule bodies: use omp-ttsr-rule-workflow.'
---

# Add or rename a verification gate

The suite has two hard gates: TTSR and YAML consistency. A gate that is not purely changed-only local speed needs a matching full-run CI step. Keep the workflow named `verify` and the file `verify.yml`.

## Procedure

1. Put the new script under `scripts/` with stdlib-first, pure logic that is testable offline.
2. Add a local pre-commit hook to `.pre-commit-config.yaml` with `language: system`, `pass_filenames: false`, and a tight `files:` regex. Use `--changed` in pre-commit only where the script supports it.
3. Add a matching full-run step to `.github/workflows/verify.yml`. CI runs the full gate.
4. Name the workflow `verify` and the file `verify.yml`. Do not rename them to `ttsr-verify` or a gate-specific name.
5. Make `yaml_consistency.py` semantic, not syntactic. Load live values with `omp config get <key> --json` and `omp models --json`.
6. Build the known-provider set as the union of live catalog providers and the top-level `providers:` keys in `models.yml`. A provider whose live catalog fetch returns no models still counts as known. Discovery failure is a network fact, not a config defect.
7. Use only the stdlib (`json`, `re`, `subprocess`, `pathlib`) in `yaml_consistency.py`. Do not use PyYAML or `yamllint`. The `models.yml` provider scan is an indentation-keyed regex, not a YAML parse.
8. Check only `cycleOrder ⊆ modelRoles` and that `modelRoles` provider prefixes are a subset of known providers ∪ {`pi`}.
9. Do not check `task.agentModelOverrides` keys against agents.
10. Keep pure verdict helpers in `scripts/test_yaml_consistency.py` and run them without invoking `omp`.
11. Limit `--changed` to `config.yml`, `models.yml`, and `scripts/yaml_consistency.py` only.
12. Verify a new gate with unit tests, a live script run, and `pre-commit run --all-files`.

## Traps

- Do not rename the workflow to `ttsr-verify` or a gate-specific name.
- Do not treat parse-only YAML lint as consistency.
- Do not stage `config.yml` or `memories/mnemopi/mnemopi.db` unless the user explicitly asks.
- Do not hardcode a provider allowlist that omits live `omp models` discovery, except for the intentional `pi` alias.
- Do not reintroduce agent-override key checks without an explicit ask.

## Verify

Run `python scripts/yaml_consistency.py`, `python scripts/ttsr_verify.py`, and `pre-commit run --all-files`. All three exit clean.
