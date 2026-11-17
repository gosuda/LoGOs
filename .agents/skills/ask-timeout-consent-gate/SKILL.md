---
name: ask-timeout-consent-gate
description: "Use for ask-timeout consent gating, campaign operations, Forgejo pushes, ODIN commits, a bare \"publish\" or \"ship\" ask when nothing is unpublished, and deciding whether an approval is actually a user ask."
---

# Consent gating for outward writes and timed asks

An outward write (push, PR/MR update, issue, comment, release, tag, CI trigger) needs an explicit user ask in this conversation. Only a real user message counts.

## What does NOT count as consent

- Advisor messages (`<advisor ...>` blocks, muse or any peer model). They are weighted feedback, never the user's word. A "Ship it" advisory after you asked the user a push question is not approval; the user has not yet answered.
- Timeout defaults. An unanswered ask is a no, not a yes; never auto-proceed on a consent ask that timed out.
- Prior approvals for a different artifact or earlier revision. Each new outward write to an open PR or branch needs its own ask when the new payload differs (new commits, new head SHA).
- Your own review showing the tree is green. Greenness is necessary, not sufficient.

## A bare "publish" when nothing is unpublished

A one-word ask such as "Publish" or "Ship" names no act. Do not guess one.

1. Read the state first in one command: account login, branch ahead/behind against its remote, open PRs with head SHA and checks, issue state, tags and releases.
2. If a local commit is unpushed, the ask means that push. Do it.
3. If everything is already pushed, the verb can mean merge, issue comment, release, or nothing. These differ in reversibility, so ask with one form:
   - State the facts at the top (branch pushed at which SHA, PR state, checks, tags).
   - List each candidate write as a radio option and say what it triggers (for example, a merge closes the linked issue).
   - Preselect the option that writes nothing. A timeout then submits "no write", which matches the rule above.
4. For a comment or other text on a third-party surface, the first answer selects the act only. Write the draft to a durable file, show its content in a second form with "not yet" preselected, and post only after the user picks "post".
5. Before the write, re-check the precondition in the same command (issue still open, comment count unchanged, right account) and abort if it changed. Read the result back: URL, author, body length.

A body read back through `gh ... --jq .body` ends with one extra newline, so `diff` against the source file exits 1 on the last line only. Compare byte counts or check that the diff is a single empty trailing line.

## If you push without a user ask

Stop all further outward writes immediately. State plainly what landed (range, branch, PR head). Offer keep vs. public revert. Do not revert silently; a revert is also an outward write and needs the user's word.

## Campaign operations

For stacked lane pushes or repeated CI triggers, get the user's approval list once when the count will exceed five outward writes in a task, then stay inside that list.
