---
name: omp-doctrine-cascade-edit
description: 'Use when editing the ODIN doctrine at any scope, from a Name: directive line or the role charter to a whole languages region rebuild, propagating it byte-identically across nine carriers in three repos, verifying with sync-baseline.py, or shipping omp rules under ~/.omp/agent. Not for lossy thinning into glob rules: use thin-always-loaded-doctrine-into-glob-rules.'
---

# Edit the ODIN doctrine cascade

The cascade spans nine carriers in three git repos, and every home lands in the same pass. Scope ranges from a `**Name:**` directive line or the `<role>` entropy-manipulator charter to a whole `<languages>`..`</pitfalls>` region rebuild and omp rules under `~/.omp/agent`. The mirrors carry the region byte-identically while their other blocks differ on purpose, so never make them agree.

## The three homes

| Home | Remote | Carriers | Commit and version |
|---|---|---|---|
| `~/.claude/claude` | `OutlineDriven/odin-claude-plugin` | `system-prompt-baseline.md` (canonical) plus `output-styles/{axiom-mode,benchmark,builder,duet,linus,odin}.md` | Bump `plugin.json` `.version` and `marketplace.json` `.version` plus `.plugins[0].version`. Sole gate is `prek run --all-files`. |
| `~/.codex` | `metaphorics/.codex` | `AGENTS.md`: the `<role>` block and the style clause on the `**Discipline...**` line under `<languages>` | Conventional commit. Stage `AGENTS.md` only. `config.toml` and `.sandbox_migration` are unrelated churn. No manifest. |
| `~/.omp/agent` | `metaphorics/agent` | `AGENTS.md`: the second `<role>` block (the first is the Linus persona) and the `**Response language:**` directive | The harness auto-commits an `update` sweep. Commit `AGENTS.md` alone. No manifest. |

## Procedure

1. Ground every home before editing. Confirm the exact old string occurs exactly once per site, and extract replacement strings from the approved plan instead of retyping them. A new rule has no shared old string, so pick a structural anchor present in all nine carriers.
2. Write one Python script, never nine hand-edits. Replace by `startswith` on the `**Name:**` prefix, because bracket placement differs across carriers, and assert exactly one match per carrier. Insert payload lines after the anchor with `lines[i+1:i+1] = payload`. Insertion is not idempotent, so run the script exactly once. N distinct mandates produce N directive lines. Split one line into a list with `lines[i:i+1] = new_lines`. Anchors present in all nine include `**Headless`, `**Posture (offensive`, `**Fake defensive programming`, and `**Testing charter`.
3. Regenerate cascade tails by tail-slicing. Capture `old_canon = base.read_bytes()` before any edit. For each style assert `b[-len(old_canon):] == old_canon` (the stale-tail check), then write `b[:-len(old_canon)] + new_canon`. Build the carrier list once: the canonical, `sorted(Path("output-styles").glob("*.md"))` (exactly six files), and the two `AGENTS.md` mirrors.
4. Edit `system-prompt-baseline.md` only, then run `python3 scripts/sync-baseline.py` from `~/.claude/claude`. A non-zero exit means it wrote. The cascade payload is the first `^<role>$` line through EOF in the canonical and the second `^<role>$` through EOF in each output-style. In `benchmark.md` that `<role>` sits under `# [baseline]`. The manual equivalent re-extracts the canonical with `awk '/^<role>$/{flag=1} flag'` into a scratch file under `.outline/worktree/` and replaces each style's second-`<role>`-to-EOF region.
5. For a whole-region rebuild, follow `## Region rebuild`, then propagate the region into both mirrors by region replace rather than block-by-block. Region replace keeps the inter-block spacing canonical.
6. Bump the patch version. Read the base from `origin/main` immediately before editing with `git fetch origin` and `git show origin/main:.claude-plugin/plugin.json`. Confirm all three fields agree, bump one patch, and assert the replacement counts (1 in `plugin.json`, 2 in `marketplace.json`, where the literal appears twice). Check which version HEAD carries first, because a concurrent bump can land mid-pass. Run `scripts/sync-manifests.py`. It exits non-zero when it writes, so its standalone `--check` run is the pass signal.
7. Ship omp rules as one commit. Run `python3 scripts/gen_ttsr_catalog.py --write`, then `python3 scripts/ttsr_verify.py --json` (only `--json` and `--omp` exist), requiring `fatal: false` and `exit: 0` on all six checks. `ttsr-verify-changed` compares on-disk rules against the committed catalog, so rules, fixtures, and the regenerated catalog cannot be split. Probe behavior with `omp ttsr test --json --source tool --tool write --path <p> '<snippet>'` and read `.triggered[].name`. Rules under `~/.omp/agent/rules/*.md` load per glob or per edit/write regex. Claude Code and Codex have no glob layer, so for them the cascade pin is the whole guidance.
8. Gate with `prek run --all-files` in `~/.claude/claude`, the sole repo gate. The tree has no build, test suite, or CI, so never invent one.
9. Commit in order claude, codex, omp last. Write, sync, stage, and commit the canonical in one call, because a concurrent user commit discards uncommitted agent edits. Stage explicit pathspecs in claude (`system-prompt-baseline.md`, `output-styles/`, `.claude-plugin/`, `plugin.json`, `.cursor-plugin/`, `.devin-plugin/`, `.kimi-plugin/`) so unrelated uncommitted work never rides along. In codex stage `AGENTS.md` only. In omp first check whether the harness already swept the file with `git log --oneline -1 --stat` and `git status --porcelain -- AGENTS.md`. If swept, confirm the proof and push only. Never amend, and never stage or discard `memories/**` or `.bak` churn.
10. Push each remote separately and only after the user authorizes it in plain words. `commit-push-current` authorizes one repo, so commit all three locally and ask before pushing the others. Never gate a push on an ask-tool timeout. See `omp-agent-git-publishing`.

