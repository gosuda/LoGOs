---
name: skills-best-practices
description: 'Use when creating a skill directory, drafting procedural skill instructions, or optimizing skill metadata for discoverability under the agentskills.io spec. Not for general documentation, library code, or README files.'
---

# Making a skill worth loading

You shape a small directory an agent can discover, load cheaply, and follow without guessing. The work is done when the skill routes to the right jobs, reads fast, and leaves no point where the reader must invent a missing fact.

Only named, authorized local file writes proceed without asking; destructive operations, overwriting files outside the explicit write set, or touching live data boundaries still require explicit confirmation. Never publish, install, commit, or touch remote state from here.

What you start with: the job the skill covers, which is required. An existing draft, schema, or helper script to fold in is optional. If the job itself is vague, sharpen it before writing; a skill with no crisp trigger never routes.

## Giving the skill a name that routes

Pick a `name` of 1-64 characters: lowercase letters, numbers, and single hyphens only, starting and ending alphanumeric with no consecutive hyphens. The directory carrying `SKILL.md` must bear exactly that name (name `angular-testing` lives in `angular-testing/SKILL.md`).

Draft a `description` of at most 1,024 characters stating when to load the skill ("Use when...") and when not to ("Don't use for..."). Use neutral capability phrasing: the validator treats first/second-person pronouns (`I`, `me`, `my`, `we`, `our`, `you`, `your`) as STYLE WARNING and exits with code 1. Eliminate all flagged pronouns before considering metadata valid.

Validate the pair from the skill root directory before doing anything else:

`python3 scripts/validate-metadata.py --name "[name]" --description "[description]"`

If it exits nonzero, read the `stderr` output, fix exactly what it flags, and re-run until it exits 0 with SUCCESS.

## Adding only the folders the skill earns

Start with the root directory named for the validated `name`. Add a subfolder only when the skill has content that belongs there; never create empty placeholder directories:

* `scripts/` holds tiny single-purpose CLIs for fragile work: regex, intricate parsing, or repetitive deterministic logic. Scripts you write stay readable through structure and semantic names, with no commentary or ordinary comments beyond the minimal floor for legal notices, safety hazards, or non-obvious module invariants.
* `references/` holds bulky context the main file cannot afford: schemas, API notes, rule sets. Keep every file exactly one level deep.
* `assets/` holds output shapes the agent must reproduce: templates, JSON schemas, static files. Keep every file exactly one level deep.

Durable documentation follows default non-creation: record only material generalized invariants, explicit scope limits, and mechanical enforcement rules. Never create incident diaries, narrative logs, or temporary workarounds. Skill directories carry no `README.md`, `CHANGELOG.md`, or installation guides.

All paths named in `SKILL.md` resolve relative to the skill root directory (not the caller repository) and use forward slashes (`/`).

## Writing instructions the reader can follow

Open `assets/SKILL.template.md` for the shape of a minimal skill, then write this skill in its own words. Use semantic, descriptive names throughout; never use opaque IDs, cryptic hashes, or meaningless acronyms. Use domain-native terms consistently throughout ("template" in Angular means the same thing every time). Say plainly what to do in the order it happens, and put each condition, input, permission limit, and recovery exactly where the reader needs it.

Keep the main `SKILL.md` under 500 lines. When a schema, rule set, or procedure threatens that budget, move the bulky part to `references/` or `assets/` and name the file at the point of need so the agent reads it only then (for example, reading `references/[context-file].md` conditionally when that decision arrives). Do not force artificial router skills or subskill dependencies when a direct procedure suffices; only decompose into focused sibling skills if separate, self-contained procedures genuinely warrant it.

When writing tests or verification logic in scripts, employ only independent invariant or adversarial test oracles capable of genuine fault detection and refactor resilience; ban weak assertions, fixture-mirroring echo tests, and tautological mocks.

Before handing back, hunt the places where the reader would have to guess and close them: every referenced file exists at its stated relative path, every placeholder has a source, every branch says what decides it.

## Covering failure where it lives

Say what each fragile step does when it breaks, next to the step itself: what a validator error means and which field to rewrite, which missing configuration stops the run, what to do when a script exits nonzero. When the draft threatens the 500-line budget, extract the largest bulky block into `references/` rather than trimming meaning. Offload genuinely complex logic to the repository's standard CLI or an external tool instead of growing a second library inside `scripts/`.

## What you hand back

A discoverable skill directory with valid metadata (clean exit 0 from validator), lean instructions that fit their budget, only the supporting files the job needs, semantic naming, and evidence you walked the checklist at `references/checklist.md`.
