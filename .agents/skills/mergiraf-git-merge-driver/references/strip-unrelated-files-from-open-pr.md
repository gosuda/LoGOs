---
name: strip-unrelated-files-from-open-pr
description: 'Use when a reviewer asks to drop unrelated files (benches, instrumentation, scratch tooling) from an open PR whose branch co-mingles them with the real change: rewrite the branch so the files never appear in the range, rather than adding a revert commit.'
---

## When this applies

A reviewer says "drop the unrelated edits and I'll approve". The unrelated files sit
*inside* a commit that also carries the wanted change, so `git revert` is wrong: it
leaves the files in history and adds a second commit that reviewers must read.

Rebuild the branch so the range never contains them.

## Procedure

1. Find where the files actually live. The PR head is the *remote* ref, which may be
   ahead of your local branch (typically a `Merge branch 'master'` commit).

   ```
   git fetch upstream && git fetch origin
   git log --oneline --stat upstream/master..origin/<head-branch>
   ```

   Note the remote tip SHA: it becomes the force-with-lease value.

2. Confirm the unrelated payload is separable. Read the diff of the manifest/config
   hunks (`Cargo.toml`, `package.json`, `BUILD`) before touching anything. If the wanted
   change and the payload share a hunk, the split is manual.

3. Rebuild on current upstream, which also drops the merge commit:

   ```
   git branch backup/<name>-pre-strip origin/<head-branch>   # cheap insurance
   git checkout -B <head-branch> upstream/master
   git cherry-pick <commit-a> <commit-b>
   ```

4. Strip the payload from the offending commit, then amend:

   ```
   git rm -r --quiet <payload-dir>
   git checkout upstream/master -- <manifest>
   git commit --amend --no-edit
   ```

5. Verify the final range, not the working tree:

   ```
   git diff --stat upstream/master...HEAD
   ```

   This is the single check that matters: it is what GitHub will show.

## Traps

- `git rm -r <dir>` eats pre-existing files. A directory that gains new files usually
  already held upstream ones (`tonic/benches/decode.rs`). After the `rm`, read
  `git diff --cached --stat HEAD`; any deletion you did not intend gets
  `git checkout upstream/master -- <path>` before the amend.
- Commit messages carry the payload too. The message often explains the dependency the
  reviewer objected to ("Include the unary instrument dependency from #2852"). Read
  `git log --format='%B' upstream/master..HEAD` and amend with `--file=-` and a heredoc.
- The PR body advertises it too. `gh pr edit <N> --repo <owner/repo> --body-file <f>`.
  Write the body to a file: backticks inside a `--body` string run as command substitution.
- Lease against the fetched remote tip, not a bare flag, and never follow tags:
  `git push --no-follow-tags --force-with-lease=<branch>:<old-remote-sha> origin <branch>`.
- `git checkout -B <b> upstream/master` repoints tracking at upstream. Restore it with
  `git branch --set-upstream-to=origin/<branch>` before pushing, or a later bare `git push`
  aims at the wrong remote.

## Gates before pushing

Removing a dev-dependency can break targets you did not touch; check the whole package,
all targets:

```
cargo check -p <pkg> --all-targets --all-features
cargo test -p <pkg> --lib <module>
cargo clippy -p <pkg> --all-targets --all-features
cargo fmt --all -- --check
```

Then confirm what GitHub reports, since that is the artifact under review:

```
gh pr view <N> --repo <owner/repo> --json headRefOid,files,commits
```

## Boundary

Rewriting a PR branch is authorized by the request to change that PR. Posting a reply to
the reviewer is not. The PR author speaks in their own voice. Report the result and offer
a draft.