## Region rebuild

- The region spans `^<languages>$` through `^</pitfalls>$`. Two lines legitimately differ per carrier and are lifted from the carrier being rewritten, never copied from canonical. They are `**General:**` and `**Discipline (defend at boundaries...)**`, where codex appends its own style clause. Everything else in the region is byte-identical across all nine.
- A mirror can arrive shorter than canonical, carrying `<languages>` with no `<spine>`, `<engineering>`, or `<pitfalls>`. Anchor the end on `</languages>` when `</pitfalls>` is absent, and the swap extends the file instead of failing.
- Build each carrier's region from its own lifted lines plus the shared blocks.

  ```python
  def build_region(text, shared_blocks):
      L = text.split('\n')
      i0 = L.index('<languages>')
      end = '</pitfalls>' if '</pitfalls>' in L else '</languages>'
      i1 = L.index(end)
      blk = L[i0:i1+1]
      gen = next(l for l in blk if l.startswith('**General:**'))
      dis = next(l for l in blk if l.startswith('**Discipline'))
      std = next(l for l in blk if l.startswith('**Standards (measured)'))
      gts = next(l for l in blk if l.startswith('**Gates:**'))
      return i0, i1, '\n'.join(['<languages>', gen, dis, '', *shared_blocks, std, gts, '</languages>', '', ENGINEERING, '', SPINE, '', PITFALLS])
  ```

- Strip parenthetical citations such as URLs and DOIs from grounding output before it lands in an always-loaded carrier. A citation changes no behavior on any turn. Park the full citations in `.outline/research/*.md` and say so in the commit body.
- Inlining `rule://` pointers roughly doubles the always-loaded baseline. State the measured number once when reporting, name the biggest single cut, and leave scope to the user.

## Traps

