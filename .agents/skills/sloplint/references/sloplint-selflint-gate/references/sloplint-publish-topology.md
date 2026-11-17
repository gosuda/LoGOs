---
name: sloplint-publish-topology
description: "Publish sloplint branches: push to upstream GitHub, PR same-repo; origin is the GitLab mirror"
---

Use when publishing a branch from the sloplint repo at ~/lint/complexity-linter.

Remote topology: `origin` = GitLab mirror (gitlab.com/metaphorics/sloplint), `upstream` = GitHub (gosuda/sloplint). Reviews and PRs happen on GitHub only.

Procedure:
1. Push the feature branch to `upstream` (`git push -u upstream <branch>`), never only to `origin` — a branch that exists only on GitLab cannot back a GitHub PR. The commit-push-pr skill's default `origin` push is wrong for this repo for exactly this reason.
2. Open a same-repo PR: `gh pr create --repo gosuda/sloplint --base main --head <branch> --title ... --body-file <tmpfile>`. No fork-owner head prefix; you push directly to gosuda/sloplint.
3. Leave the GitLab mirror alone during feature work; it is fast-forwarded to merged history only by explicit user request (main only, no force).
4. CI on GitHub runs the full matrix: 12 checks including two Windows legs (first runtime proof for windows-gated tests) and two macOS legs (exercises visible-SKIP paths for unrepresentable filenames). Watch with `gh run watch` per head SHA; never report green from a run at a different SHA.
5. Repo gates to run locally before pushing: `cargo fmt --check`, `cargo clippy --workspace --all-targets --locked -- -D warnings`, `cargo test --locked --workspace`; Windows-target compile proof via `cargo xwin clippy --target x86_64-pc-windows-msvc -- -D warnings`.

Known trap: GitHub Actions `on.push.tags`/`branches` filters define `+` as one-or-more of the preceding character and `?` as zero-or-one (NOT plain fnmatch). `v[0-9]+.[0-9]+.[0-9]+` correctly matches `v1.2.3`; do not "fix" it to `v[0-9]*...`, which broadens to prerelease tags that scripts/verify-release.sh then rejects. One such wrong fix was landed and forward-reverted (326c69f -> 01cd9f2, PR #2 history).
