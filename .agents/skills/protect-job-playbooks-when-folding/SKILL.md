---
name: protect-job-playbooks-when-folding
description: "Use when a new authoring or naming rule is applied retroactively to a skill tree and candidate skills must be folded, merged, or retired; profile each candidate first so a job playbook holding absorbed reference sets is never folded like a one-off procedure."
---

Applying a rule retroactively to a skill tree is not the same as applying it forward. A skill whose name violates a naming rule can still be a load-bearing job playbook. Fold by structure, never by name.

## Profile every candidate before folding

For each candidate skill directory:

1. List its files. A `SKILL.md` plus `references/` (or `scripts/`, `assets/`) that holds absorbed cards is a **job playbook**: it owns a job and hosts other skills' procedures. Keep it invocable.
2. A directory with only `SKILL.md` and no absorbed reference set is a **one-off procedure**: it may fold into a genuine owner.
3. Name a genuine owner only when another skill's job already owns the procedure (shared repo, shared toolchain, shared outcome). If no owner exists, keep the one-off invocable and report it as an orphan. Never fold into the least-bad fit and call it ownership.

## Fold only the one-offs

1. Record each fold as target, owner, and reference path before moving anything.
2. Move the `SKILL.md` byte-identically to `<owner>/references/<slug>.md`. If the target carries its own assets, move the whole directory to `<owner>/references/<slug>/` so its relative links still resolve.
3. Append an index row in the owner's body: slug, reference path, one-line trigger.
4. Delete the emptied target directory.

## Move mechanics (managed-skills tree)

- `git mv` fails when the destination parent does not exist: `mkdir -p <owner>/references` first.
- Inside the moved `SKILL.md`, `skill://<old-name>/...` display text and link text become dead routes. Rewrite them to `skill://<owner>/references/<slug>/...`; relative `(references/...)` targets still resolve and stay untouched. Bodies of the reference files stay byte-identical.
- Registration is directory-derived: the moved skill stops being invocable on its own the moment the directory leaves `managed-skills/`. No delete call is needed or possible afterward.
- Check inbound routes from other skills before moving; rewrite them to the new canonical path.

## Prove it

1. Byte-identity against the source at `HEAD`, not against an older backup; a backup taken before later edits shows false mismatches.
2. Zero dead routes: no active file names a folded slug without a reachable reference path.
3. Metadata validation passes for every touched owner.
4. Recount invocable directories and report the delta.

## Failure recovery

A mistaken fold of a job playbook is detected by its file count: restore the directory from `git checkout HEAD -- <path>`, remove the index row from the wrong owner, and redo the candidate list with the playbook excluded. Verify the restore before continuing.

Untracked or ambient skills are never folded without owner approval; copy them out first.