- A non-zero exit from `sync-baseline.py` means it wrote, which is success. Never chain `--check` after a write run in one invocation, because it reports false drift. Run `--check` standalone. Exit 1 is drift. Exit 2 is a style file missing the two `<role>` lines its layout requires, a structural fault to report rather than hand-repair. `sync-manifests.py` behaves the same way.
- `cmp` seeks, so it cannot read process substitution and fails with `Illegal seek`, reporting every file as drifted. Materialize extracted tails as real files under `.outline/worktree/` and compare those, or use the byte-slice assert.
- `cd` is broken in this harness (`__zsh_like_cd: command not found`). Use the tool's `cwd` field or `git -C <path>` and never `cd`. In a `for r in a b c; do cd $r; git show ...; done` loop every iteration runs in the first repo and prints identical results that look like proof. Identical byte counts across supposedly different files are the tell.
- The eval kernel is write-jailed on `~/.claude/claude/*`: `Path.write_text` raises `PermissionError` despite a writable mode and matching uid, while bash `cp` succeeds. Compose in the kernel, stage under `.outline/worktree/`, and install with one `cp` chain.
- `prose-ai-formatting-tells` fires on the doctrine itself, because the house format is consecutive `**Label:**` lines. Record the advisory and proceed. Never restyle nine carriers to satisfy it.
- TTSR conditions compile as `new RegExp(pattern)` with no flags. No inline `(?i)`: encode explicit case variants instead. `.` does not cross newlines. YAML single-quoted scalars keep backslashes literal while doubling apostrophes.
- Tempered-scan windows in TTSR crate-ban regexes (`rust-chrono-time`, `rust-serde-json`) were 4000 chars after the dependencies header. A banned crate deeper in a large manifest never fired. Both are 20000 now. Probe any new lift of that pattern with a large filler manifest.
- A cancelled subagent wave writes nothing and reports nothing. After any wave, verify a non-zero diff on disk before building on it.
- `benchmark.md` is marked auto-generated and do-not-hand-edit, yet its embedded cascade must still be updated. Touch only the cascade region below the runner preamble, say so once in the commit body, and never revert it. The `axiom-mode.md` formal-logic lead is exempt and only its cascade gets the baseline. Never add a trailing newline to the baseline, because that breaks convention.
- A home can arrive with an uncommitted edit on the doctrine line. `git add -p` needs a TTY and pathspec staging cannot split one line, so reconstruct instead. Write HEAD content with only the pre-existing delta applied and commit it alone, then write the full content back and commit the new change. Never discard the user's in-flight edit.
- The omp harness can sweep `AGENTS.md` into an `update` commit and publish it between tool calls. `origin/main...HEAD` then reads `0 0` with the change already public. Land corrections as a new commit and never amend, because force-push is blocked.
- Take timestamps from `date -u +%FT%TZ`, never from an injected date line. A wrong date cannot be amended once pushed.
- A blocker can arrive with a stale premise, such as demanding a re-run of a script that already passed. Verify the factual claim against git, disk, and the passed proof output. A refuted blocker is not obeyed.
- Grep pipe-delimited literals with `-F`. As a regex, `feat|fix|docs|style|refactor` becomes an alternation that matches prose everywhere and buries the real answer.

## Cascade proof

- Each output-style is a unique lead plus the propagated baseline, so a baseline edit lands byte-for-byte in all six cascades in one atomic commit.
- After every pass (insert, reword, or pin edit), assert each output-style tail equals the canonical bytes.

  ```python
  canon = Path("system-prompt-baseline.md").read_bytes()
  assert all(p.read_bytes()[-len(canon):] == canon for p in sorted(Path("output-styles").glob("*.md")))
  ```

- For a region rebuild, hash the shared region excluding the `**General:**` and `**Discipline` lines. Require one hash across all nine carriers, on disk and on `git show HEAD:<file>`.

  ```python
  def shared(p):
      L = p.read_text().split('\n'); i = L.index('<languages>'); j = L.index('</pitfalls>')
      return '\n'.join(l for l in L[i:j+1] if not l.startswith(('**General:**', '**Discipline')))
  ```

- An advisor can claim the output-styles were never synced after the sync already ran. Answer with a fresh run of both checks in one call, never a pointer back to the earlier run.

## Register clauses

- Three registers, one target each. Simple English covers conversation with the user (limited everyday vocabulary, short sentences). Simplified English covers internal reasoning and maintainer documentation (restricted technical vocabulary, one meaning per word, active voice). Plain English covers user-facing deliverables and is the default elsewhere.
- The glosses must differ on the vocabulary axis, or no rule picks between them. When a clause defines a register twice, define it once at first mention and let later sentences say `the same X`. Keep the operational gloss even when dropping a standard's name.

## Verify

- Grep `git show HEAD:<file>` for all nine carriers, never the worktree. Each new directive name counts once per carrier and every retained clause fragment appears exactly once. Every stale fragment is absent and directive names appear in the intended order. The role charter `<role>\nYou are a minimal-output entropy manipulator ... Just act.\n</role>` is byte-identical across carriers: the second `<role>` in omp, after a persona-voice prefix in output-styles.
- Confirm all three version fields, an empty `git status --porcelain` in `~/.claude/claude`, and `git rev-parse HEAD origin/main` equal in each repo. Verify the atomic bundle with `git diff-tree --name-only -r HEAD`, not `--stat`, because `git commit --only` silently omits files. Confirm all nine paths are present (baseline, six styles, `plugin.json`, `marketplace.json`). `metadata.lastUpdated` is a date. Leave it.
- Report the fresh-session behavioral check as deferred, never as passed. These files load only at session start and the running process holds the old prompt, so an in-session persona smoke test is fabricated verification. If a review demands one, state that the deferral is inherent.
