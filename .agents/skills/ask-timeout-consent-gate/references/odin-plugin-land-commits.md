---
name: odin-plugin-land-commits
description: 'Use when landing work in the write-jailed odin-claude-plugin submodule or its Devin mirror: routine commits, a PR body kept current, or a releaseVersion bump. Clone under .outline/worktree, transplant, gate, resync, and push only when authorized.'
---

# Land commits in the odin-claude-plugin submodule

The `~/.claude/claude` checkout has `.git` as a `gitdir:` pointer into `~/.claude/.git/modules/claude`, and that directory is write-jailed. The sibling `~/.claude/outline-driven-development` is jailed the same way, so `git add`, `git commit`, `git fetch`, and `git worktree add` fail with `Permission denied` while read-only git and file edits still work. Filesystem permissions look normal, so probe the boundary with one real write before declaring staging impossible, and never `chmod` around the jail.

## Contract

| Field | Bound contract |
|---|---|
| Trigger | A commit or release bump in `~/.claude/claude` must land while the submodule `.git` is write-jailed. |
| Authority | Local git plus a plain GitHub push after the user authorizes it. No force variant. |
| Side effect | Commits on `origin/main` and an optional mirror resync. |
| Done | The real checkouts are reconciled and the pushed SHAs appear on origin. |

## Procedure

1. Edit and run gates in the main checkout as usual: `just render`, `python3 scripts/check-voice.py`, and the rest. Read-only `git log`, `git blame`, `git diff`, and `git status` work there.
2. Clone the main checkout into `.outline/worktree/<name>`, which is globally gitignored. Never use `/tmp`. A fresh clone's own `.git` is writable.
   ```bash
   git clone -q ~/.claude/claude .outline/worktree/<name>
   git -C .outline/worktree/<name> remote set-url origin https://github.com/OutlineDriven/odin-claude-plugin
   ```
   The clone inherits the blocked local path as origin, so the `remote set-url` is required.
3. Confirm `git -C .outline/worktree/<name> rev-parse --show-toplevel` prints the clone and `git -C .outline/worktree/<name> status --short` is empty. Use `git -C` or the tool `cwd` field. Never `cd` inside a chained command.
4. Transplant tracked changes. `diff.external` is `difft`, so a plain `git diff` produces output that `git apply` rejects. Write the patch and count its headers before applying:
   ```bash
   git -C ~/.claude/claude diff --no-ext-diff --binary HEAD > .outline/worktree/changes.patch
   grep -c '^diff --git' .outline/worktree/changes.patch
   git -C .outline/worktree/<name> apply --index ../changes.patch
   ```
5. Copy untracked files into the clone with `cp -r` and `git add` them. The patch never carries them.
6. `cmp` a few key files between the clone and the main checkout. Commit one concern per commit with `git commit -F <msgfile>`. Global git config is the identity. Unset any repo-local `user.name` or `user.email`, pass no `--author` or `GIT_AUTHOR_*` override, and add no `Co-Authored-By` trailer.

## Gates

1. Run `just check` (`prek run --all-files`) and `just validate-skills` in the landing clone. `just validate-skills` requires `gh` auth. `just check` can rewrite style-cascade tails; read `git status` after.
   - PR mode: when the change ships as a feature branch and pull request, branch before the first commit, push, open the PR with `gh pr create`, and keep the body in sync with `HEAD`: commit list, gate table, and bot-review disposition. `gh pr edit` uses GraphQL and can 429 while REST `gh api -X PATCH repos/.../pulls/N --input -` still works. Without a PR, push `main` directly; no branch or PR step runs.
2. `check-voice.py` reads the git index and silently skips untracked files. Pass paths explicitly while files are untracked: `python3 scripts/check-voice.py <paths>`. The file count rising by exactly the number of new files confirms it saw them.
3. `check-carriers` fails when `~/.codex/AGENTS.md` or `~/.omp/agent/AGENTS.md` has drifted from `system-prompt-baseline.md`. If the baseline and `scripts/` are unchanged versus `HEAD`, the failure predates the change. Report it. Do not fix it.
   - If a sibling checkout or the live `~/.codex/AGENTS.md` instead reports `EACCES` despite clean file mode, this is a harness write-root failure outside the repo, not content drift. Name the staged copy or command and stop; report it as a handoff, not a defect. See the diagnose mode in `landlock-write-jail-launcher`.
4. `just verify` adds `gh skill publish --dry-run` (a previously accepted `license` advisory). Every hook is whole-tree and takes no filenames.

## Devin mirror sync

