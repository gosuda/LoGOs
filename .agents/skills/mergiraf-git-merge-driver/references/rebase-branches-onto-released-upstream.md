---
name: rebase-branches-onto-released-upstream
description: 'Use when rebasing PR branches onto an upstream that cut a release, so a new CHANGELOG version header silently nests pending bullets under the released section: detect it on every touched branch, repair from the upstream canonical block, and land the fix on the base only. Not for restoring WIP stashed before that rebase. Use restore-parked-wip-after-rebase.'
---

# Rebase PR branches onto an upstream that cut a release

Keep-a-Changelog files place the new release section immediately after `## [Unreleased]`, the same anchor where the rebased branch parked its bullets. Git rebases both cleanly and silently nests those entries under the released header, leaving `[Unreleased]` empty:

```
## [Unreleased]

## [<new-version>] - <date>
### Changed
- upstream bullet
### Breaking Changes         <- YOUR bullets, now inside a released section
- ...
```

Nothing catches this: no conflict, no type error, no failing test. Released sections are immutable by convention in most repos, so this is a real defect, and reviewers read the PR as editing a shipped release. It hits every branch that touched that changelog, so in a stacked or multi-PR campaign expect it on many branches at once.

## Procedure

1. After every rebase, for each branch that touches a changelog upstream also touched, detect the nesting:
   ```python
   lines = open(CHANGELOG).read().splitlines()
   iu  = next(i for i,l in enumerate(lines) if l.startswith("## [Unreleased]"))
   inew= next(i for i,l in enumerate(lines) if l.startswith("## [<new-version>]"))
   iold= next(i for i,l in enumerate(lines) if l.startswith("## [<prev-version>]"))
   unreleased = [l for l in lines[iu+1:inew] if l.strip()]      # expect NON-empty
   inside     = [l for l in lines[inew+1:iold] if l.startswith("### ")]  # expect upstream's only
   ```
   An empty `unreleased` while `inside` holds more than upstream's own sections is the hit.
2. Reconstruct from upstream's canonical block and never hand-edit the merged region. Take upstream's release block verbatim as the source of truth: `git show upstream/main:<changelog>`, then slice `## [<new-version>]` through `## [<prev-version>]`, and collect its bullets into a set.
3. Parse the file's `[Unreleased]` region and the new-release region into `{section-header: [bullets]}`. Any bullet in the new-release region that is not in upstream's bullet set belongs to the branch.
4. Re-emit `## [Unreleased]` plus the merged sections in canonical order: Breaking Changes, Added, Changed, Fixed, Removed. Merge bullets under a shared header rather than duplicating the header. Then write upstream's release block verbatim and the rest of the file unchanged. Collapse any runs of three or more blank lines the reconstruction introduced.
5. Verify and do not skip it:
   - The new-release region must be byte-identical to upstream's, ignoring blank lines.
   - `[Unreleased]` must be non-empty on every branch that had entries.
   - For a stacked chain, check the tips with `git show <tip>:<path>`, not the worktree, because a rebased descendant carries its ancestor's snapshot.
   - Section-header counts for `[Unreleased]`, the new release, and the previous release should each be exactly 1. Duplicates mean the merge doubled a header.
6. Land the fix by amending the branch tip that owns those bullets rather than adding a fix-changelog commit. The PR diff is what reviewers see.
7. For a stacked chain, fix the base only, then re-cascade with `git rebase --onto <new-base-tip> <old-base-tip> <branch>` so descendants inherit it. Editing each descendant's copy directly guarantees a conflict on the next cascade, so revert those local edits first. That revert is safe only when the worktree holds no other uncommitted work.
8. Check what the upstream release fixed before assuming baseline failures still stand. A release often fixes a test previously classified as a pre-existing failure, so say so in the PR rather than carrying a stale known-broken note.

## Rules

- Never hand-edit the merged release region. Reconstruct it from `git show upstream/main:<changelog>`.
- Never verify from the worktree file when checking a stacked chain. Read the tips with `git show <tip>:<path>`.

## Verify

Every rebased branch that touched the changelog shows a non-empty `[Unreleased]` section and each section-header count is exactly 1. The new-release region is byte-identical to upstream's block ignoring blank lines.
