---
name: stage-doc-truth-across-stacked-prs
description: 'Use when splitting one feature across a stacked pull request pair so documentation and doc comments state only what is true at their own commit. Not for building or publishing the stacked branches themselves. Use publish-stacked-worktree-prs.'
---

# Keep doc truth per commit in a stacked pull request pair

A feature can be split so the base pull request parses and stores a field, and the stacked pull request enforces it. Every doc line and doc comment must then be true at its own commit. Writing the final behavior in the base is the advertised-but-unimplemented defect: a reader takes the base at its word, sets the flag, and gets nothing. Reviewers flag this defect frequently.

## Detect before pushing

1. For each field the base introduces, grep for consumers on the base branch alone:
   ```bash
   git -C <base-worktree> grep -n "<fieldName>" -- src | grep -v "test/"
   ```
2. Read the hits. When the only hits are the type declaration, the loader or parser, and tests, the field has no dispatch, registration, or render path reading it. Any doc phrased as active behavior is false at that commit.

## The two-sided fix

- Base pull request wording states the mechanical truth and names where enforcement arrives:
  ```text
  parsed and stored, not yet enforced: no registration or dispatch path reads it at this
  commit, so a skill setting it is still addressable as /skill:<name>
  ```
- Stacked pull request wording restores the active contract in its own commit, because there the sentence is true:
  ```text
  when false the skill is not registered, completed, or dispatched as /skill:<name>
  ```
- Do not solve this by deleting the field from the base: the loader needs it. Deleting then re-adding churns the same lines twice for no gain.
- Do not solve it by dropping the doc either: a field with no doc is worse than a qualified one.

## Procedure

1. Commit the qualification on the base and push. A new commit on top needs no force.
2. Rebase the stacked branch onto the new base tip:
   ```bash
   git -C <stacked-worktree> rebase --onto <new-base-tip> <old-base-tip> <stacked-branch>
   ```
3. Expect a conflict on exactly those doc lines and take the stacked side. This is the deliberate exception to base-wins, because the stacked commit is the one that makes the wording true. Inspect the block, take theirs, continue.
4. Re-read files the base changed that the stacked branch never touched. They merge cleanly and silently carry the base's qualification forward, where it is now false:
   ```bash
   git -C <stacked-worktree> diff --no-ext-diff --stat <new-base-tip>..HEAD
   ```

   A file missing from that list but carrying base-qualified wording needs the active wording restored.
5. Fold the restoration into the commit that earns it, not the tip:
   ```bash
   git commit --fixup=<feature-sha>
   GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <new-base-tip>
   ```
6. Verify at the commit, never the worktree:
   ```bash
   git show <feature-sha>:<path> | sed -n '<range>p'
   ```

## Reply wording that lands

- State the split as deliberate and name the commit that closes each half.
- When a finding is correct about the base in isolation but the behavior belongs to the stacked pull request, concede the observation. Name the boundary, and point at the enforcing commit.
- Do not argue the finding away. The base genuinely owed the reader an honest doc, and that part is a real fix.

## Verify

For each base-qualified line, `git show <feature-sha>:<path>` shows the qualified wording at the base commit and the active wording at the stacked commit.
