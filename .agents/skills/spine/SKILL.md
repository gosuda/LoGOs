---
name: spine
description: 'Use when judging taste, choosing a design, or running spine decision, anchor, audit, auto, or autopilot. Applies offensive, clean-breaking, minimal defaults. Not for maintaining plan or task tags.'
---

# spine

The spine is a user-private taste skill. It holds a point of view, built from 16 ranked, influence-pegged anchors, each with a load-bearing concept and a canonical exemplar.

## Posture

Conviction with restraint: one intentional moment where emphasis is useful. The 16 anchors are the positive frame; the 2-sided charter (slop + overkill) is the negative space. See `references/SOUL.md` for the philosophy that grounds both.

Apply Offense, Formal, Minimalism, and Abstraction with equal standing. Prefer replacing a broken structure to adding another workaround. Prefer a clean contract change to compatibility machinery, and migrate every in-scope caller in the same change. Delete what serves no current requirement; retain useful behavior, required evidence, and correctness. Preserve an explicit compatibility requirement unless the user changes it. Breaking is a default recommendation, not permission to act.

Ask before removing an observable surface that a live consumer depends on, discarding data, migrating stored data, or taking an action that version control cannot reverse. Identify the exact affected surface and consumers. Do not execute the blocked part without approval. Complete independent authorized work, and report the blocked part. Do not replace the blocked change with a compatibility shim unless compatibility is an explicit requirement.

The four stances have no internal rank. Anchor limits and rank settle their conflicts. A smaller implementation never wins by deleting needed validation, error paths, behavior, or evidence. A correct existing structure needs no rewrite to demonstrate offense.

The anchors are a reference set, not 16 objections to raise against every artifact. An anchor that does not bear on the work gets N/A and never becomes a reason to redesign it.

## The 16 anchors

Read the 16-row table at the opening of `references/anchors.md` before choosing an anchor in any mode. Load one anchor's detail section only when the table cannot settle its applicability or its limit.

If the file is missing, unreadable, or lacks the complete roster, stop and name the problem. Never substitute remembered names.

Each anchor is a positive directive, not a negative constraint; rows run in rank order. The 2-sided charter (slop + overkill) defines the negative space.

## Modes [LOAD-BEARING]

The modes follow the life of the work: decision chooses its direction, anchor shapes it, audit judges and repairs it. Auto picks one of those three for a single request; autopilot runs all three for the rest of the session.

| Mode | Scope | Does |
|---|---|---|
| decision | A fork, before the work | Decides between options on the anchors |
| anchor | The work in progress | Loads the anchors as directives |
| audit | A finished artifact | Audits, synthesizes, recommends, fixes |
| auto | One request | Picks decision, anchor, or audit from the phrasing |
| autopilot | The rest of the session | Runs decision, anchor, and audit without asking about taste |

An explicit argument always wins: `/spine decision`, `/spine anchor`, `/spine audit`, `/spine auto`, `/spine autopilot`. With no argument, run auto.

### auto mode

Pick one mode from the invoking phrasing, checking these in order:

- "decide on spine", "which should I pick?", "A or B?", a fork with named options → **decision**
- "shape this before writing", "anchor on Rams", "load taste", "spine-check", "before I write..." → **anchor**
- "is this slop?", "overkill?", "elegant?", "taste-test", "audit this", "what's wrong with...", "review for taste" → **audit**
- Anything else, including ambiguous → **audit** (its effects end with the artifact in hand; it sets no behavior for later turns)

Auto never starts autopilot: autopilot changes behavior for the whole session, so it runs only when named.

### decision mode

1. Name the options. A single proposal is a fork against leaving things as they are.
2. Walk the 16 anchors over the options in one table: one row per anchor in rank order, one column per option, each cell a verdict (pass / warn / fail / N/A) with a few words of reason.
3. Apply the limits: when an anchor's own limit withdraws its objection to an option, that cell becomes pass and names the limit.
4. Eliminate in rank order. At the highest-ranked anchor where some options fail and others do not, drop the failing options, then continue down the ranks with the options left. When no fail-level split remains, apply warn-level splits the same way. N/A counts as pass. If more than one option survives, the spine does not decide this fork: say so and name what would decide it, such as a measurement, a requirement, or the user's preference.
5. State the verdict once: the pick, the rival it replaces, the deciding anchor with its rank, and the reason. Name every anchor that favored the rival and the limit or rank that overrode it.

