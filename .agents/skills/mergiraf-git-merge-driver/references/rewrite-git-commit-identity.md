---
name: rewrite-git-commit-identity
description: 'Use when commits on pull request branches carry the wrong author or committer identity, such as a bot author or a stale user.name, and trees, messages, and dates must be preserved.'
---

# Rewrite commit identity across pull request branches

Commits carry the wrong author or committer, such as a bot identity, a stale `user.name`, or mixed identities, and must become one identity. Trees, messages, and dates stay untouched.

## Rules

- `git rebase --exec 'git commit --amend --no-edit --reset-author'` resets the author date to now, and the variant without `--no-edit` does the same, so it cannot preserve dates.
- `git filter-branch` is deprecated, slow, and needs a checkout.
- `git-filter-repo` is often not installed and refuses a remote without `--force`.
- `git commit-tree` replay is pure plumbing with no checkout, so it is the mechanism.

## Procedure

1. Scope the range:
   ```bash
   BASE=$(git merge-base origin/main <tip>)
   ```

   Rewrite `BASE..tip` only, which is `merge-base(origin/main, tip)..tip`, never anything reachable from `main`.
2. Replay. Walk `git log --reverse --topo-order`, capture `%H %T %P %aI %cI %B`, and remap parents through a map of old SHA to new SHA:
   ```js
   const NAME = "someone", MAIL = "id+someone@users.noreply.github.com";
   const SEP = "\u0001";

   async function rewriteIdentity(repo, tip, base) {
     const fmt = ["%H","%T","%P","%aI","%cI","%B"].join(SEP);
     const raw = await Bun.$`git -C ${repo} log --reverse --topo-order --format=${fmt+"\u0002"} ${base}..${tip}`.text();
     const recs = raw.split("\u0002").map(s => s.replace(/^\n/,"")).filter(s => s.trim()).map(s => {
       const [h,t,p,ai,ci,...rest] = s.split(SEP);
       return { h, t, p: p.trim() ? p.trim().split(/\s+/) : [], ai, ci, msg: rest.join(SEP) };
     });
     const map = new Map();
     for (const c of recs) {
       const args = ["commit-tree", c.t];
       for (const p of c.p) args.push("-p", map.get(p) ?? p);   // preserves merge commits
       const proc = Bun.spawn(["git","-C",repo,...args], {
         stdin: new TextEncoder().encode(c.msg),   // %B verbatim — never re-wrap or -m it
         stdout: "pipe", stderr: "pipe",
         env: { ...process.env,
           GIT_AUTHOR_NAME: NAME, GIT_AUTHOR_EMAIL: MAIL, GIT_AUTHOR_DATE: c.ai,
           GIT_COMMITTER_NAME: NAME, GIT_COMMITTER_EMAIL: MAIL, GIT_COMMITTER_DATE: c.ci } });
       const out = (await new Response(proc.stdout).text()).trim();
       if (await proc.exited !== 0 || !out) throw new Error(`commit-tree failed for ${c.h}`);
       map.set(c.h, out);
     }
     return { tip: map.get(recs.at(-1).h), count: recs.length, map };
   }
   ```

   Set all six env vars, because setting only the author leaves the committer wrong. The `%B` message passes verbatim and is never re-wrapped or rebuilt with `-m`.
3. Verify before pushing:
   ```bash
   git diff --stat <oldTip> <newTip>          # MUST be empty: trees identical
   [ "$(git log --format=%B $BASE..$oldTip)" = "$(git log --format=%B $BASE..$newTip)" ]
   git log --format='%an <%ae>@@@%cn <%ce>' $BASE..$newTip
   ```

   The tree diff must be empty, the message logs must be identical, and the identity list must hold no foreign identity. Abort when any check fails, and re-derive rather than fix up.
4. Audit both author and committer on the full `name <email>` string. Auditing `%ae` alone misses commits where the email is right but the name is wrong. It also misses a bot as the committer of a human-authored commit.
5. Push with an explicit lease:
   ```bash
   git push origin <newTip>:refs/heads/<branch> \
     --force-with-lease=refs/heads/<branch>:<oldRemoteSha>
   ```

   Never plain `--force`. Write the per-branch table `PR | branch | OLD | NEW | revert command` to a file before pushing.
6. Run the final audit. After all pushes, re-fetch and assert across every branch: the total commits audited, and the count whose author or committer differs from the target. Report both numbers.

## Stacked branches

- `commit-tree` is deterministic: the same tree, message, dates, and parents produce the same SHA.
- Shared ancestors rewrite to the same new SHA, so stacked branches rewrite independently in any order.
- Always rewrite from `merge-base(main, tip)`, or the shared prefix diverges.

## Traps

- A stale `packed-refs` read causes a false lost-rewrite report. `.git/packed-refs` is a compacted snapshot, and a loose ref at `.git/refs/remotes/origin/<branch>` shadows it. After a push, it can report the pre-rewrite SHA until `git gc` repacks. Read in this order:
  ```bash
  grep '<branch>' .git/packed-refs                  # stale snapshot
  cat .git/refs/remotes/origin/<branch>             # loose ref, shadows the above
  git ls-remote origin refs/heads/<branch>          # SOURCE OF TRUTH
  ```

  When a reviewer or advisor cites a contradicting SHA, check which of the three they read. Audit identity from `git ls-remote` or a fresh `git fetch`, never from `packed-refs`.
- `Bun.$` rejects `|` in a format string, and `Bun.spawn` rejects NUL in argv, so `--format=...%x00...` fails too. Use a literal separator such as `@@@` or `\u0001`, or `Bun.spawn(["git", "-C", dir, ...])`.
- Never `.trim()` `git status --porcelain` before splitting. Trim removes the leading space on the first line only, and `line.slice(3)` then drops a character from that path. Use `git status --porcelain -z` and split on NUL.

## Verify

`git diff --stat <oldTip> <newTip>` prints nothing, the message logs are identical, and the re-fetched final audit reports zero commits whose author or committer differs from the target.
