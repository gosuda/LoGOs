---
name: verify-doc-claims-against-tree
description: 'Use when a document states a count, a version, or a proof of execution that the repository can contradict, such as "N skills", a gate''s quoted passing line, or a dated dry-run block. Verifies each claim by execution and repairs the stale ones.'
---

# Verify doc claims against the tree

Documents that quote a number or a run result drift silently, because no linter reads prose. Fix
each claim by executing the thing that produces it, never by editing the number to match a guess.

## Environment trap: `cd` in a bash command body fails silently

On this workstation the bash tool has no `cd`. A command body starting with `cd <path>` prints
`error: command not found: __zsh_like_cd`, then runs the rest in the default directory anyway.
Every measurement in that call describes the wrong tree, and the output looks perfectly normal.

This cost a real near-miss: measuring a worktree from the parent checkout reported retired plugin
directories as present and gave a wrong file count, which nearly triggered a false investigation.

Always pass the working directory as the tool's `cwd` parameter. Never `cd` inside the body. When
a result contradicts something you verified earlier, suspect the directory before the repository.

## Procedure

1. Enumerate every claim a document makes that the repository can falsify: counts, version pins,
   quoted gate output, and dated run records. Grep the literal, not the prose around it.
2. Produce the authoritative value by running the producer. For a count, prefer the gate that
   prints it, then cross-check a second way:
   `git ls-files 'plugins/*/skills/*/SKILL.md' | wc -l` against `find ... | wc -l` against
   `ls -d ...`. Three agreeing methods is the ground truth.
3. Re-execute any proof block rather than hand-editing its numbers. A dated proof of the current
   tree is worth more than a dated proof of a tree that no longer exists.
4. Fix the literals, re-run the full gate set, and confirm the gate's printed value now matches
   the prose that quotes it.

## Trap: colliding numbers

Check what a number counts before assuming two occurrences are the same fact. In one audit the
tree held 605 skills, and the publish dry-run emitted 605 license warnings plus 3 repository
advisories for 608 warnings total, while six stale docs claimed "608 skills". The stale count and
the live warning total were equal by coincidence. Anyone reconciling them by eye concludes the
docs are right. State in the commit message which number is which.

## Trap: existence guards that cannot fail

`test -d "$(dirname "$(git ls-files "path/$s/FILE.md")")"` passes for a deleted target:
`git ls-files` prints nothing, `dirname ""` yields `.`, and `test -d .` succeeds. The check
reports success whether or not the thing exists.

Assert on the path itself: `test -n "$(git ls-files "path/$s/FILE.md")"`.

Prove any existence guard by running it against a known-deleted target and confirming it returns
nonzero. A guard that never fails is worse than no guard, because it is trusted.

## Trap: dating a whole proof file for a partial re-run

Re-running one lane and then dating the entire document that day asserts runs that never happened.
Scope the date to the section that was re-executed and leave every other lane on the date it
recorded. A section holding a command with no prompt, no output, and no exit code is a command
shape, not a run: label it as such, and make the file-scope sentence admit it.

## Failure and recovery

- A claim's producer cannot be run: mark the claim unverified and say which command was tried.
  Never repair a number from recall.
- Two methods disagree on a count: stop and find why before editing anything. The disagreement is
  the finding.
- A gate quotes a value it also computes: fix the prose, then re-run the gate and read its output
  rather than assuming the edit satisfied it.

## Output

The repaired documents, the executed value behind each fix, and a commit message naming which
number each figure counts.
