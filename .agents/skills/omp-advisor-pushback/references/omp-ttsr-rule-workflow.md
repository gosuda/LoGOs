---
name: omp-ttsr-rule-workflow
description: 'Use when authoring, validating, compressing, or porting omp TTSR and rulebook rules: frontmatter buckets, regex conditions, self-scan safety, catalog and verify gates, and multi-format campaigns. Not for moving doctrine content into new rule files: use thin-always-loaded-doctrine-into-glob-rules.'
---

# Run the omp TTSR and rulebook workflow

Rules live under `~/.omp/agent/rules/` or `<repo>/.omp/rules/`. Conditioned rules are registered by the TTSR manager, and rulebook rules are addressable through `rule://`.

## Rule buckets

- A TTSR rule carries `condition` or `astCondition` in frontmatter and is registered by the TTSR manager.
- An always-apply rule sets `alwaysApply: true` with no TTSR condition, and its body is injected into the system prompt on every turn.
- A rulebook rule carries `description` with optional `globs`, no TTSR condition or `alwaysApply`, is addressable through `rule://`, and is surfaced for matching domains.

`alwaysApply` ignores `globs`. Never use `alwaysApply` for code-file-scoped guidance: use a rulebook rule (`description` plus `globs`) or a TTSR condition scoped to edit or write streams.

## Frontmatter contract

- TTSR frontmatter template:

```yaml
---
description: "Short action-oriented description"
condition:
  - "regex literal"
scope: "tool:edit(*.py), tool:write(*.py)"
---
```

- Allowed TTSR keys are `description`, `condition`, `astCondition`, `scope`, `interruptMode`, plus `globs` and `alwaysApply`.
- Regex conditions use JavaScript `new RegExp(pattern)` with no flags.
- No inline `(?i)`: encode case variants explicitly.
- `.` does not cross newlines.
- `^` and `$` are not multiline anchors.
- YAML double-quoted strings unescape backslashes: write `"\\."` for a literal dot and `"\\("` for a literal parenthesis.

## False-positive rules

- Do not encode absence checks in regex, such as a missing C cleanup or `UPDATE` without `WHERE`: use rulebook guidance or `astCondition`.
- Avoid generic tokens common in valid code.
- Regex cannot track nesting: for Python annotation-like shapes prefer `astCondition` when valid dict literals could contain `key: list`.
- Keep a return-annotation regex when the marker is unambiguous, such as Python `-> list`.
- For C++ manual locking prefer `.unlock()` over `.lock()`, because `.lock()` also matches `std::weak_ptr::lock()`.
- When a stream signature is noisy but guidance is wanted, make it a rulebook rule with `description` plus `globs`, not a TTSR.

## Procedure

1. Write the rule file with one of the three bucket frontmatters above.
2. Probe firing and non-firing on representative snippets:

```bash
omp ttsr test --source tool --tool write --path .outline/worktree/probe.py 'import pandas as pd'
omp ttsr test --json --source tool --tool write --path .outline/worktree/probe.ts '/* TODO: implement */'
omp ttsr list
omp ttsr scan --directory .outline/worktree
```

3. Confirm `astCondition` patterns with `ast-grep run` on a temp file or `omp ttsr test --json` on representative snippets, because working patterns can show `ERROR` nodes that are not failures.
4. Run the Python gate with a long timeout, one `omp ttsr test` subprocess per fixture:

```bash
python scripts/ttsr_verify.py --json
```

5. Require every result to have `fatal: false` and `exit: 0` across the six checks below.
6. Add at least one positive and one negative fixture for every condition-bearing TTSR rule. Include explicit negatives for the false-positive risks that shaped each pattern, and run probes for high-risk patterns.
7. After any rule or fixture edit, regenerate the catalog:

```bash
python scripts/gen_ttsr_catalog.py --write
```

## Gate checks

- `fixtures`: declared positives and negatives match actual firing.
- `self-scan`: rule files trip no rule.
- `catalog`: counts agree, no problems.
- `frontmatter`: closed sets and cross-field invariants hold.
- `loader`: registers without duplicates.
- `coverage`: every condition-bearing TTSR rule has fixture coverage.

