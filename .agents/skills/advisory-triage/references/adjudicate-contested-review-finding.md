---
name: adjudicate-contested-review-finding
description: 'Use when a review finding cites a project doc as binding, or asks for a style, import, or guard change the diff does not owe: classify descriptive versus binding, test the nit against the formatter, and pin the declined absence with mutation proof.'
---

# Adjudicate a contested review finding

Two failure modes cost the most time in review loops: capitulating to a confidently-wrong finding, and burning turns arguing about it. Both are avoidable with a cheap empirical check. Reviewer volume is not evidence: three sources repeating a claim is one claim.

## Case: the finding cites a project doc

- Bots and advisors quote `AGENTS.md`/`CLAUDE.md`/`CONTRIBUTING.md` sentences as mandates. Most such sentences are not mandates. Read the cited line in its section, then classify:

| Signal | Reading |
|---|---|
| Section titled *Gotchas*, *Notes*, *Background*; present-tense narration of what the code does today | Descriptive. It describes one implementation and binds no other code. |
| Section titled *Contract*, *Rules*, *Conventions*; MUST/NEVER/`use X for Y` phrasing | Binding. |

- Check whether the cited sentence even describes the code path in question. A doc line describing module A's natural behavior does not bind module B, which solves a different problem.
- Find the sentence's load-bearing clause. `A patch whose target symbol vanished raises AttributeError and blocks startup — intentionally fail-fast, so a bump is caught at boot, not silently unpatched` mandates fail-closed at boot. The exception type is the observed mechanism, not the requirement. Any error satisfying the clause complies.
- Look for a competing contract statement. Repos usually have an explicit error or style contract somewhere, and a contract statement outranks a gotcha description.
- Fix the real defect. A doc that only describes one of two implementations is genuinely incomplete, and that inconsistency is what generated the finding. Correct the doc to describe both, cite it in the reply, and the argument stops recurring. This makes the doc true rather than watering it down.

## Case: the finding asks for a style or formatting change

1. Apply the suggested change, run the repo's formatter or linter, and see if it survives. One command settles it:

```bash
# apply the suggested change, then:
<formatter> --fix . && git diff --stat   # did your change survive?
```

2. If the tool reverts it, the current state is the tool's output and the nit is tool-enforced. Verdict: not-addressing. Prove it by dumping the effective setting rather than asserting it:

```bash
ruff check --show-settings <file> | grep -E 'combine_as_imports|force_single_line|force_wrap_aliases'
```

3. Paste that output in the reply. Satisfying the nit would mean changing lint config repo-wide for a cosmetic preference: say so and price it.
4. Never assume a lint rule is off because it is absent from `select`. Defaults and inherited config surprise, so `--show-settings` is the check.

## Mode: pin the declined absence

When the verdict is decline, a reply alone can recur once a bot or reviewer lacks the context. Record the decline durably before answering:

1. Confirm the finding requested an added condition, guard, narrowing, or check that the correct behavior deliberately omits. Exclude findings already fixed, cosmetic findings without behavioral claims, and conditions whose addition already breaks the build (the compiler protects that case).
2. State the invariant as an absence: `This branch deliberately does not read X.` Re-check the verdict if this wording does not fit; the declination may not describe a real invariant.
3. Parameterize over the exact ignored values the requested condition would distinguish, and assert identical behavior across all of them. Explain in a test comment why those values must stay ignored, or a later cleanup mistakes the cases for redundant coverage.
4. Apply the rejected change verbatim as a mutation and run the suite: only the new pin tests may fail. Narrow the pin if other tests also fail; delete the test and keep the thread reply if nothing fails. A surviving mutation proves the test protects nothing.
5. Restore the source and rerun to green before committing.
6. Quote the finding in the reply and report the exact failing test names and mutation result.
7. Record the true deliberate absence and its rationale in the conventions document reviewers consult, when one exists, stating what the document lacked. Never edit conventions merely to make code appear compliant, and check the same document for understated, superseded, or contradictory wording that would restart the finding.

## Procedure

1. Quote the reviewer's ask, then lead with the evidence, not the verdict. Name the file:line, paste the tool output, link the doc section.
2. State what was fixed anyway. A contested finding almost always contains a smaller real defect, and conceding it makes the disagreement credible.
3. For a partially valid ask, implement the kernel and say plainly what was skipped and why. `Scan the vendored dependency's source for call sites` is answered by covering the wrapper's observable behavior instead, because asserting on code the repo does not own breaks on any upstream reformat.
4. When the verdict is decline, run Mode: pin the declined absence before answering, and attach the failing pin-test names to the reply.

## Traps

- Counting advisors: three sources repeating an unverified claim is one claim.
- Re-litigating after deciding: state the concern once, execute, move on.
- Editing a project doc purely to make the code look compliant is banned. Edit it only when the doc is factually incomplete, and say exactly what was incomplete.

## Verify

The reply quotes the ask, leads with file:line evidence or tool output, and records any concession as a fixed defect. A tool-enforced nit shows the `--show-settings` dump. When the decline is pinned, the rejected change fails exactly the named pin tests and the restored source passes the suite.
