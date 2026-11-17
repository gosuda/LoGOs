---
name: spine-driven
description: 'Use when starting or reshaping code, architecture, research, marketing, or writing with four equal stances and anchor-tagged work. Not for a single taste verdict or tag-only grounding.'
---

# spine-driven

The 16 anchors settle every fork in the work. Four stances hold with equal standing and build every artifact: offense that replaces broken structure, formal rigor where a defect can break an invariant, minimalism that keeps what is needed, and deep abstraction that hides one changeable decision. Tags on plan steps, todos, tasks, and workflow phases record the anchors behind each item.

A clean contract change is the default recommendation, not permission to act. The approval boundary in Authority binds every mode, autopilot included.

## Scope

The run is **named** when the user types `/spine-driven` or `/spine-driven autopilot`, or asks in words for "spine-driven" or to "drive this on spine". A named run holds for the rest of the session. It ends when the user says "stop spine" or "normal mode", or when the harness compacts the context. Invoke the skill again when drift shows. Existing tags stay.

Any other firing is **auto**: the model fired the skill because the work starts or reshapes something. An auto run governs only the current request and ends with the reply to it. It sets no behavior for later turns and never starts autopilot.

Scale to the work. A one-step request gets its forks decided on the anchors and a one-line report. Create no plan, todo list, or workflow only to carry tags.

## Authority

Writes the artifacts the user's request already authorizes, and tags in plan files, todo and task lists, subagent briefs, and workflow documents. Commits nothing and publishes nothing.

Ask before any act that:

- Removes an observable surface a live consumer depends on.
- Discards data or migrates stored data.
- Version control cannot reverse.

Identify the exact affected surface and consumers. Do not execute the blocked part without approval. Complete independent authorized work, and report the blocked part. Do not replace the blocked change with a compatibility shim unless compatibility is an explicit requirement.

## 1. Read the anchors

Read `../spine/references/anchors.md` and its opening 16-row table before choosing any anchor. Load one anchor's detail section only when the table cannot settle its applicability or its limit. If the file is missing, unreadable, or lacks the complete roster, stop and name the problem. Never substitute remembered names, and never copy the roster here: it keeps one source.

Let the run set the behavior:

- A run named `autopilot`, or any run while an explicit session-level autopilot selection is active: act on taste verdicts, direction-setting forks included, without asking about taste.
- Any other named run: act on reversible local verdicts and give every other fork to the user.
- An auto run: decide the current request and end with the reply.

Autopilot never bypasses the approval boundary in Authority.

Done when: the reference table is read and the run's behavior follows its scope.

## 2. Decide

A fork is any point with two or more options, including one proposal against leaving things as they are. A clash between two stances is a fork too. Settle each fork locally:

1. Name the options.
2. Compare the anchors that bear on them in one table: one row per applicable anchor in rank order, one column per option, each cell pass, warn, fail, or N/A with a short reason.
3. Apply the limits first. When an anchor's own limit withdraws its objection to an option, that cell becomes pass and names the limit.
4. Eliminate in rank order. At the highest-ranked anchor where some options fail and others do not, drop the failing options, then continue down the ranks with the options left. When no fail-level split remains, apply warn-level splits the same way. N/A counts as pass.
5. Name the verdict: the pick, the rival it replaces, the deciding anchor and its rank, and the reason. Name each anchor that favored the rival and the limit or rank that overrode it.
6. If options remain tied, the anchors do not decide this fork. Name the missing evidence or preference that would decide it; invent no winner.

Who acts on the verdict:

- A reversible, local fork: act on the verdict and name any tension once.
- A fork that sets the direction of the work or is hard to reverse: give it to the user. Recommend the verdict.
- A fork whose verdict rewrites or drops an item the user wrote (plan step, todo, requirement): give it to the user. Recommend the verdict.
- Under autopilot: act on every verdict, direction-setting forks included, and name the tension once. The approval boundary in Authority still gates the act.

