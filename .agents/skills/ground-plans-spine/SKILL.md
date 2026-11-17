---
name: ground-plans-spine
description: 'Use when grounding plan steps on spine or checking their anchors after edits. Assesses posture and tags each step. Not for executing the plan or rewriting its requirements.'
---

# ground-plans-spine

A plan step with no anchor is a step with no reason. A step that serves one of the 16 spine anchors is worth executing; a step that serves none is a candidate for cutting. A step can serve an anchor and still add a workaround where a structural replacement meets the same requirements, so assess posture before tagging.

## Authority

Writes only `Anchor:` lines in the plan document. Changes no other text in the plan and rewrites no requirement. Posture findings go to the user in chat.

## 1. Find the steps

The plan is the plan document in use: the active plan-mode file, or the plan file the user names. If there is no plan document, stop and say so. A step is one item of the plan's ordered change list, such as each numbered step under an Approach heading. Headings, context paragraphs, file lists, and verification checks are not steps.

Done when: the plan document and its steps are identified, or the missing-plan report is given.

## 2. Read the anchors

Read `../spine/references/anchors.md` and its opening 16-row table. Load one anchor's detail section only when the table cannot settle its applicability or its limit. If the file is missing, unreadable, or lacks the complete roster, stop and name the problem. Never substitute remembered names.

Done when: the reference table is read.

## 3. Assess posture

For each step, check whether it:

- Adds a workaround where a structural replacement meets the same requirements more simply.
- Preserves an obsolete contract through a shim without an explicit compatibility requirement.
- Adds a layer, flag, dependency, or procedure without a current requirement.
- Cuts needed behavior, validation, evidence, or a useful abstraction in the name of minimalism.

Apply all four stances with equal standing: offense, formal rigor, minimalism, and abstraction. An anchor tag is not proof that the step passes these checks. For a conflicting step, report its exact text or location, the requirement or stance it conflicts with, and one proposed correction. Name the concrete replacement: the structure to remove or replace and the callers or consumers to migrate. Do not restate the cut-or-re-frame rule as the correction. When a correction would break a live consumer's surface or affect stored data, report the approval it needs. Do not apply the correction through a tagging operation.

Done when: every step has a posture verdict, and every unresolved correction is reported.

## 4. Tag every step

Give every step exactly one anchor: the one of the 16 it serves most directly, or the higher-ranked of two that serve it equally. One anchor, not a list; a step that needs three anchors to justify it is usually three steps.

Write the anchor's full name, as the Influence column of the reference table gives it, as its own line directly under the step's first line, indented like the step's body so it stays part of the step:

    Anchor: Tony Hoare

A step that serves none gets `Anchor: unanchored: <one-line reason>`, which tells the user to cut or re-frame it. A step carries at most one `Anchor:` line; tagging it again replaces the old line.

Done when: every step has exactly one `Anchor:` line and a reported posture finding or a pass.

## 5. Re-check on every edit

Every edit to the plan runs the posture assessment and the tagging again for the steps it adds or changes. A new step gets its `Anchor:` line when it is written. A step whose scope changed gets its posture and anchor checked again, because the anchor that justified the old scope may not justify the new one.

Done when: every step's `Anchor:` line and posture verdict fit its current text.

## 6. Tension

When two anchors pull opposite ways on one step, for example Rams saying compress and Erickson saying shape to the reader, settle it by limits first, then rank:

1. Apply both anchors' limits. When an anchor's own limit concedes the point, it loses, even when it ranks higher.
2. Otherwise the higher-ranked anchor prevails as the default.
3. Name both anchors. Write the prevailing anchor in the step's `Anchor:` line and name the other once in chat.
4. When the tension sets the direction of the plan or is hard to reverse, request the user's decision and recommend the default.

Done when: every detected tension is settled or put to the user, with both anchors named.

## Persistence

The `Anchor:` lines live in the plan file, so they survive compaction and reach whoever executes the plan. The re-check rule is best-effort: it holds until the user says "stop spine" or "normal mode", or until context is compacted, whichever comes first. Invoke the skill again after compaction to resume the re-check; the existing lines stay.

## Failure and recovery

- No plan document: report it and create no substitute plan.
- Anchor reference missing, unreadable, or incomplete roster: stop and name the problem. Never substitute remembered names.
- Posture correction that needs approval: report the required approval. Tagging never applies the correction.
