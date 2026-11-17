---
name: apply-anchored-edit-spec-plan
description: "Use when executing an approved plan whose Edit specification lists many 'Replace exactly / With' or 'Insert after/before exactly / Insert' fenced blocks per step, each step ending in a gate and a commit."
---

# Apply an anchored edit-spec plan

Use this for plans with hundreds of exact-anchor edits grouped into commit steps (for example, the DStack retro plans). Script the edits in `eval` rather than making one `edit` call per anchor.

## Load the plan
- Large `local://` plans block an unbounded `:raw` read. Read them in `:raw:N-M` chunks of 1000 lines, then join the chunks.
- Parse from `## Edit specification`. `### N.` starts a step, ``#### `path` `` names a file, and `##### name` names an edit. The op lines are `Replace exactly:`, `Insert after exactly:`, and `Insert before exactly:`. Each one is followed by a `~~~text` block, then `With:` or `Insert:` and a second block. A single edit can hold several ops. Ignore the free prose after the blocks.
- Check that the parsed op count equals the count the plan states.
- To get commit messages, split the Approach section on `\n(?=### \d+\. )` first. A single regex run with `re.S` crosses step boundaries.

## Op semantics
- Replace: the anchor must occur exactly once (`count == 1`), else stop the step. The body is the block lines joined with `\n`, with no trailing newline added.
- An empty With block deletes the anchor plus the newline after it. Then, if `s[i-2:i+1] == '\n\n\n'`, drop one newline so no double blank line remains.
- Insert after: insert `body + '\n'` after the newline that ends the anchor's line.
- Insert before: insert `body + '\n'` at the start of the anchor's line.
- Apply ops in listed order, each against the state left by the earlier ops.

## Dry run, then step loop
- Dry-run every step in memory against HEAD. Assert every anchor matches once. Compare the `'\n\n\n'` count of each file with its original to catch new blank-line runs.
- For each step: apply to disk, run the plan's behavior checks, then `just render` and `just check`, reading the exit codes from `echo $?`, never from tail output.
- Before committing, stage the edited files plus the generated surfaces (`openai.yaml`, plugin READMEs, `docs/specs/skill-index.md`). Assert that no unstaged or untracked path remains: the second porcelain column is a space.
- Commit with `git commit -F msgfile`. After the loop, list each commit's non-SKILL.md files to spot unexpected render output.
- Release step: the version literals in `catalog/plugins.json`, `AGENTS.md`, and `README.md`, a CHANGELOG insert above the previous version heading, then `just render` and `just verify`. That changes about 140 manifests, so stage them with `git add -A .`.

## Pitfalls
- `git diff` uses an external difftool here, so its output arrives as an image. Inspect text through Python slices or `git --no-pager diff --no-ext-diff`.
- Backticks inside double-quoted `sh()` strings break bash. Use single quotes around rg patterns that contain backticks.