1. `sync-outline-skills.mjs` enumerates with `git ls-files`, so untracked files are invisible to it. Stage everything in the landing clone first.
2. Clone the jailed sibling to exactly `.outline/worktree/outline-driven-development` next to the landing clone, because the `--check` gate resolves its default target as `<clone root>/../outline-driven-development`. Set its origin to `https://github.com/OutlineDriven/outline-driven-development`.
3. From the landing clone run:
   ```bash
   node scripts/sync-outline-skills.mjs --target .outline/worktree/outline-driven-development
   ```
4. Review the diff before committing. The run also rewrites `.devin/skills/README.md` (the release stamp) and `.devin/skills/index.json` (`releaseVersion` and a per-skill `files` count). Watch `pruned N` in the output. A nonzero value means deletions.
5. Commit the mirror inside that clone, in its own commit, never from the plugin repository, with subject `Resync Devin skill mirror to ODIN <version>`. Verify with `node scripts/sync-outline-skills.mjs --check`, which prints `outline mirror matches` with the file and skill counts.

## Release bump

1. Patch bump by default (`+0.0.1`), minor only on request. A change that ships a skill, output style, manifest, or attribution requires the bump.
2. Follow the two-commit convention: one commit for the skill change alone, such as `Add audit mode to <skill>`, then a `Release X.Y.Z` commit carrying the literals, CHANGELOG, and generated output.
3. Three authored copies hold the literal and move together: `catalog/plugins.json` `releaseVersion`, the literal in `AGENTS.md` under Distribution, and the `currently X.Y.Z` sentence in `README.md`. The README sentence sits under the skill count.
4. Run `just render`, which regenerates the manifest and registry files, and add a `## [X.Y.Z] - <date>` entry at the top of `CHANGELOG.md` without touching shipped entries. 2.x entries carry no link reference at the bottom. Only `[1.0.0]` does. Expect about 148 changed files in the release commit.
5. Resync the mirror afterward. Its `README.md` and `index.json` carry the version.

## Parent submodule pointer

1. Update the parent `~/.claude` gitlinks only after the submodules are pushed. Never commit or push from the parent checkout itself. Work from a clone of `~/.claude` under `.outline/worktree`.
2. Set the gitlinks to the pushed SHAs:
   ```bash
   git update-index --cacheinfo 160000,<sha>,claude
   git update-index --cacheinfo 160000,<sha>,outline-driven-development
   ```
3. Update only the gitlinks that moved. Commit with the host convention subject `Update claude and outline-driven-development submodules` when both moved, or `Update claude submodule` when only one moved.
4. Check `git log --oneline -- claude` before deciding whether a stale pointer is deliberate. Recorded pointers drift between bumps. That is accumulation, not a pin.
5. The full parent-pointer runbook, including non-fast-forward recovery and carrier-drift attribution, is `complete-claude-submodule-publish`.

## Push and reconcile

1. Push only after the user authorizes it in plain words. In each clone run `git fetch -q origin` and confirm `git rev-list --left-right --count HEAD...origin/main` prints `N 0`. A non-fast-forward means fetch and rebase, or ask. Never a force variant, including `--force-with-lease`.
2. Push with `git -C .outline/worktree/<name> push origin main` and the same in the mirror clone.
3. Reconcile each real checkout after the push:
   ```bash
   git -C ~/.claude/claude fetch origin
   git -C ~/.claude/claude stash -u
   git -C ~/.claude/claude pull --ff-only
   ```
   Run the same three commands for `~/.claude/outline-driven-development`. Never `git checkout -- .`. It resurrects unstaged deletions.

## Traps

- A directory under `.outline/worktree/` with no `.git` is a scratch directory, not a clone. `git status` there reports the parent checkout's changes with `../../../` paths. Check for `.git` before trusting or reusing a worktree directory.
- `sync-outline-skills.mjs` mirrors only tracked files. A skill whose new `references/` files are untracked reports as drift until they are staged in the landing clone.
- Delete `changes.patch` and the `msg-N.txt` files under `.outline/worktree/` once committed. Nothing under that directory is tracked.
- Bury clones after use with `rip -f` and restore them with `rip -u`. A second staged copy of the same change invites committing from the wrong tree.

## Verify

- The boundary probe comes first: a `git add` of one changed file or a `touch` under the gitdir. It must fail with `Permission denied` or `index.lock: Permission denied` before any clone is created.
- `git -C .outline/worktree/<name> status --short` is empty after the transplant, and `cmp` reports no differences on spot-checked files.
- `node scripts/sync-outline-skills.mjs --check` prints `outline mirror matches` with the file and skill counts.
- `git -C .outline/worktree/<name> log origin/main..HEAD --oneline` lists exactly the intended commits before the push.
- `git submodule status` in the parent clone shows the pushed SHAs and `(heads/main)` for each updated gitlink.
