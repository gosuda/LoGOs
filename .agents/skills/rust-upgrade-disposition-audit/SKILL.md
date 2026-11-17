---
name: rust-upgrade-disposition-audit
description: "Use after a multi-workspace Rust dependency upgrade to classify every outdated candidate as verified, held, or removed with exact parent requirements, and to audit lock, license, and advisory churn against a baseline."
---

# Rust upgrade disposition and churn audit

Run this after the upgrade commits land and before the final report. It supports the `deps-upgrade` skill; it does not replace it.

## Inputs to keep from the start
- A baseline snapshot of every `Cargo.lock` (copy them before any edit).
- A baseline `cargo metadata --locked --all-features --format-version 1` per workspace. Always pass `--all-features`; without it the package list omits optional crates and the counts do not match the lock.
- Candidate rows `(name, old, target, tier)` per workspace from the registry API.

## Classify each candidate row against the FINAL lock
1. Old version still in the lock: **held**. Find the parents with `cargo metadata`: for each resolved edge into `(name, old)`, read the parent's declared requirement. Keep only parents whose requirement rejects `target` (write a small semver matcher: caret, tilde, `=`, comparison ranges, `0.x` caret rules). Zero blocking parents means the row is misclassified or blocked another way; stop and inspect (see the traps below).
2. Old gone, a different version in the SAME line is present (same major, or same `0.minor`): the edge moved by a patch or minor. A major candidate is then still **held** (name the parent that pins the line). Do not report it as applied just because the target already exists for another consumer.
3. Old gone, no same-line version, target line present: **verified**.
4. Old gone, package absent: **removed from graph**; name the commit that removed its parent.
5. Check that no held major rests on your own manifest alone; if one does, fix the manifest or justify it.
6. If you removed only your own edge to an old line (for example a dev-dependency) while a third-party parent keeps it, the row stays held. Say that your edge moved and name the commit.

## Churn and risk checks
- Package-set and license comparison: diff name/version/license from the two metadata sets. Label it a package and license comparison unless a real SBOM tool ran.
- `difft --display inline` of each baseline lock against the final lock for the audit record.
- Compare git sources and checksum presence against the baseline.
- `cargo audit --file <lock>` on every lock with a refreshed advisory DB, then repeat on the BASELINE locks with the same DB to show what the upgrades fixed.
- State held security fixes that scanners miss (patch held by an exact pin, depth limits, upstream fixes without advisory IDs).

## Traps
- A prerequisite commit that edits manifests may let cargo re-resolve open ranges and move unrelated locks. Read its lock diff and disclose it, or rebuild the lock from the baseline.
- `git diff` may run an external diff tool; use `--no-ext-diff` when parsing output.
- A Python `dict.setdefault(key, expensive())` evaluates the argument every call; cache with an explicit membership test before calling `cargo metadata`.
- The eval `commit` tool cannot reword a commit without selecting changes; pick the final subject before committing.
- Mixed workspaces: report per-workspace results (`verified in A,B; held in C: reason`).
- A held patch with no blocking parent of `old` can be blocked by the TARGET's own requirements. Umbrella crates such as `futures` need sibling crates at the same patch, so an exact pin on one sibling in your manifest holds the umbrella. Read the target's `Cargo.toml` in the registry source and name both the target requirement and your pin.
- A patch row blocked by your own exact pin (`=x.y.z`) cannot move in a lock-only patch sweep. Report it as held with the pin's location and any upstream security fix; moving the pin is a separate manifest commit, outside the lock-only batch.