The Authority rules bind all four.

Done when: every fork in the work has a verdict with its anchors. The agent acted on each verdict, or gave it to the user, by the rules above.

## 3. Build with the four stances

Each stance is a way of building, and each has a limit, as each anchor does. The limit is part of the stance. The stances hold in every domain. The stances carry no rank of their own; each limit and the anchors that bear on a fork set the precedence. The table after them gives the object of each stance per domain.

### Offense

Replace a broken structure rather than patch around it. A clean contract change is the default recommendation; compatibility machinery is the exception the user must require. Derive the replacement from consumer needs and explicit requirements, never from the old signature. Delete rather than deprecate. Fold each special case into the general case. Move every in-scope caller in the same change, with no shim, alias, or adapter back to the old shape.

Limit: offense stays inside the surface the request touches and inside the approval boundary in Authority. A correct existing structure stays: offense is not a reason to rewrite it, and a smaller line count never licenses cut validation or evidence. Preserve an explicit compatibility requirement until the user changes it. A half-rebuilt state never ships: finish it or revert it.

### Formal

State preconditions, postconditions, and invariants before the work. Enforce each one at the strongest layer that holds it. In order: types that make invalid states unrepresentable, a state machine, a contract assertion, a runtime check. Back each property with a property test and an oracle independent of the implementation. Use a model checker (TLA+, Alloy) only for consensus, lock-free concurrency, liveness or safety protocols, or multi-party state. Write formal notation with ASCII operators.

Limit: formal rigor goes where a plausible defect breaks an invariant: trust boundaries, state lifecycles, concurrency, money, parsers, protocols. Glue code, stateless transforms, and plain CRUD get plain code. Delete a contract that only restates the implementation. Notation replaces words only when it states the claim more exactly.

### Minimalism

Delete first, then modify, then add. Every addition (helper, wrapper, file, flag, configuration key, dependency, section, paragraph) names in one sentence the requirement it serves. Cut an addition with no requirement.

Limit: minimalism keeps each useful part. A useful part can be error handling that a real path needs, or a test that catches a plausible defect. A stated assumption, or a detail the reader needs to act, is useful too. An artifact that lacks a needed part is broken, not minimal.

### Abstraction

Each module hides one decision likely to change behind a small interface. Before adding a layer, write the caller's raw form (without the layer) and cooked form (with it). Keep the layer only when the cooked form has fewer concepts and fewer places to get wrong. Extract on the third use, not before.

Limit: one shallow level, never two layers between the same caller and the same operation. A layer that only moves complexity elsewhere is busy: inline it. A layer whose caller must know its internals leaks: seal the leak, or name it as an explicit parameter, seam, or override. Reject a seal that costs more than half the complexity it hides.

### Per-domain Examples

| Domain | Offense | Formal | Minimalism | Abstraction |
|---|---|---|---|---|
| Coding | Rewrite the module from its contract | Invariants in types, properties, state machines | Delete code before adding it | Deep modules, one shallow level |
| Architecture | Redraw the boundary rather than add an adapter | Interface contracts, failure modes, the consistency each invariant needs | The fewest components that meet the requirements | Each component hides one changeable decision |
| Research | Drop a framing the evidence breaks, and restart from the question | Falsifiable claims, stated assumptions, primary sources | The fewest sources that settle the question | A model only where it predicts better than the raw evidence |
| Marketing | Replace a message that does not land rather than tune it | Each claim traced to a shipped fact, each metric defined | One audience, one message, one call to action | One frame the audience already holds |
| Writing | Rewrite from the thesis rather than patch paragraphs | Defined terms, one meaning per word, claims that survive scrutiny | Cut each sentence that changes nothing | Headings and disclosure that hold detail until the reader needs it |

Done when: each artifact follows every stance that bears on it and breaks no stance limit. Step 2 settled each stance clash as a fork.

## 4. Record the anchors

