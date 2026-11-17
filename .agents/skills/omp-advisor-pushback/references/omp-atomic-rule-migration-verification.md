---
name: omp-atomic-rule-migration-verification
description: 'Use when splitting or migrating Oh My Pi rulebook guidance into advisory TTSR modules and verifying source preservation, selective triggers, and engine compatibility.'
---

# Verify an atomic omp rule migration

Use this procedure for changes to an existing omp rules corpus. Follow the repository's current verifier and metadata conventions. This procedure does not authorize commits or pushes.

## Freeze the source and ownership

1. Save the original rule texts and fixture records before editing. Record the original rulebook-index byte count and existing interruption settings.
2. Assign disjoint rule prefixes to workers. Keep shared fixture and catalog writes with one integrator. Workers return complete fixture records and a source-to-module coverage map, not competing copies of the shared JSON file.
3. Split independent review concerns, not individual sentences. Keep each directive with its exceptions, version qualifications, and rationale. Keep judgment-only guidance addressable without catch-all triggers.
4. Map exact source-body spans to final modules or existing equivalents. Check that the spans cover every non-whitespace source character. Then read the actual destination bodies: a complete span map alone does not prove that the destination contains the guidance.
5. An equivalent must cover both the directive and its relevant language/path surface. A JavaScript rule that excludes TSX is not a complete replacement for a former TSX reminder. Record the disposition of removed trigger anchors rather than assuming that body equivalence proves trigger equivalence.

## Preserve the loader contract

- Reuse the repository's frontmatter layout. Some omp corpus tooling uses a deliberately limited parser: it requires indented block lists. YAML-valid column-zero lists or inline arrays can appear empty to that parser. Read `scripts/ttsr_common.py` before choosing serialization.
- Triggered modules use `ruleClass: advisory-ttsr` and `interruptMode: never` when the task permits advisory migration only. Residual rulebooks omit condition, scope, and interruptMode and use the repository's rulebook class/surface.
- Preserve globs and fileContexts. Do not widen a scope to make an incorrectly named fixture pass. Explicitly justify any language-specific narrowing during a split.
- Check every removed `rule://` reference, including references inside existing hard-block bodies. Point it to the concern's actual new owner, not an arbitrary successor or an empty compatibility wrapper.

## Write portable, meaningful conditions

Check the oldest supported engine, not just the current executable. In a verified migration, omp 18.1.14 accepted patterns that pinned 16.3.3 rejected.

- Do not assume inline regex flags such as `(?i)` work. For portable case-insensitive SQL keywords, use a case class for every letter so arbitrary mixed case works.
- Word boundaries belong between word and non-word characters. Leading `\\b` before `&String`, `#[inline]`, or `@tanstack/react-query` can prevent the intended match. A trailing boundary after punctuation can fail for the same reason.
- A condition list is OR, not a set of requirements that must all match.
- Match a relevant construct. Advisory reminders may fire on already-correct code, but a narrow concern must not load unrelated guidance.

## Make fixtures exercise the intended gate

- Use exactly `kind: positive` or `kind: negative`. A descriptive suffix belongs in the fixture ID, not the kind.
- A positive uses `triggeredIncludes`; a negative uses `triggeredExcludes`. Check for positive-named rows accidentally emitted with negative expectations.
- Read the current verifier before combining expectation keys. The verified repository implementation returned immediately after checking `triggeredIncludes`, so an exclusion in the same row was ignored. Give sibling exclusions separate negative rows with the same snippet and path.
- A same-language negative must use an in-scope path. A wrong-tool negative must retain the positive's valid path and snippet; otherwise it may pass only because the path is already excluded.
- Match real scoped filenames. A flattened `src-tauri-conf.json` does not exercise `**/src-tauri/tauri.conf.json`. Arbitrary `.json` does not exercise a `*package.json` rule. Use valid TypeScript configuration-object code when a rule deliberately scopes to TypeScript rather than widening it to JSON.
- Preserve original fixture records outside the migration. Integrate worker replacements by unique ID, add explicit sibling-isolation cases, and regenerate the catalog rather than editing it by hand.

## Run the final proof after writers settle

Run the repository-native commands with the actual supported executable paths:

```sh
python scripts/gen_ttsr_catalog.py --write
python scripts/ttsr_verify.py --omp <current-omp>
python scripts/ttsr_verify.py --omp <pinned-omp>
```

Run the full engine gates serially. Require zero fixture mismatches, self-scan matches, catalog/frontmatter errors, duplicate names, and coverage gaps. Also compare the expected triggered-rule names against `omp ttsr list --json`; a duplicate-only loader check does not prove that no rule was silently omitted. Run configured commit hooks after the full gates pass. Do not weaken a positive expectation merely to clear a failure.

## Prove fresh rule URI resolution

Standalone `omp read rule://name` may report `Available: none` even while `ttsr list` loads the file. In verified omp 16.3.3 source, standalone read did not populate the active-rule registry; `createAgentSession` did.

When this distinction matters, inspect the installed SDK exports and signatures. A model-free proof can create an in-memory session with extension discovery, MCP, LSP, and skills disabled; resolve every final URI through `InternalUrlRouter`; compare the returned body and sourcePath against disk; and dispose the session in `finally`. Import the router from its actual internal-URLs export, not an assumed root export. Do not set a parent-task option if it prevents active-rule registration. Verify these APIs against the installed version before using them.

## Report only what was measured

Record the always-on index bytes separately from triggered-body bytes. Label bytes divided by four as an approximate token count, not tokenizer output. Report heuristic misses and relevant co-firing honestly. Preserve user exclusions, such as a rule that must remain in the rulebook. Treat delayed advisor notices about pre-repair states as stale when final executed evidence resolves them; do not restart completed work or interpret automated notices as push approval.
