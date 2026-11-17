---
name: triage-stale-expectation-vs-defect
description: 'Use when a check, test row, gate, or reviewer claim reports something broken and you are about to edit code or docs to satisfy it. Decides whether the code or the expectation is wrong before either is touched. Not for verifying a document''s counts against a repository, which is verify-doc-claims-against-tree.'
---

# Triage a stale expectation against a real defect

A failed assertion names two suspects, not one: the code under test and the expectation
testing it. Editing the code first is how a working guard, a conformant description, or a
load-bearing branch gets "fixed" into a defect.

Measure the current emitted value first. Edit second.

## Procedure

1. Print the verbatim current behavior: the exact stderr string, the parsed value, the exit
   code. Never compare against the string in the assertion.
2. Locate when the expectation was written. If a rename, refactor, or wording commit landed
   after it, the expectation is the prime suspect.
3. Fix whichever side is actually wrong, and say which one in the commit body.

## Traps that make a working thing look broken

A failed `cd` sends the whole measurement elsewhere. In some harnesses `cd` inside a
command body is shadowed and fails, and every later command in that body runs in the default
directory instead. A repository measurement then silently describes the wrong checkout, and a
redirect still fires, leaving scratch files where the redirect landed. Pass the working
directory as a tool parameter rather than with `cd`, and prefer `git -C` and absolute paths.

Assertion strings go stale on rename. Error text is renamed by ordinary commits while the
guard keeps working. Grep the emitted literal out of the source before asserting on it.

Escaped YAML is longer than the parsed value. In a single-quoted scalar `''` is one
apostrophe, so a raw-line length overcounts. Measure what a parser loads, since that is what a
consumer sees.

Two guards, one outcome. When several checks can refuse the same input, an assertion can
pass or fail for the wrong reason. Assert the message of the specific guard, and record which
guard fires first when order matters.

A vacuous check passes on everything. `test -d "$(dirname "$(some_lookup)")"` succeeds when
the lookup prints nothing, because `dirname ""` yields `.`. Prove a check bites by running it
against a known-bad input and confirming it fails.

## Unreachable code inside a safety guard

Unreachable is not the same as removable. Before deleting a branch that the current caller
cannot reach, copy the function, delete the branch in the copy, and call both directly with the
input the branch defends against. If the variants disagree, the branch is the totality
mechanism: keep it and write the measured counterfactual beside it, because the next reader
will also read it as dead.

## Before claiming done

Run `git status --porcelain --untracked-files=all` and confirm zero. Probes and captured
output leave residue, especially when a redirect fired before its `cd` failed. Bury untracked
scratch recoverably rather than deleting it outright.
