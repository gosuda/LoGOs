---
name: cascading-ci-latent-gap-repair
description: "Fix cascading CI failures where each fix exposes the next latent gap: stale baselines, missing reference installs, fixture drift"
---

# Cascading CI latent-gap repair

Use when a release/verification workflow fails at a different step on every push: each fix lets the leg advance one step further and exposes the next latent gap. Applies to pi-oxidized release-verification and similar multi-gate pipelines.

## Procedure

1. Fetch the failed job log via `gh api repos/<owner>/<repo>/actions/jobs/<id>/logs --allow-escape-sequences` (plain `gh run view --log` can return empty; escape sequences block output without the flag).
2. Map each `##[error]` / `(fail)` / `exited with code` line to its step via `gh run view <run> --json jobs --jq '.jobs[]|select(.conclusion=="failure")|{name,steps:[.steps[]|select(.conclusion=="failure")|.name]}'`.
3. Classify each failure: stale generated artifact (recapture), missing install/checkout step (workflow gap), or code defect. Do not assume the newest failure is related to your last commit — latent gaps surface only when earlier steps go green.
4. Fix data before mechanism: land regenerated baselines/fixtures first, then the check or workflow change that needs them.
5. Verify each fix on a clean tree, not the dirty worktree: `git worktree add /tmp/<name> <sha>` or reset an existing scratch worktree with `git -C <wt> reset --hard <sha>`; copy staged files in with `cp` (difft wraps `git diff`, so `git diff > patch` produces unusable output — use `git -c diff.external= diff` or plain `cp`).
6. Commit one concern per commit; `git commit` sweeps everything already staged, so unstage unrelated staged files before committing or use `git restore --staged <path>` first.
7. Push, then `gh run watch <id> --exit-status --interval 60` in background; repeat from step 1 on the next failure.

## pi-oxidized specifics

- SBOM baseline: `bun run scripts/verification/deps-sbom.ts capture` on a clean tree (refuses dirty inputs without `--staged-inputs`), copy `scripts/verification/fixtures/deps-r1-sbom-baseline.json` back, prove with `bun run verify:sbom`.
- Dependency-exposure reference: recapture on a clean worktree; the working tree reports S on E2 while uncommitted lanes edit host.ts — expected, clears when the lane lands.
- `.references/pi` (native) and `.references/pi-2.0` (compat) are separate checkouts with separate install steps (`npm ci --ignore-scripts --prefix ...`); musl legs link reference source but skip JS suites, so gate installs with `if: matrix.musl != 'true'`.
- Event-discriminant counts must stay in sync across `host.ts` ALL_EVENT_TYPES, `lean-api.ts` LEAN_EVENT_TYPES, `fixtures/extensions/all-events.ts`, and `tests/acceptance.test.ts` — a constant bump without the fixture breaks the musl host typecheck.
- `bun run check` on the dirty tree can fail on the user's unstaged lane files; that failure is not CI-relevant — verify on the clean worktree instead.
