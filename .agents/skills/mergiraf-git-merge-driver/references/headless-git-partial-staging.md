---
name: headless-git-partial-staging
description: 'Use when staging hunks for atomic commits without a TTY: git add -p from a response file for separable hunks, the save, reduce, stash, restore split for interleaved mechanisms, and the hand-built-patch mode with a snapshot diff and git apply --cached for files carrying another author hunks.'
---

# Stage partial hunks headlessly

Atomic commits need per-mechanism staging, but one file can hold several unrelated mechanisms, such as a frontmatter `description` rewrite and a body addition together. Two constraints shape the recipe. A configured difftastic driver makes `git diff` output unreliable for patch reconstruction. `git add -p` is interactive and needs a TTY, so it is driven from a response file.

## Procedure

1. Branch first, and never commit on protected `main`: `git switch -c <descriptive-branch>`.
2. Write the response file with the `write` tool. The harness blocks `echo` and `cat` output redirection (`>`), while input redirection (`< file`) is allowed. To stage only the first, top-of-file hunk regardless of how many tail hunks exist, answer `y` then several `n`. Extra `n` are harmless once hunks run out:
   ```
   y
   n
   n
   ```
3. Sequence to minimize `add -p`. Whole, non-overlapping files go in with plain `git add <file>`, and only multi-mechanism files need the response file. After the first commit, the remaining unstaged hunks in the multi-mechanism files fall out naturally and stage with whole-file `git add <file>`. So `add -p` is needed for the first commit only:
   ```
   git add path/only-mechanism-A.md
   git add -p path/has-A-and-B.md < /tmp/addp-A.txt   # y,n,n -> top hunk only
   git --no-pager diff --cached --no-ext-diff --stat
   git commit -m "..." -m "..."
   git add path/has-A-and-B.md
   git --no-pager diff --cached --no-ext-diff --stat
   git commit -m "..."
   ```
4. Verify staged content before each commit with `git --no-pager diff --cached --no-ext-diff --stat` or the full diff. The `--stat` line count is a fast check that exactly the intended hunks are staged. `add -p` echoes its prompts to stdout when fed a file, so ignore the echo and trust the `--cached` diff.
5. Exclude unexpected changes. When an unrelated file appears mid-task, never `git add` it. Scope `git add <dir>/` to a directory that excludes it, or name files explicitly.

## Mode: hand-built-patch

For when `add -p` is unavailable or unreliable, or the file carries another author's uncommitted hunks (a dirty lane) that must never be swept into your commit:

1. `git show HEAD:<path> > /tmp/<name>-head`: snapshot the committed version.
2. `diff -u /tmp/<name>-head <path> > /tmp/<name>-full.patch`: plain unified diff of working tree vs HEAD.
3. Split on `@@ ` hunks, keep only yours (identify by the `@@ -<start>` line number), and prepend a hand-built git header:
   ```
   diff --git a/<path> b/<path>
   --- a/<path>
   +++ b/<path>
   ```
4. `git apply --cached /tmp/<name>-mine.patch`: stages only those hunks; the file shows `MM` (staged yours, unstaged theirs).
5. Verify with `git diff --cached --stat <path>` and `git status --short <path>` before committing.

Never commit a dirty-lane file wholesale: `git add <path>` would sweep the other author's uncommitted hunks into your commit.

## Mode: interleaved-hunk

`add -p` cannot split two mechanisms that sit as adjacent added lines in one hunk: its `s` command needs an unchanged line between the changed regions, and back-to-back additions have none. Use this procedure only when each commit must build and pass tests on its own, for separate pull requests or bisectability. When the commits ship together, put them in one commit.

Examples: two new sibling entries in the same object literal, or a changed property immediately followed by a new one:
```ts
"app.message.dequeue": {
    defaultKeys: ["alt+up", "shift+up"],   // mechanism A
},
"app.message.dequeueFollowUp": {           // mechanism B
    defaultKeys: "ctrl+shift+up",
},
```