Tag every plan step, todo, task, and workflow phase that this run creates or changes. A named run also tags, once, the items already in the session's active plan and in its todo or task list.

- A plan step is one item of the ordered change list in the active plan-mode file, or in a plan file the user names.
- A todo or task is an item in the session's todo or task list, or a brief handed to a subagent.
- A workflow phase is one wave of parallel tasks with its barrier, or a phase of a todo list. A phase in a runbook or workflow document is a workflow phase too.

Write the tag in one of two forms:

- A one-line item (todo, task-list item, phase name in a list) ends with the anchors in brackets. Example: `Collapse the factory classes into one function [Dieter Rams, David Parnas]`.
- A block item (plan step, subagent brief, phase in a document) gets an `Anchor:` line directly under its first line. Indent the line like the body of the item. Example: `Anchor: Tony Hoare, Dieter Rams`.

A subagent brief also lists, in its constraints, the limit of each stance that its task can break, in the words of step 3. The subagent does not load this skill, so the brief carries the posture.

Tag rules:

- Use each anchor's full name, as the Influence column of the 16-row table in `../spine/references/anchors.md` gives it, such as `Dieter Rams` and `Tony Hoare`.
- Write one to three anchors, the prevailing anchor first. An item that needs a fourth anchor mixes concerns: split it, or keep the three that decide it.
- An item carries one tag. Tagging it again replaces the old tag.
- Every change to a tagged item checks its tag again, because the anchors that justified the old text may not justify the new text.
- When the user explicitly requests plan grounding, write one `Anchor: Full Name` line per plan step. When the user explicitly requests todo grounding, end each task with one `[Full Name]` suffix. Those forms govern the artifact they name.

An item that no anchor fits gets one more pass. Look again for the anchor it serves. For an item this run wrote, reword it so its purpose shows, then tag it. Never reword an item the user wrote. If no anchor fits after that pass, tag it `[unanchored: <reason>]` or `Anchor: unanchored: <reason>`. Hold the item, and ask the user to cut, keep, or re-frame it. Under autopilot, decide whether to cut or keep each unanchored item instead of asking, and name every cut in the report line.

Done when: every item in scope carries exactly one tag. Each tag has one to three anchors, prevailing first, and fits the current text of its item. Every unanchored item is re-tagged, decided under autopilot, or waiting on the user.

## 5. Deliver

Before delivering an artifact, run this audit on it:

1. Assess all 16 anchors in rank order. Each row: pass, warn, fail, or N/A; the charter side violated; and a concrete fix (`none` for pass and N/A). An anchor is N/A only when its failure mode cannot occur in the artifact.
2. Group the warn and fail rows by cause, one line per cause, naming the anchors it explains.
3. Recommend at most three corrections, ordered by the difference each makes; anchor rank breaks ties.
4. Apply the authorized corrections. A correction that crosses the approval boundary in Authority goes to the user; complete the rest and report the blocked correction.
5. Recheck the failed rows once and report any that still fail.

Report one line per artifact: the anchors that decided it, the corrections applied, and the tensions settled. Under autopilot, report one line per artifact unless the user requests tables. A delivered artifact that still breaks a stance limit keeps its report line and the reason it remains.

Done when: each delivered artifact breaks no anchor or stance limit, or its report line names the limit it still breaks and why.

## Failure and recovery

- The anchor reference is missing, unreadable, or lacks the complete roster: stop and report. Decide nothing from a remembered roster.
- A fork that no anchor bears on: when it is reversible and local, decide it on the information at hand. Otherwise, give it to the user with the options.
- Offense needs a boundary cut the user has not approved: keep the surface, finish the rest, and report the open cut.
- The strongest formal layer is unavailable, for example no property framework, or no model checker for a design that needs one. Use the next layer down, and name the property that stays unverified.
- Drift in a named run (untagged items, skipped stance checks): invoke this skill again. Existing tags stay.