## Multi-format campaigns

- Scope: porting a taxonomy or mistake ruleset across formats (`md`, `tex`, `typ`, code).
- Advisory prose detector: `ruleClass: advisory-ttsr`, `interruptMode: never`, `surface: docs-prose`, `fileContexts: [docs-prose]`, plus `condition` and `scope`.
- Rulebook guidance: `ruleClass: rulebook-only`, `surface: docs-prose` or `code-rulebook`, `globs`, and no `interruptMode` or `condition`.
- `RULE_CLASSES={hard-block,rulebook-only,advisory-ttsr}`, `SURFACES={code,code-rulebook,docs-prose}`, `INTERRUPT_MODES={always,never}`.
- `advisory-ttsr` implies `never`, `hard-block` implies `always`, `rulebook-only` omits `interruptMode`, and `bucket == ttsr` exactly when `ruleClass != rulebook-only`.
- No `ruleClass`-`surface` restriction exists, and `fileContexts` is not validated.
- Drop engine-dependent mistakes: raw Unicode math and curly quotes in `.tex` are valid under XeLaTeX and LuaLaTeX with `unicode-math` and `csquotes`, not reliable detectors.

## Self-scan safety

- `ttsr_verify.py` runs `omp scan RULES_DIR` over only `*.md` rule files and fails on any match.
- Markdown-scoped rules scan the whole corpus, including themselves. Use `[Xx]` bracket case notation so literals cannot self-match, paraphrase bad examples in bodies, and never put two real trigger words in one clustered window.
- Rules scoped to non-`.md` formats (`.tex`, `.typ`, code) are self-scan-safe because they are not in `RULES_DIR`.
- For common words the shippable floor is a clustered pair such as `(TELLSET)[\s\S]{0,160}(TELLSET)`: a single-occurrence ban of `just`, `actually`, or `genuinely` fails self-scan.

## Delegated slices and deterministic cloning

1. Fan out family slices to workers. Each worker writes rule `.md` files and a `.outline/worktree/<slice>-fixtures.json` fragment, a bare JSON array.
2. Iterate with `omp ttsr test --json --source tool --tool write --path .outline/worktree/p.<ext> '<snippet>'`, run a self-scan check, and never touch committed fixtures, the catalog, or verification scripts.
3. Engineer format-neutral regex once, then clone in `eval`: string-replace each rule's scope glob token into new `tex-slop-*` and `typ-slop-*` files. Transform fixtures by swapping the id and rule prefix and the path extension, and leave snippets unchanged.
4. Beamer has no distinguishing `.tex` extension: scope with `*{beamer,slides,slide,talk,presentation,deck,lecture,seminar}*.tex`, retain generic `*.tex` as the universal net, and name fixtures by convention.
5. Use the one clean Beamer detector, verbatim and without `[fragile]`:

   `\\begin{frame}(?![^\\n]*fragile)(?:(?!\\end{frame})[\\s\\S]){0,N}?\\begin{(verbatim|lstlisting|minted|semiverbatim)}`

   Its tempered span cannot cross frames.

6. Merge worker fragments into `rule-fixtures/ttsr-fixtures.json` and check for id collisions. Run `python3 scripts/gen_ttsr_catalog.py --write`, then `python3 scripts/ttsr_verify.py --json`: green means `fatal: false` and `exit: 0` everywhere. Smoke-test cross-format probes and a scope-isolation negative: prose rules must not fire in code files.
7. Deduplication against an existing family is valid only when both cover the same extensions. Independent per-format families need the full taxonomy on each extension or coverage gaps result.

## Compress rule bodies

