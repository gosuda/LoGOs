---
name: adjudicate-bot-autofix-pr
description: 'Use when a review bot opens or merges a simplify or autofix PR that reverts fixes its own review demanded: judge per file, prove behavior-neutrality, re-prove the fixes on merged code, and restore the reverts. Not for adjudicating a single contested finding or recording one declined finding: use `adjudicate-contested-review-finding`.'
---

# Adjudicate a bot autofix or simplify PR

A bot flags issues, fixes land, then the same bot opens a "simplify"/"autofix" PR that reverts those fixes alongside real improvements.

## Procedure

1. Recognize the trigger. Any bot PR titled `simplify`, `refactor`, `autofix`, or `finishing touches` qualifies. A PR merged while work was in flight so the default branch moved also qualifies. So does a wholesale accept-or-reject decision on a bot-authored PR.
2. Establish what the bot actually asked for before reading its diff. Fetch the original findings:

```bash
gh api graphql -f owner=O -f name=R -F pr=N -f query='query($owner:String!,$name:String!,$pr:Int!){repository(owner:$owner,name:$name){pullRequest(number:$pr){reviews(last:20){nodes{author{login} state submittedAt body}}}}}' --jq '.data.repository.pullRequest.reviews.nodes[]|"[\(.author.login)] \(.state) \(.submittedAt)\n\(.body)"'
```

   Quiet-mode findings live in the review body, not inline threads, so check top-level comments too. A deep review may silently fail with "Action not completed. Review rate limited".
3. Judge per file, not per PR:

| Hunk kind | Default verdict |
|---|---|
| src dedup, helper extraction, branch collapse | take after proof (step 5) |
| test rewrite on files the fixes touched | suspect: diff against the fix |
| re-introduced global mock, deleted seam or regression test, `if (!x) return;` guard | reject: reverts landed fixes |

   Tools are good at `src/` dedup and bad at test shape, because tests encode why. Diff test changes against the known-good commit and never trust the bot's summary:

```bash
git --no-pager show origin/main:test/foo.test.ts | grep -nE 'mock\.module|if \(!handler\) return|<seam-you-added>'
```

   Cross-check the bot's findings: if a line it demanded removed is back, quote both timestamps.
4. Apply only approved files, never the whole tree:

```bash
git fetch origin <bot-branch>
git checkout FETCH_HEAD -- src/a.ts src/b.ts   # never the whole tree
grep -rn "mock.module" test/ || echo clean     # confirm rejected hunks absent
```

5. Prove a refactor is behavior-neutral, because green tests do not prove it. Dump the function's observable behavior on the old and new code and diff:

```bash
cat > /tmp/dump.ts <<'EOF'
import { theFn } from "/abs/path/src/mod.js";   // absolute: /tmp scripts can't resolve ./src
const inputs = [ /* wide corpus: every branch + fallback + empty */ ];
for (const i of inputs) console.log(`${JSON.stringify(i)} => ${JSON.stringify(theFn(i))}`);
EOF
<runner> /tmp/dump.ts > /tmp/new.txt
git stash push src/a.ts src/b.ts
<runner> /tmp/dump.ts > /tmp/old.txt
git stash pop
diff /tmp/old.txt /tmp/new.txt && echo IDENTICAL
```

   The corpus covers every branch plus the fallback plus an empty input, and dumps all observable fields. An empty diff across a wide corpus beats a green suite. Use absolute paths: a script in `/tmp` cannot resolve `./src/...`.
6. Re-prove the fixes against the new code. Mutation proofs from before the refactor do not carry over:

```bash
cp src/index.ts /tmp/i.bak
sed -i 's|^  register(|  if (1) return;\n  register(|' src/index.ts
<test-runner> ./test/x.test.ts 2>&1 | grep -cE '^\(fail\)'   # must be > 0
cp /tmp/i.bak src/index.ts
```

   One mutation per fix: break the registration, drop the seam, sweep temp dirs, re-count. No failing mutation means the fix is not defended. Assert the shape of the failure: "exactly the seam test fails" is real, while "6 of 8 fail" proves a registration guard is load-bearing.
7. If the bot PR already merged to the default branch, do not push the pre-merge branch: the bot may have landed the same refactor. Check ancestry and file identity, then branch off the default branch and restore only what was reverted:

```bash
git fetch origin
git merge-base --is-ancestor <your-sha> origin/main && echo in-main || echo not-in-main
for f in src/a.ts; do git diff --quiet origin/main:$f <your-sha>:$f && echo "$f identical"; done
git checkout -b fix/restore-x origin/main
git checkout <your-good-sha> -- test/the-file.test.ts
```

8. Report the loop, not just the fix. Name the self-contradiction with timestamps and a before/after table, and recommend disabling autofix or removing the bot from auto-merge, or the loop recurs. A repo with no CI workflow lets this land unchallenged even when test and typecheck scripts exist: name it.

## Traps

- Partial acceptance is the worst outcome: the bot keeps the seam but rewrites its test, leaving it untested. Grep that the test still references the seam.
- A shared-module mock (`mock.module("node:os", ...)`) left unrestored in one file poisons the mock registry until an unrelated test changes file ordering.
- `gh pr view --json headRefOid` on a merged PR may show a SHA that was never written (the bot's merge), so re-read the default branch.
- Do not trust the bot's summary over its diff.
- Do not reject the whole PR for a bad test half: that throws away real dedup and the bot re-opens it.
- Do not re-verify a whole-branch refactor with only the suite.
- Do not rebase a stale branch instead of branching off the merged base: that duplicates the refactor on the base.

## Verify

The report table shows every hunk with its verdict and proof. The behavior dump is byte-identical for taken refactors. Every restored fix has a failing mutation against the merged code, and the loop recommendation names the disabled autofix.
