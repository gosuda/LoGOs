---
name: merge-stale-branch-past-deleted-subsystems
description: 'Use when merging a long-lived branch or PR whose base deleted whole crates, modules, or subsystems after the branch was cut, producing many modify/delete conflicts: classify by stage, enumerate fallout with the compiler, and prove gates pre-existing. Not for a rebase whose base moved only by normal commits: use differential-workspace-check-after-rebase for the compile regression proof.'
---

# Merge a stale branch past deleted subsystems

A branch is DIRTY against its base because the base deleted code the branch extended. The deletions almost always win and the branch's own feature is what gets preserved. The work is proving which is which, then catching the fallout that conflict markers never show.

## Procedure

1. Read the base's intent before touching a hunk, because conflicts are unreadable until the reason for the base deletion is known:
   ```bash
   git log --oneline --no-merges <merge-base>..origin/main
   git log -1 --format='%s%n%n%b' <removal-commit>      # read the rationale
   ```
   Removal commits state their reason, such as `no in-tree consumer` or `scaffolding`, and that rationale decides every modify/delete hunk in one stroke.
2. Find what the base kept and where it moved:
   ```bash
   git grep -n 'keptSymbolA\|keptSymbolB' origin/main -- <dir>
   ```
   A removal usually keeps a subset and relocates it, so route the branch's callers to the new home instead of resurrecting the old one.
3. Classify conflicts by stage before editing:
   ```bash
   git ls-files -u | awk '{print $4, $3}' | sort -u \
     | awk '{a[$1]=a[$1]" "$2} END{for(f in a) print a[f]"\t"f}' | sort -k2
   ```
   Stages `1 2` with no stage 3 mean deleted on the base. Stages `1 2 3` mean real content conflict. Count hunks with `grep -c '^<<<<<<<'` to size the job.
4. Look at what the branch did to a deleted file before accepting the deletion. `git diff <merge-base> HEAD --stat -- <deleted-file>` showing large additions means the branch built on it, a genuine intent conflict to record as a dropped trade-off, not a formality.
5. Enumerate fallout that lives outside the conflict set. Files that auto-merged cleanly still reference the deleted crates, because only both-sides-edited files conflict:
   ```bash
   grep -rn 'deleted_crate_a\|deleted_crate_b' --include='*.rs' --include='*.toml' crates/ bin/
   ```
6. Let the compiler finish the enumeration, because it is more reliable than grep:
   ```bash
   cargo check --workspace --all-targets <same features as CI>
   ```
   Expect dead struct fields whose producer the base removed, helper functions whose only caller was deleted code, and array-length constants that shrank. Expect doc comments and tests asserting counts of a surface that shrank, and duplicated functions where each side kept its own copy.
7. Watch for a frozen constant the branch deliberately bumped, the highest-value catch. The base adds a test pinning a literal while the branch changes that literal deliberately, such as an on-disk format bump or schema version. Taking either side blindly is wrong. Keep the base's guard pinned to the branch's new value, and document why only a real format change may move it. Check the merged constant, not the test:
   ```bash
   grep -n 'const .*CODEC\|const .*VERSION' <file>
   ```
   If a companion test asserts a field the branch moved or removed, that test must go, and the compiler says so with `no field X on type Y`.
8. Prove a failing gate is pre-existing instead of assuming it. Run the identical command against the unmerged branch head in a throwaway worktree:
   ```bash
   git worktree add --detach /tmp/probe <pr-head-sha>
   cd /tmp/probe && <exact CI command>
   git worktree remove --force /tmp/probe
   ```
   An identical failure set means pre-existing, so fix only what the integration introduced and report it. Corroborate by diffing the inputs that decide the outcome: `git diff <pr-head> -- <file> <manifest>` shows IDENTICAL versus CHANGED by merge. A branch's CI-is-green claim is not evidence, so verify.
9. Do not half-fix a behavior the branch orphaned. When the base wired something the branch's re-architecture removed the source for, a partial fix can be worse than none. An example is seeding a counter once at startup that then goes silently stale instead of an honest unknown. Keep the branch's design, and put the disclosure where it will be found: the commit body and a `FIXME` at the callsite. A commit body alone gets buried.
10. Finish without `git merge --abort`. Stage, run the repo's real gates (`fmt`, `clippy` with the project's exact feature flags, full test suite). Commit with a body that names what was dropped, what was carried across from the base, and any behavior not preserved. Then verify the result rather than trusting the edit history:
   ```bash
    git diff --name-only --diff-filter=U                  # empty
    git show HEAD:<file> | grep -c '^<<<<<<<'             # 0 per file
    git log -1 --format='%p'                              # both parents
    git merge-base --is-ancestor origin/main HEAD         # base is now an ancestor
   ```
    To confirm an amended message survived, byte-compare it, because a malformed one-liner can fabricate a mismatch:
   ```bash
    git log -1 --format=%B > /tmp/got.txt
    diff /tmp/msg.txt <(head -c $(wc -c < /tmp/msg.txt) /tmp/got.txt)
   ```

## Traps

- Modify/delete hunk read as a formality: the branch may have hundreds of lines building on the deleted file. Check the branch-side diff before accepting.
- Clean auto-merge treated as done: fallout in non-conflicted files only surfaces through grep and the compiler.
- `git merge --abort` used to escape: it discards the classification work. Stage and finish instead.

## Verify

`git diff --name-only --diff-filter=U` is empty, every committed file contains zero conflict markers, `git merge-base --is-ancestor origin/main HEAD` succeeds, and the commit body names what was dropped and carried.