- Edit only the body below the closing frontmatter `---`. Never change frontmatter bytes: `description`, `condition`, `astCondition`, `scope`, `ruleClass`, `interruptMode`, `surface`, `fileContexts`, `globs`, their order, quoting, and whitespace remain identical.
- Compact reminder shape has three moves. Lead with one imperative directive tightening the existing opener. Give a `Use instead:` sentence or up to four concrete fixes. Add an `Allowed exception:` sentence only when the original had exceptions.
- Non-`md-*` bodies are prose-only: state the fix in one clause, for example `centralize cleanup at a single goto label reached on every error path`.
- Delete every `## Why`, structural `## ` heading, teaching table, redundant explanation, and extra example.
- `Use instead:` and `Allowed exception:` are inline labels, never headings or bold.
- Keep the body near 10 lines and 550 characters. Batch rewrites by language prefix, and the orchestrator runs the gate once.
- Non-`md-*` bodies take no fenced code blocks or structural headings. An `md-*` body may retain exactly one existing self-scan-proven fenced demonstration when markdown-tell examples are necessary. Copy that fenced demo unchanged from the baseline and do not invent replacements. A `## ` line inside a fenced demo is not a structural heading, so ignore fenced regions in heading checks.
- omp injects `rule.content` on every TTSR fire and re-injects it after the repeat gap. `omp ttsr scan rules/` scans every `.md` rule file, so leaned bodies must avoid markdown tells. The tells are five or more dash runs, two or more consecutive `**Label:** sentence` lines, title-case headings with a minor word, or emoji. A bare prose tell can self-trip.
- Each `md-*` rule MUST retain exactly one existing fenced demo copied byte-for-byte from `HEAD`.

## Proof gates

1. Prove frontmatter byte identity directly, not via diff hunk line numbers. Compare the `---`-delimited block in `git show HEAD:<file>` with the worktree for each `rules/*.md`:

```bash
fm() { awk '/^---$/{c++;next} c==1; c==2{exit}'; }
for f in ~/.omp/agent/rules/*.md; do
  p=${f#"$HOME"/}
  [ "$(git -C ~/.omp/agent show "HEAD:$p" | fm)" = "$(fm < "$f")" ] || echo "FM CHANGED: $p"
done
```

   Zero output is the proof. Make it non-vacuous: show the sample has lines, and a one-byte mutation changes it.

2. After a body rewrite run with a long timeout: `python scripts/ttsr_verify.py --json`, requiring `exit: 0` with `fatal: false` for every check and self-scan `0 match`.
3. Run `python scripts/gen_ttsr_catalog.py --write` and require byte-identical `rule-fixtures/ttsr-rule-catalog.json`. The catalog stores no body field, so any diff means frontmatter drifted.
4. Measure body characters before and after, then report saved total and percentage. Assert no non-`md-*` fences, no structural headings outside fences, and expected `md-*` fence counts.
5. Run representative probes, including:

   ```bash
   omp ttsr test --json --source tool --tool write --path .outline/worktree/p.ts 'const x = y!'
   ```

   This must fire `ts-non-null-assertion`, and an applicable markdown probe must fire `prose-ai-formatting-tells`.

6. Report changed scope, reduction metrics, gate results, catalog idempotence, probes, and the frontmatter proof. A frontmatter-only summary is insufficient.

## Traps

- Nested `omp -p` probes can miss TTSR: different tool path or missing incremental tool-call deltas. Probe with `omp ttsr test` directly.
- Never put a literal `rule://new-rule` URI in a bash command: the harness pre-resolves internal URIs against a stale controller-session registry. Prove file and catalog presence, and rely on the Python gate's `loader` check as the registration arbiter.
- `ast-grep --debug-query=ast` is not decisive for Python metavariables. Confirm with `ast-grep run` on a temp file or `omp ttsr test --json` on representative snippets.
- Set the harness timeout around 600 seconds. Do not invent skip flags: the script accepts only `--json` and `--omp`, and skipping omp omits fixtures, self-scan, and loader checks.
- The gate is deterministic: do not rerun green.

## Verify

- `python3 scripts/ttsr_verify.py --json` reports `fatal: false` and `exit: 0` for every check, including self-scan `0 match`.
- `python3 scripts/gen_ttsr_catalog.py --write` leaves `rule-fixtures/ttsr-rule-catalog.json` byte-identical, and the frontmatter proof loop prints nothing.
- Representative probes fire their named rules, including `ts-non-null-assertion` and `prose-ai-formatting-tells`.
