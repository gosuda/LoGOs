---
name: duplicate-search-before-defect-investigation
description: 'Use when turning a user-reported symptom into a tracker issue, to run `gh issue list` queries with multiple symptom phrasings before deep source investigation. Not for checking whether a plan is already implemented upstream: use verify-plan-not-already-upstream.'
---

# Search tracker duplicates before defect investigation

Tracker search comes first, not last. A maintainer or bot often already named the mechanism and opened a fix branch. An investigation would otherwise re-derive it and often land on a wrong theory.

## Procedure

1. State the symptom in one sentence.
2. Run the search before reading source.
3. Fire 3 to 5 queries with different framings. GitHub issue search is term-based. One phrasing often returns nothing while an exact duplicate sits one synonym away:
   ```bash
   for q in "<component> <verb> <symptom>" \
            "<what the user sees>" \
            "<what the system does instead>" \
            "<the workaround the user found>"; do
     echo "### $q"
     gh issue list --repo <target> --state all --limit 6 --search "$q"
   done
   ```
4. Vary the axis, not just the wording: the surface, the observed failure, the contradiction, and the trigger. Surface framings: `plan review`, `overlay`, `transcript`. Observed-failure framings: `freeze`, `hangs`, `no render`, `hides progress`. Contradiction framings: `agent keeps running`, `nothing paints`. Trigger framings: `after approve`, `compact-then-execute`.
5. Search with `--state all`. A closed issue is still decisive. `closed-as-not-planned` usually means the issue could not be reproduced and needs environment details. That states exactly what evidence to gather.
6. A hit is not automatically an abort. Read each hit for three things:
   1. Same mechanism, or only same symptom? Same symptom under a different mechanism is not a duplicate.
   2. Is there an open fix? Read linked pull requests, since `gh` and `pr://<N>` show merge state. A pull request that is open and clean but unmerged explains why the user still hits the bug on the latest release.
   3. Still present in the checkout? Open the exact line the pull request claims to change. Pre-fix code still there proves the user's build is affected. That is far stronger than quoting the issue.
7. Deliver the match instead of a new issue. Include the issue number and state. Include the mechanism with `path:line` citations verified in the current checkout. Include the fix pull request and its merge state. Include evidence from the user's own run tying the incident to that mechanism. Then name the useful action, for example nudging the pull request, instead of filing.
8. Keep unexplained residue separate. A user report often bundles two defects. State explicitly, and mark unconfirmed, whatever part of the symptom the duplicate's mechanism does not explain and the source did not confirm. A confirmed diagnosis must not launder an unverified one.
9. Treat advisory blockers as hypotheses. Falsify a proposed root cause against source before adopting or rejecting it. Find the line that consumes the state it claims leaks, and the existing test that pins the contract. Cite that line when refusing the advisory.

## Verify

The duplicate decision names the searched phrasings. On a match, it cites the issue, the mechanism at `path:line` in the current checkout, and the fix pull request's merge state.