1. Branch first with `git switch -c work/<slug>`; never build these on a protected branch.
2. Save the full state of every file carrying both mechanisms. The copy is the only record of mechanism B's edits:
   ```bash
   mkdir -p /tmp/save && cp path/to/mixed.ts /tmp/save/mixed.ts
   ```
3. Reduce the working tree to mechanism-A-only: delete every B-only line from the mixed files, including any B-only test, with the editor tool, not `sed`, because the deletions are structural.
4. Park files that are purely mechanism B so they cannot leak into the A commit and so the tree type-checks. A path-scoped stash leaves the mixed files alone:
   ```bash
   git stash push -q -u -m brest path/b-only-1.ts path/b-only-2.ts
   ```
5. Verify A standalone. Stage the mixed files explicitly by path, check `git --no-pager diff --cached --no-ext-diff --stat` before committing A, then run the package type-checker and the affected tests. Commit A only after those checks pass.
6. Restore B and commit it: copy each `/tmp/save` file back over the reduced mixed file, `git stash pop`, then stage everything, check the cached diff before committing, and commit mechanism B on top.
7. Land each commit on its own branch for separate pull requests. Branch each unit off its resolved base: an independent unit branches off the upstream base, a dependent slice stacks on the previous slice's branch instead:
   ```bash
   git branch feat/unit-a <base> && git switch feat/unit-a && git cherry-pick <sha-a>
   ```
8. Expect the flattened cherry-pick to lose things. When B's diff was computed against A's tree, auto-merge can drop a line A introduced that B's code still needs: an import, a helper, or a type; the symptom is `TS2304: Cannot find name 'X'` on the B branch only. After every cherry-pick, run the package check and the affected tests on that branch, and add whatever the flatten dropped as part of that branch's commit. A clean `cherry-pick` exit does not mean a working tree, and B must pass standalone on its base too.

## Traps

- A difftastic diff driver makes plain `git diff` emit non-unified output that `git apply` rejects. The reliable override is `--no-ext-diff` (verified: `git diff --no-ext-diff` produces appliable unified output under `diff.external=difft`); `-c diff.external=''` alone still execs the empty string and fails, so pair it with `--no-ext-diff` or drop it. `git add -p` is immune because it uses git's own hunk engine, not the external driver.
- `git add -p` may merge changes separated by a small unchanged gap into one hunk, which the `y` and `n` sequence can then no longer separate. The stage-top-hunk pattern is reliable because the top-of-file hunk is almost always isolated. For finer splits, respond `s` to split, or reorder commits so the merged-hunk file is fully staged in one commit. Back-to-back adjacent additions defeat `s` entirely; use the interleaved-hunk mode for those.
- The `(N/M)` prompt in the `add -p` echo gives the hunk count when precision is needed.
- Semantics belong to the commit that earns them. When a description, comment, or doc string only becomes true once mechanism B lands, keep the old wording in A and change it in B: A alone carrying the new wording ships a lie in the intermediate state.
- When a pushed branch needs a fix and force-push is not authorized, add a follow-up commit on the same branch and push normally; the pull request then updates. One pull request is one logical change and one commit by default; more commits need the reason stated in the pull request body.

## Verify

Before each commit, `git --no-pager diff --cached --no-ext-diff --stat` lists exactly the intended paths, and each commit builds on its own, in the response-file path and in the interleaved-hunk mode alike.

When the commits land on pushed branches, check each branch tip against the remote:

```bash
for b in <branches>; do
  L=$(git rev-parse "$b")
  R=$(git ls-remote <push-url> "refs/heads/$b" | cut -f1)
  echo "$b local=$L remote=$R"
done
```

Equal full SHAs prove exactly what was built is what landed; a differing remote SHA means an unintended push. Compare full object names: a `git rev-parse --short` prefix against a `cut -c1-10` prefix truncates to different lengths and never matches.
