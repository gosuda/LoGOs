---
name: agents-md-scout-pipeline
description: 'Use when generating or auditing AGENTS.md or CLAUDE.md for a large or unfamiliar repo with parallel research subagents. Not for deciding whether a single documented rule is tooling-enforced: use classify-rule-enforcement-empirically.'
---

# `AGENTS.md` research with parallel scouts

Content policy belongs to `inits`, which decides what may be written through its two admission gates. This skill is the research and verification pipeline around it for repos too large to read directly, roughly 500 or more source files, or unfamiliar. For a small repo, read it directly instead of fanning out.

## Procedure

1. Read `inits` first and put both admission gates in the shared context, not in each task.
2. Brief every scout with four clauses. Clause one: both gates verbatim with the explicit do-not-report list. Clause two: a `path:line` citation requirement with ungrounded claims dropped. Clause three: the rejection list with gate attribution. Clause four: quality over count. The do-not-report list covers directory tours, per-module descriptions, dependency inventories, generic best practices, and anything one `grep` answers. Without it, scouts return accurate but useless repository summaries. The rejection list is the highest-value part of the response. Scouts prune their own weak candidates, and the rejects show which gate is doing work. Uncapped scouts pad, so state that four excellent rules beat fifteen padded ones.
3. Ask for the failure mode of each rule, meaning what silently breaks when it is violated, not the mechanism. A rule whose violation fails the build is a gate-2 reject, and naming the silent breakage makes the scout self-filter.
4. Ask for plain markdown prose in the final message body, never JSON, when the deliverable is reasoning with citations. A schema result routinely loses the per-rule prose and leaves only a file list, and recovering it costs a round trip. If it happens anyway, `hub send` a follow-up naming the exact shape and a word cap. One workable shape is a per-rule block of heading, why, evidence `path:line`, and confidence, top five only, under 450 words.
5. Slice one scout per surface that has its own failure modes, not per directory. Typical surfaces are the runtime or core loop, the tool or plugin contract, the UI or render layer, and build and config. Cross-cutting conventions and the verification surface complete the list. Add a dedicated verification scout whenever the repo may lack tests, because its finding usually leads the document. Tell the cross-cutting scout to prove dominance with counts: a convention in 3 files is not a rule, but 90 call sites is.
6. Verify before done. Script a check that every cited path resolves. Run the command the document leads with personally, and spot-check the two or three highest-stakes rules against source. Never ship the lead command on a scout's word, and treat security or cache boundary claims as the highest stakes.

## Traps

- Path-regex phantom misses: `\.(?:ts|tsx)` matches `.ts` inside `.tsx` and reports phantom missing files. Order alternations longest-first and anchor with `\b`.
- Scout reasoning that contradicts readable config: a claim that `.ts` imports break `tsc` while `allowImportingTsExtensions: true` sits in `tsconfig.json` is rejected on sight. Reject the claim, not the config.
- A user-supplied descriptive outline collides with the gates. Convert what converts: Development Commands, Testing or QA, Tooling Preferences, and Conventions all have normative forms. Refuse what cannot: overview, architecture tour, key directories, and file inventories are the categories gate 1 rejects. State the split explicitly by mapping each requested heading to where it landed or why it was cut. Offer a separate `ARCHITECTURE.md` for the descriptive material.
- A rejected heading can hide a normative rule: an `Architecture` request can conceal an entrypoint init-sequence invariant worth admitting. Follow the lead, then admit only the normative residue.

## Verify

Every cited path resolves by script. The document's lead command was run personally rather than trusted to a scout. The highest-stakes rules were spot-checked against source.
