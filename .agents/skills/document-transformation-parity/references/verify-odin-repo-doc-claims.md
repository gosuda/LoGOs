---
name: verify-odin-repo-doc-claims
description: 'Use when editing README or docs/specs in the ODIN Claude plugin or outline-driven-development repos. Ground every count, plugin id, and gate claim with a live command before shipping. Not for landing the commits afterwards, in any landing mode. Use `odin-plugin-land-commits`.'
---

# Verify ODIN repo doc claims

Prose in `~/.claude/claude` (odin-claude-plugin) and `~/.claude/outline-driven-development` asserts counts, plugin ids, and gate lists that drift silently. Ground each one with a live command rather than reusing a number from earlier in the session.

## Procedure

1. Count skills and plugins with the right commands:
   - Skill count: `find plugins -type f -name SKILL.md | wc -l`. The `gh skill publish --dry-run` number in dated run-records is historical, not current.
   - Plugin count, release version, and ids: use the catalog snippet in step 2.
   - Local pre-commit gates: count `- id:` under `repo: local` in `.pre-commit-config.yaml`. Upstream `pre-commit-hooks` and `tombi` hooks are separate.
   - Per-plugin skill count:
   ```bash
   for p in plugins/*/; do printf "%s %s\n" "$(basename $p)" "$(find $p -name SKILL.md | wc -l)"; done | sort -k2 -rn
   ```
   - Justfile task names: `grep -n '^[a-z-]*:' Justfile`. Tasks are default, render, check, validate-skills, and verify. There is no `hooks` task.
2. Avoid the catalog schema trap. `catalog/plugins.json` has top-level keys `schema`, `releaseVersion`, `marketplace_name`, `owner`, `repository`, `license`, `entries`. There is no `plugins` key, and entries use `id`, not `name`. A query written from memory raises `KeyError`:
   ```python
   import json, collections
   d = json.load(open('catalog/plugins.json'))
   print(d['releaseVersion'], len(d['entries']))
   g = collections.defaultdict(list)
   for e in d['entries']:
       g[e['category']].append(e['id'])
   ```
3. Capture prek's own exit status. Piping through `grep` or `tail` reports the pipeline's status and hides a failure:
   ```bash
   prek run --all-files > /tmp/prek.out 2>&1; echo "PREK_EXIT=$?"
   ```
   Check the `PREK_EXIT` value, not the output.
4. Keep historical and present-tense numbers straight. A dated dry-run transcript records what a run printed and stays verbatim. A present-tense sentence about the tree gets synced to the current measurement. When unsure, leave it and report it.
5. Check EN/KR parity. `README_kr.md` mirrors `README.md`. Check heading order, plugin-id sets, and links after any edit:
   ```bash
   diff <(grep -o 'odin-[a-z-]*' README.md | sort -u) <(grep -o 'odin-[a-z-]*' README_kr.md | sort -u)
   ```
   Renaming a heading breaks its TOC anchor in both files. Re-derive anchors after any rename.
6. Land commits through the landing procedure. Both checkouts are write-jailed submodule pointers. Use `odin-plugin-land-commits` for the clone-and-transplant flow. Repository description and other GitHub metadata are remote. Report the exact command for the user instead of running it.

## Traps

- `check-voice` rejects a bold run of five or more lines with two or more colon-bearing labels. A scannable facts list must use plain bullets, not label-colon pairs.
- The gate table's Gate column names the invocation, for example `check-carriers --self-test`, not the hook id. The existing rows set that convention.
- Reusing a count from earlier in the session is the main failure mode this skill exists to prevent.

## Verify

- Every count in the doc has a command that reproduces it.
- `catalog/plugins.json` parses without `KeyError` and the printed ids match the text.
- `PREK_EXIT` is 0 and was read from the variable, not the pipeline.
- The `README.md` and `README_kr.md` `odin-*` id sets match after any id change.