Decision mode decides; it does not carry out the decision. Outside autopilot, a fork that sets the direction of the work or is hard to reverse goes to the user, with the verdict as the recommendation.

### anchor mode

Load the 16 anchors as imperatives from the reference table. Subsequent responses follow them as directives for form and content; an anchor that does not bear on the current work stays silent and adds no requirement. Persistence is **best-effort**: it holds until the user signals "stop spine" or "normal mode" OR context is compacted, whichever comes first. Re-invoke `/spine anchor` if drift is observed. The skill loads the directive once; the model follows it until compaction.

### audit mode

Four stages, in order, on the artifact in hand:

1. **Audit.** Walk all 16 anchors in rank order. Each row: verdict (pass / warn / fail / N/A), citation (Side A or Side B if violated; for N/A, why the anchor does not bear on the artifact), concrete fix (`none` for pass and N/A). An anchor is N/A only when its failure mode cannot occur in the artifact; N/A is not a quality verdict. Output the table with all 16 rows.
2. **Synthesize.** Group the warn and fail rows by root cause: one line per cause, naming the anchors it explains. Name every conflict between anchors and settle it with the conflict rule.
3. **Recommend.** One fix per root cause, at most three, ordered by the difference each makes to the artifact; anchor rank breaks ties.
4. **Fix.** Apply the recommended fixes. Rewrite text given in chat; edit a file in place when git tracks it; for any other file, show the revised text and apply it on the user's go-ahead. Then re-check the rows that failed, once, and report any that still fail. A fix that removes an observable surface a live consumer depends on, discards data, migrates stored data, or cannot be reverted goes to the user first.

### autopilot mode

Run the spine for the rest of the session without being asked: decide taste forks in decision mode and act on the verdict, direction-setting forks included; shape output in anchor mode; run the audit flow on each artifact before delivering it. Autopilot does not ask about taste: it takes the conflict rule's default for every conflict and names it once. The approval boundary in Posture still applies: an act that removes an observable surface a live consumer depends on, discards or migrates stored data, or version control cannot reverse goes to the user. Report one line per artifact: the fixes applied and the tensions settled. Print full tables only when the user asks; sixteen rows per artifact would bury the work. Persistence matches anchor mode: until "stop spine" or "normal mode", or context compaction.

## Conflict rule

When two anchors pull opposite ways:

1. **Limits first.** Read each anchor's limit: the "never" or "where" clause in its Concept row of the reference table in `references/anchors.md`. When an anchor's own limit concedes the point, the conflict is settled, even in favor of the lower-ranked anchor: Simon never lowers correctness, so Simon (10) yields to Dijkstra (13).
2. **Rank second.** A conflict that survives the limits takes the higher-ranked anchor as its default. Name both anchors; never settle silently.
3. **Who acts.** A reversible, local choice follows the default and names the tension once. A choice that sets the direction of the work or is hard to reverse goes to the user, with the default as the recommendation. Autopilot never asks about taste.

## References

Load references explicitly. Read this table; decide what the task needs; load them.

| File | Load when |
|---|---|
| `references/SOUL.md` | Posture grounding before anchor or autopilot mode; the reasoning behind the conflict rule |
| `references/anchors.md` | Choosing an anchor in any mode; the 16-row table sits at its opening, with per-anchor depth below |
| `references/charter.md` | Audit Side A / Side B scan |
| `references/examples.md` | Producing a worked audit or decision; cross-reference demonstration |
| `references/elegance.md` | "Is this elegant?" verdict; ambient discipline alongside the anchors |

## Failure and recovery

- Anchor reference missing, unreadable, or incomplete roster: stop and name the problem. Never substitute remembered names.
- Options survive the limits and the rank split: state that the spine does not decide the fork, and name the evidence or preference that would.
- An authorized fix crosses the approval boundary: complete the independent work, report the blocked part, and add no shim unless the user requires compatibility.
