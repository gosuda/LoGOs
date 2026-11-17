---
name: prove-dependency-upgrade-blocks
description: 'Use when a dependency claim needs proof from installed metadata, not docs or changelog: why an upgrade is blocked, whether a monkey-patch, shim, or pin can be retired, or whether a cargo-machete or knip unused flag is load-bearing. Cite a file:line.'
---

# Prove a dependency claim from installed metadata

Three traps turn a dependency sweep into false confidence. A package silently fails to move, a linter major redefines the gate, or a lockfile was resolved for a different manifest. Each has a cheap empirical check that beats reading release notes. The same spine, read the installed tree instead of the docs, also proves the two other dependency claims below: whether a mitigation can retire, and whether an unused flag is load-bearing.

## Procedure

1. Confirm the package actually failed to move before diagnosing. A lock update such as `uv lock --upgrade-package <pkg>` printing nothing is ambiguous: it means already latest, or something pins it. Never report the second case as done.
   ```sh
   uv tree --outdated --depth 1        # direct deps + latest
   uv tree --outdated                  # includes transitives
   ```
   A `(latest: vN)` marker still present after the lock attempt means genuinely held back.
2. Name the blocker from installed metadata. The dependency chain alone gives no version specifier, so read what the installed packages actually declare.
   ```sh
   uv tree --invert --package <pkg>

   uv run python -c "
   from importlib.metadata import requires, distributions
   import re
   for d in distributions():
       n = d.metadata['Name']
       for r in (requires(n) or []):
           if re.match(r'^<pkg>\b', r.strip(), re.I):
               print(f'{n}: {r}')
   " | sort -u
   ```
   The upper bound is now visible, for example `google-genai: websockets<17.0,>=13.0.0`. This reads the installed environment, so after changing the lock, sync first or the probe reads stale metadata and misdiagnoses.
3. Check whether the blocker itself is at its ceiling. A cap only matters if the capping package is already at its newest release.
   ```sh
   curl -s https://pypi.org/pypi/<blocker>/json | jq -r '.info.version, (.info.requires_dist[]? | select(test("<pkg>")))'
   ```
   If the blocker is not latest, upgrade the blocker and the whole cluster together in one lock call with several `--upgrade-package` flags. If the blocker is latest and still caps, the holdback is real at the current release.
4. Move coupled clusters as one unit. Exact pins chain: an exact pin on a package that caps a third package freezes all of them. Pass every member in a single lock call, or nothing moves.
   ```sh
   uv lock --upgrade-package a --upgrade-package b --upgrade-package c
   ```
5. Measure a linter or formatter major before configuring anything. Major versions expand or shift their default rule set, so an unnamed rule selection makes the CI gate silently follow the tool version.
   ```bash
   uv lock --upgrade-package ruff && uv sync --extra dev
   uv run ruff check . 2>&1 | tail -3          # error count
   uv run ruff format --check . 2>&1 | tail -3 # files that would reformat
   uv run ruff check . --statistics             # WHICH rules are new
   ```
   If the counts jump, do not bundle a mass cleanup into the bump. That mixes concerns. Make the bump behavior-preserving by naming the old gate explicitly, then track the cleanup separately.
   ```toml
   [tool.ruff.lint]
   select = ["E4", "E7", "E9", "F"]  # ruff's legacy default, pinned
   ```
   Also check whether the formatter gained new file types. A formatter that starts rewriting vendored reference docs rewrites files that must not drift.
   ```toml
   [tool.ruff]
   extend-exclude = ["*.md"]
   ```
   The success criterion is post-bump gate output identical to pre-bump output. Verify it, do not assume it.
6. Prove lockfile portability before moving it. Before moving, cherry-picking, or rebasing lockfile commits onto another branch, diff the manifests.
   ```bash
   difft <(git show origin/<other>:pyproject.toml) <(git show HEAD:pyproject.toml)
   ```
   Different extras, direct deps, or floors mean the lockfile is not portable. Relocating it produces a lock inconsistent with the target manifest and voids every test result gathered on it. Base the PR on the branch actually resolved and verified against, and say why in the description.
7. Prove a mitigation-retirement claim (`mode retirement-input`) with the same spine. An upgrade that fixes a bug is not evidence it fixes this bug. Name the defect the mitigation guards as an observable failure, not a label; if the comment beside the mitigation carries only a label, reconstruct the mechanism first. Name the defect upstream fixed from the linked issue and merge commit, never the release-note bullet; record the exact symbol and line the fix touched. Compare mechanisms, not names: two defects in one function, reported the same week in the same words, are still two defects, and an adjacent fix (line N repaired, defect at line N+20) makes everything read as fixed.
   Read the installed source, not the docs or the repo main branch, then the exact function in the installed tree:
   ```bash
   python -c "import <pkg>; print(<pkg>.__version__, <pkg>.__file__)"
   ```
   A published fix can be absent from the version actually pinned: backport gaps, yanked releases, and resolver downgrades are routine. Reproduce when the path is cheap to drive. Remove the mitigation only when the installed file:line covers the guarded mechanism; otherwise keep it, name both defects in its comment, and record a removal condition tied to the still-open issue. Retiring a mitigation must not add exposure: trading a confirmed live bug for ergonomics is a bad trade even when the mitigation looks obsolete.
