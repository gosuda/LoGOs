---
name: omp-rules-parallel-rebuild-campaign
description: "Use when rebuilding the omp rule tree (rules/ plus rule-fixtures/) across many families in parallel worktree slices, or when a doctrine change must cascade while the write jail denies ~/.claude/claude and ~/.codex. Covers slice disjointness proof, fixture merge integration, and the two-binary gate."
---

# Rebuild the omp rule tree in parallel slices

A 400-plus-file rename, merge, and re-fixture pass. Fan families to workers, fold the results on main one slice at a time, then prove the gate under both binaries.

## Environment facts proven in this harness

- The write jail denies every bash and `eval` write under `~/.claude/claude/` **and** `~/.codex/`. `touch` fails; `edit` and `write` also fail with EACCES there. `git clone` into `~/.claude/claude/.outline/worktree/` fails too.
- Put the claude clone at `~/.omp/agent/.outline/worktree/<name>`, and its git dir works: fetch, commit, `just render`, `just check`.
- For a carrier in `~/.codex`, clone it into the writable tree, sync and commit there, then stage the bytes for an out-of-jail `cp`. Never claim the live carrier is updated.
- `cd` is broken. Use the `cwd` field or `git -C`.
- `eval` cells that call `os.chdir` can leave main as the working directory for a later cell. One worker deleted 72 files on main that way. Give every worker worktree an absolute path and re-prove tree cleanliness before every integration step.

## Slice dispatch

1. Write the name TSV first: `old`, `slice`, `default_new`, `plan_action`. Count per slice with a `Counter` and assert the total.
2. Create one detached worktree per slice: `git worktree add --detach .outline/worktree/rules-<slice> HEAD`, then symlink `node_modules` into each. Add `.outline/` to `.git/info/exclude`.
3. Each worker brief states: its slice, its worktree path, the spec sections to follow, its ledger, the shared ledger for inherited rows, and the TSV. State that non-owned rule files and fixtures must stay untouched so the commit diff is slice-only.
4. Warn every worker up front that sibling fixtures may fail under the second binary. Otherwise each burns time re-diagnosing a foreign failure.

## Disjointness proof before integration

```python
diff = subprocess.check_output(["git","-C",wt,"diff","--name-status","HEAD~1","HEAD","--","rules/"]).decode()
# collect deleted and added/renamed stems; assert neither set intersects any other slice's old names
```

A worker's stray write to main is invisible to this check. Verify `ls rules/*.md | wc -l` on main against the expected pre-rebuild count before the first cherry-pick.

## Integration, one slice at a time

Always run the script, whether or not git reported a conflict:

1. `git cherry-pick --no-commit <sha>`.
2. Read pre-pick fixtures from `git show HEAD:rule-fixtures/ttsr-fixtures.json`; keep entries whose `rule` is neither an old nor a new name of this slice.
3. Append the slice's fixtures whose `rule` is in the new set; sort by `id`; assert `id` uniqueness.
4. Set `generatedFor`, write with `json.dumps(doc, indent=2, ensure_ascii=True) + "\n"`.
5. `python3 scripts/gen_ttsr_catalog.py --write`, `git add rule-fixtures/`.
6. Delete `.git/CHERRY_PICK_HEAD` and `.git/MERGE_MSG`, then `git commit --no-verify -C <sha>`.
7. Run `ttsr_verify.py --json --omp node_modules/.bin/omp` and require exit 0 and `fatal: false`.

## Two-binary gate

- `node_modules/.bin/omp` is the CI pin; `omp` from PATH is newer. Both must be green.
- `omp` 18.12.1 returns `triggered=[]` for every `astCondition` on C#, PHP, Ruby, and Swift. Convert those rules to regex `condition`, then re-prove. Do not narrow fixtures to hide it.
- A fixture whose owner is another slice passing under one binary and failing under the other is a pre-existing skew, not your defect. Prove it by diffing the non-owned fixture entries against `HEAD`.

## Hard-block promotion

Apply the six permitted classes only (secret, injection, unsafe contract, debug construct, unimplemented stub, swallowed error). Demote every other rule to `advisory-ttsr` even when it shipped as hard-block, and record each demotion in the log with its precedence line.

## Probes that prove behavior

```bash
env -u OMP_PROFILE -u PI_PROFILE PI_CODING_AGENT_DIR=/home/alpha/.omp/agent \
  node_modules/.bin/omp ttsr test --json --source tool --tool write --path <p> --file -
```

Pipe the snippet on stdin. Read `.triggered[].name`. Choose a compliant-form negative for every renamed rule, because a survivor's condition often matches its own replacement.

## Live-reference sweep

After landing, scan tracked files outside `rules/` and `rule-fixtures/` for every removed stem, matching with `(?<![\w/-])stem(?![\w/-])` so fixture ids like `<rule>-positive-py-x` do not register. Fix hits in `managed-skills/`; leave `memories/`, `docs/`, and `scripts/test_ttsr_verify.py`. Never stage `managed-skills/` wholesale: an unrelated auto-created skill rides in and must land as its own commit.

## Verify

- Both binaries: `fatal: false`, all six checks PASS, coverage 0 gaps.
- `jaq -r '.rules[] | select(.bucket=="rulebook") | .id' rule-fixtures/ttsr-rule-catalog.json` prints exactly the intended hub list.
- `ls rules | grep -c -E '^(old|prefixes)-'` prints 0; `grep -l 'rule://' rules/*.md` prints nothing.
- Every slice log exists at `local://rules-rebuild-log-<slice>.md` with the six sections and a SHA.
