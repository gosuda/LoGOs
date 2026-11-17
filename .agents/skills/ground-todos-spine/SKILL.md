---
name: ground-todos-spine
description: 'Use when grounding the current task list on spine or checking anchors after updates. Assesses posture and tags each task. Not for executing tasks or rewriting their scope.'
---

# ground-todos-spine

A task with no anchor is a task with no reason. Work that serves one of the 16 spine anchors is worth doing; work that serves none is a candidate for cutting. A task can serve an anchor and still add a layer with no current requirement, so assess posture before tagging.

## Authority

Changes only the task list, and only its tags. Preserves every other word and all task state. Writes no files. Posture findings go to the user in chat.

## 1. Find the tasks

The tasks are the session's current todo or task list. If the list is empty, report that there are no tasks to ground and create none.

Done when: the task list is identified, or the empty-list report is given.

## 2. Read the anchors

Read `../spine/references/anchors.md` and its opening 16-row table. Load one anchor's detail section only when the table cannot settle its applicability or its limit. If the file is missing, unreadable, or lacks the complete roster, stop and name the problem. Never substitute remembered names.

Done when: the reference table is read.

## 3. Assess posture

For each task, check whether it:

- Adds a workaround where a structural replacement meets the same requirements more simply.
- Preserves an obsolete contract through a shim without an explicit compatibility requirement.
- Adds a layer, flag, dependency, or procedure without a current requirement.
- Cuts needed behavior, validation, evidence, or a useful abstraction in the name of minimalism.

Apply all four stances with equal standing: offense, formal rigor, minimalism, and abstraction. An anchor tag is not proof that the task passes these checks. For a conflicting task, report its exact text or location, the requirement or stance it conflicts with, and one proposed correction. Name the concrete replacement: the structure to remove or replace and the callers or consumers to migrate. Do not restate the cut-or-re-frame rule as the correction. When a correction would break a live consumer's surface or affect stored data, report the approval it needs. Do not apply the correction through a tagging operation.

Done when: every task has a posture verdict, and every unresolved correction is reported.

## 4. Tag every task

Give every task in the current list exactly one anchor: the one of the 16 it serves most directly, or the higher-ranked of two that serve it equally. One anchor, not a list; a task that needs three anchors to justify it is usually three tasks.

Write the anchor's full name, as the Influence column of the reference table gives it, in brackets at the end of the task text: `Collapse the factory classes into one function [Dieter Rams]`. A task that serves none ends with `[unanchored: <one-line reason>]`, which tells the user to cut or re-frame it. A task carries at most one tag; tagging it again replaces the old tag. To tag tasks that already exist, rewrite the list once with the tags added and every other word unchanged.

Done when: every task's text ends with exactly one tag and a reported posture finding or a pass.

## 5. Re-check on every update

Every change to the list runs the posture assessment and the tagging again. A new task gets its tag when it is created. A task whose scope changed gets its posture and tag checked again, because the anchor that justified the old scope may not justify the new one.

Done when: every task's tag and posture verdict fit its current text.

## 6. Tension

When two anchors pull opposite ways on one task, for example Dieter Rams saying compress and Milton Erickson saying shape to the reader, settle it by limits first, then rank:

1. Apply both anchors' limits. When an anchor's own limit concedes the point, it loses, even when it ranks higher.
2. Otherwise the higher-ranked anchor prevails as the default.
3. Name both anchors. Tag the task with the prevailing anchor and name the other once in chat.
4. When the tension sets the direction of the work or is hard to reverse, request the user's decision and recommend the default.

Done when: every detected tension is settled or put to the user, with both anchors named.

## Persistence

The tags live in the task text, so they last as long as the list. The re-check rule is best-effort: it holds until the user says "stop spine" or "normal mode", or until context is compacted, whichever comes first. Invoke the skill again when drift shows; the existing tags stay.

## Failure and recovery

- Empty task list: report no tasks to ground and create none.
- Anchor reference missing, unreadable, or incomplete roster: stop and name the problem. Never substitute remembered names.
- Posture correction that needs approval: report the required approval. Tagging never applies the correction.