8. Prove an unused-flag claim (`mode unused-flag`). A dependency flagged by cargo-machete, depcheck, knip, or a similar analyzer has no textual use-position, and a passing compile proves nothing: some dependencies are load-bearing without one. Run the build check first, it is cheap and catches the macro-expansion pattern outright:
   ```bash
   cargo check --workspace --all-targets --locked   # or bun run check:rs
   ```
   Then probe what the gate cannot see:
   - Feature injection: the dependency exists only so a build feature unifies into a transitive build. The root pin carries `features = [...]`, a comment above the declaration explains it, or it survives in the lock via a transitive parent: keep it, and add a comment at the root pin so the next sweep does not repeat the mistake.
   - Macro expansion: the dependency is referenced only inside a macro body defined in another crate. A sibling crate that does not invoke the macro can drop it; verify per crate, not per family.
   - Renamed crate: search the import alias and `extern crate`, not just the package name. A crate whose only reference is a doc comment is unused.
   - Sibling metadata a manifest edit desyncs: hand-maintained `BUILD.bazel` `deps` edges list workspace-local targets `all_crate_deps()` cannot resolve, so removing the Cargo dependency leaves the edge stale. And the inert nested lockfile: a root-workspace member with no `[workspace]` of its own resolves through the root lock and is never written; `cargo update --workspace` there reports `Locking 0 packages`, so hand-edit or delete it and say why.
- bzlmod rendering lock: check it, and read the repo's own docs before repinning. Some projects deliberately omit the lock and document that no repin step is required.

## Reporting and verification

- Record each holdback as: blocked package, exact specifier, the package that declares it, and whether that declarer is at its newest release. Skipped is not an acceptable description of a blocked upgrade. Say what blocks it and what would unblock it.
- Document every kept dependency in an unused-flag claim with its mechanism and a file:line. Anyone re-running the analyzer after the merge still sees the kept ones, and an undocumented keep gets re-deleted by the next sweep.
- Report real numbers after the sweep: state how many were reported, how many landed, and how many were false positives with their mechanisms.
- Establish a green baseline before touching anything. A failure cannot be attributed without one.
- Gate every bump individually, before the next lands.
- Unit tests do not cover runtime-only changes such as server backends, event loops, or drivers. Boot the real service under its production entrypoint and exercise one live path.
- Re-run the vulnerability scanner after the sweep. Bumps add packages, and a sweep can introduce an advisory it did not start with. Report the after state honestly rather than quoting only the before and after numbers.
- When a scanner flags a package with no fix version, confirm against the advisory database before calling it unfixable.
  ```sh
  curl -s https://api.osv.dev/v1/vulns/<ID> | jq '.affected[].ranges'
  ```
  `last_affected: <newest release>` with no `fixed` event means no upstream fix exists. The remediations are then removing the dependency (a capability change, ask first) or accepting it with reachability evidence. Do not silently strip the extra that pulls it in.

## Traps

- Release notes describe intent, and the shipped manifest is what the resolver obeys. They may claim a bound was lifted while the installed metadata of the upgraded version still enforces it. Quote the constraint read from installed metadata, never from a changelog.
- An exact pin in a latest release is a genuine hard block. Report it as such with the evidence. Do not force it.
- Reviewers and advisors routinely answer a lockfile move with rebase-onto-main advice. Answer with the manifest diff, not with prose.
- Bumping the floor is not verifying: a `>=` bump in the manifest says nothing about the resolved version. Check the lockfile, then the installed tree.
- Issue titles lie by breadth: one title such as a broken streaming mode can name three unrelated defects across a release cycle.
- A repeating reviewer is cheap evidence: a human or bot raising the same objection across rounds shows the pointed-at thing was never checked. Read the source instead of re-arguing from context.

## Verify

Every holdback names its blocker, the exact specifier, and whether the declarer is at its newest release. Every landed bump reproduces the pre-bump gate output. Every moved lockfile matches the target manifest. Every retirement decision cites the installed file and line that covers the named defect; otherwise the mitigation stays with a removal condition on record. Every removed dependency passed the build check plus the unused-flag probes; every kept one is documented with its mechanism and a file:line.
