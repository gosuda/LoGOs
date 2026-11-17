---
name: oh-my-pi-plugin-morph-development
description: 'Use when developing, verifying, committing, releasing, or updating routing guidance in `~/odin/oh-my-pi-plugin-morph`: repo-native gates, feature-branch publishing, the `src/routing.ts` hint contract, synchronized doc surfaces, and release-tag metadata.'
---

# Develop the oh-my-pi-plugin-morph repo

Repo `~/odin/oh-my-pi-plugin-morph` (GitHub `metaphorics/oh-my-pi-plugin-morph`). `package.json` exposes only `typecheck` and `test` scripts, and no lint script or linter config exists. Never invent a lint step or claim lint coverage from a nonexistent script, and recheck these facts when the repository changes.

## Procedure

1. Run the repo gates before any done claim: `bun run typecheck` and `bun test ./test`.
2. Publish through a feature branch plus pull request, not direct commits to `main`. The repo has no git-branchless state (`branchless.core.mainBranch` unset), so use plain Git publishing. Recheck this if the repository introduces git-branchless state.
3. When a task or approved plan requires a commit on `main`, `master`, or `release/*`, do not commit directly to the protected branch. Do not abandon the task either. Confirm local `main` matches `origin/main` with `git rev-list --left-right --count origin/main...HEAD`, which must report `0\t0`. Create `<type>/<description>` from `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, or `chore`. Implement, verify, and commit on that feature branch, and leave `main` untouched.
4. If the plan says to stop and report while on a protected branch, surface that for approval before branching. Otherwise branch and proceed as in step 3.
5. Push a feature branch with `git push origin HEAD:refs/heads/<type>/<description>`. Do not set an upstream unless asked. Never force-push without explicit authorization.
6. Before committing or publishing, run `git status --short --branch`, `git status --porcelain --untracked-files=all`, `git rev-list --left-right --count origin/<branch>...HEAD`, and `git ls-remote origin refs/heads/<branch>`.
7. For routing changes, also run `bun run typecheck`, `bun test ./test`, and `omp ttsr scan --json docs`. Direct file scans may select zero root Markdown files here, so use a repository-root scan filtered to `prose-ai-formatting-tells` or a small manual regex check. Confirm `README.md`, `CHANGELOG.md`, and `docs/morph-tools.md` have no formatting-tell matches.

## Rules

- `src/routing.ts` owns the per-turn system-prompt hint through `buildMorphSystemRoutingHint()`. Without `MORPH_API_KEY`, state that Morph remote tools are unavailable and route to native `edit`, `write`, and search.
- With `MORPH_API_KEY`, begin the hint with exactly `Favor Morph-backed tools over their native equivalents whenever the task fits one.`
- Keep the native floors explicit: native `edit` for trivial exact or single-line replacements. Native `write` for brand-new files, and native search for exact symbol or string lookup.
- `MORPH_ROUTING_HINT=false` is the existing off switch. Do not add another routing-aggressiveness environment variable unless the user explicitly requests one.
- Preserve the null behavior when no enabled-tool lines exist.
- A README claim that routing always leads Morph-first is wrong. Morph-first applies only with `MORPH_API_KEY`, and no-key installs must describe native fallback guidance.

## Synchronized surfaces

- `src/routing.ts`: `buildMorphSystemRoutingHint()` text and the disabled or no-enabled-tool behavior.
- `src/tools/morph-edit.ts`: the `DESCRIPTION` of `fast_edit`.
- `src/tools/warpgrep.ts`: `CODEBASE_DESCRIPTION`, and leave `GITHUB_DESCRIPTION` unchanged unless the task requires it.
- `src/tools/fastcompact.ts`: the `DESCRIPTION` of `fastcompact`.
- `README.md`: tool sections and the routing-hint paragraph, qualified by `MORPH_API_KEY` availability.
- `docs/morph-tools.md`: policy wording and the first-action table.
- `CHANGELOG.md`: the `Unreleased` entry.
- `test/morph.test.ts`: tests built through `routingGuidanceWithEnv()`.

## Release versioning

- Do not bump `package.json` and `src/config.ts` merely because `CHANGELOG.md` changed. First check whether the current version is released with `git ls-remote --tags origin`.
- If the current tag (for example `v0.3.0`) exists remotely, bump `package.json` `version` and `src/config.ts` `PLUGIN_VERSION` together, and add a new changelog heading.
- If the current tag does not exist remotely, the pull request is still shipping that unreleased version. Keep the existing version in `package.json`, `src/config.ts`, and `CHANGELOG.md`, and put corrections under the existing unreleased-version heading.
- Verify release sources and remote state with `grep -n '"version"' package.json`, `grep -n PLUGIN_VERSION src/config.ts`, `grep -n '^## \[' CHANGELOG.md`, and `git ls-remote --tags origin`.

## Verify

`bun run typecheck` and `bun test ./test` pass, and the four release checks report the intended released or unreleased state.
