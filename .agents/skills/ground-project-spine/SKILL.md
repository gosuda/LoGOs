---
name: ground-project-spine
description: 'Use when grounding project instruction rules on spine or checking their anchors after edits. Assesses posture and tags each rule. Not for global instructions or rewriting project rules.'
---

# ground-project-spine

A project rule with no anchor is a rule with no reason. The project's instruction files steer every agent session, so each rule in them must serve one of the 16 spine anchors or become a candidate for cutting. A rule can serve an anchor and still preserve an obsolete contract, so assess posture before tagging.

## Authority

Edits only the project's instruction files, or their sources, and only their tags. Changes no rule's wording, deletes nothing, and commits nothing; version control reverts every change. Posture findings go to the user in chat.

## 1. Find the rules

The instruction files are every `AGENTS.md` and `CLAUDE.md` that the project's version control tracks, at the root and in subdirectories. Without version control, use the two root files. Skip a file that only points to another, such as a symlink or a file whose whole content is an include line like `@AGENTS.md`, so each rule is tagged once, at its source. Files outside the project, such as the user's global `~/.claude/CLAUDE.md`, hold no project rules.

When a file is generated from another source (its header or a project script says so), tag the source instead and tell the user which command regenerates the file. When the source cannot be found, report that file's rules and anchors in chat and leave the file unchanged.

If the project has no instruction files, stop and say so.

A rule is one directive that tells an agent what to do or not do: a list item, a table row, or a directive sentence inside a paragraph. Headings, descriptions, and examples are not rules.

Done when: the instruction files and their rules are identified, or the missing-instruction-file report is given.

## 2. Read the anchors

Read `../spine/references/anchors.md` and its opening 16-row table. Load one anchor's detail section only when the table cannot settle its applicability or its limit. If the file is missing, unreadable, or lacks the complete roster, stop and name the problem. Never substitute remembered names.

Done when: the reference table is read.

## 3. Assess posture

For each rule, check whether it:

- Adds a workaround where a structural replacement meets the same requirements more simply.
- Preserves an obsolete contract through a shim without an explicit compatibility requirement.
- Adds a layer, flag, dependency, or procedure without a current requirement.
- Cuts needed behavior, validation, evidence, or a useful abstraction in the name of minimalism.

Apply all four stances with equal standing: offense, formal rigor, minimalism, and abstraction. An anchor tag is not proof that the rule passes these checks. For a conflicting rule, report its exact text or location, the requirement or stance it conflicts with, and one proposed correction. Name the concrete replacement: the structure to remove or replace and the callers or consumers to migrate. Do not restate the cut-or-re-frame rule as the correction. When a correction would break a live consumer's surface or affect stored data, report the approval it needs. Do not apply the correction through a tagging operation.

Done when: every rule has a posture verdict, and every unresolved correction is reported.

## 4. Tag every rule

Give every rule exactly one anchor: the one of the 16 it serves most directly, or the higher-ranked of two that serve it equally. One anchor, not a list; a rule that needs three anchors to justify it is usually three rules.

Write the anchor's full name, as the Influence column of the reference table gives it, in brackets at the end of the rule: `- Parse request bodies with the shared schema before use. [Tony Hoare]`. Tag the last line of a rule that spans lines, the end of the last cell of a table row, and the end of a directive sentence inside a paragraph. A rule that serves none ends with `[unanchored: <one-line reason>]`, which tells the user to cut or re-frame it. A rule carries at most one tag; tagging it again replaces the old tag. The user decides every cut and every rewording; this skill only tags.

Done when: every rule in every instruction file carries exactly one tag and a reported posture finding or a pass.

## 5. Re-check on every edit

While the skill is active, every edit to an instruction file runs the posture assessment and the tagging again for the rules it adds or changes. A new rule gets its tag when it is written. A rule whose meaning changed gets its posture and anchor checked again, because the anchor that justified the old rule may not justify the new one.

Done when: every rule's tag and posture verdict fit its current text.

## 6. Tension

When two anchors pull opposite ways on one rule, for example Dieter Rams saying compress and Milton Erickson saying shape to the reader, settle it by limits first, then rank:

1. Apply both anchors' limits. When an anchor's own limit concedes the point, it loses, even when it ranks higher.
2. Otherwise the higher-ranked anchor prevails as the default.
3. Name both anchors. Tag the rule with the prevailing anchor and name the other once in chat.
4. When the tension sets the direction of the project or is hard to reverse, request the user's decision and recommend the default.

Done when: every detected tension is settled or put to the user, with both anchors named.

## Persistence

The tags live in the instruction files, so every later session that loads those files sees each rule's anchor. The re-check rule is best-effort: it holds until the user says "stop spine" or "normal mode", or until context is compacted, whichever comes first. Invoke the skill again when drift shows; the existing tags stay.

## Failure and recovery

- No instruction files: report it and tag nothing outside the project.
- Anchor reference missing, unreadable, or incomplete roster: stop and name the problem. Never substitute remembered names.
- Missing generated source: report that file's rules and anchors in chat and leave the file unchanged.
- Posture correction that needs approval: report the required approval. Tagging never applies the correction.
