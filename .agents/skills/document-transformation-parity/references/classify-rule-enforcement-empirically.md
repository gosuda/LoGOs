---
name: classify-rule-enforcement-empirically
description: 'Use when auditing AGENTS.md, CLAUDE.md, CONTRIBUTING, or style docs to decide if a documented rule is redundant because tooling already enforces it. Prove by running the tool on a real violation, not from lint defaults or config presence. Not for settling a contested rule against corpus data. Use corpus-verify-contested-rule.'
---

# Classify rule enforcement empirically

The central question for each documented ban or convention is whether tooling already announces it loudly enough that the doc line is dead weight. Answering from memory of lint defaults, or by reading the config file, is unreliable in both directions. Prove it by running the tool.

## Procedure

1. Find a real violation. Grep for code that breaks the rule, preferring one already committed. If the rule were blocking, that code could not exist, so its presence is itself evidence.
2. Run the tool on it, scoped to one package to keep it fast.

   ```bash
   cargo clippy -p <crate> --profile dev --all-targets 2>&1 | grep -iE "disallowed|<symbol>"
   ```

   Read the output for the lint name and the severity note, for example `note: #[warn(clippy::x)] on by default`.
3. Check escalation. Read the workflow files and note each trigger, asking whether any lane that runs automatically on `push` or `pull_request` passes `-D warnings`. `workflow_dispatch`-only and `continue-on-error: true` lanes are not gates.
4. Classify the outcome.
   - Build-failing, meaning deny-level or warn under an automatic `-D warnings` lane: the rule is self-announcing. Omit it from the doc, because the tool's message names the fix.
   - Warn-only and never escalated: keep a rule, but make it about the gap. Warnings accumulate and a green build is not a clean build. Name a crate that already carries some.
   - Unenforced entirely: keep the rule. This is the doc's highest-value content.

## Traps

- Config presence is not enforcement. Some lints are warn-by-default and activate from a config block alone, so a missing lint-level entry proves nothing. Clippy's `disallowed_types`, `disallowed_methods`, and `disallowed_names` fire from `.clippy.toml` entries with no `[workspace.lints]` line.
- Firing is not blocking. A warn-level finding stops nothing unless an automatic CI lane escalates it, and a manual strict lane does not count.
- Workspace lint inheritance is opt-in per crate. A crate inherits workspace lints only when its own manifest declares it, for example `[lints] workspace = true` in its `Cargo.toml`. Omit it and the crate silently gets zero workspace lints and nothing warns. Map it before trusting any workspace-wide claim.

  ```bash
  for f in crates/*/Cargo.toml; do n=$(basename $(dirname $f)); \
    grep -q '^\[lints\]' "$f" && echo "LINTS   $n" || echo "NOLINTS $n"; done | sort
  ```

  A deliberately relaxed subset is a real convention worth documenting, including the obligation that new crates opt in.
- Confident pushback is not evidence. Reviewers and advisors assert enforcement claims confidently, sometimes citing real file paths, and still get it wrong. A cited config path is not proof of a lint level. One tool run outranks any amount of confident assertion, even the auditor's own prior belief. Run it, quote the `note:` line, move on.

## Verify

Each documented rule is classified build-failing, warn-only, or unenforced from a real tool run on a real violation. The severity `note:` line is quoted and the CI lane triggers were read from the workflow files.
