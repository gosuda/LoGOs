---
name: preflight-diff-scoped-review-skill
description: "Use when about to invoke a diff-scoped review skill such as simplify, resolve, or audit-project: preflight for the empty change-set pass-through, the protected-branch fix refusal, and an existing audit queue first. Not for running the review itself."
---

# Preflight a diff-scoped review skill

Diff-scoped skills (`simplify`, `resolve`, `audit-project`) derive their entire universe from a change-set. Three independent conditions make an invocation waste the turn or destroy prior state.

## Procedure

1. Resolve the base and count the three diff sources before dispatching:

```bash
cd <repo>
BRANCH=$(git rev-parse --abbrev-ref HEAD)
BASE=""
for r in origin/main origin/master main master; do
  BASE=$(git merge-base HEAD "$r" 2>/dev/null) && break
done
[ -z "$BASE" ] && BASE=$(git rev-parse '@{upstream}' 2>/dev/null)

S1=$(git --no-pager diff --name-only "$BASE" | wc -l)
S2=$(git --no-pager diff --name-only --cached | wc -l)
S3=$(git ls-files --others --exclude-standard | wc -l)

echo "branch=$BRANCH base=$BASE union=$((S1+S2+S3)) (s1=$S1 s2=$S2 s3=$S3)"
case "$BRANCH" in main|master|release/*) echo "PROTECTED: fix phase will refuse";; esac
ls -la .outline/audit/queue.json 2>/dev/null && echo "EXISTING QUEUE: preserve before writing"
```

   Source 1 omits `..HEAD` on purpose, so unstaged edits to tracked files count. Source 3 catches brand-new files that `git diff` cannot see.
2. Treat an empty union as a blocker and do not invoke. Report the union with the three counts and the resolved base, offer the two override forms (`against <ref>`, `scope <path>`), and stop. An empty change-set makes the skill contract mandate pass-through, so zero agents launch.
3. Treat a protected branch (`main`, `master`, `release/*`) as a blocker. Pair any invocation with `git switch -c <topic>`, a worktree, or an existing unprotected branch at the same commit, or the fix phase refuses and the findings stay unfixable. Commit on that branch, then fast-forward the protected branch only if the user asked for it.
4. Preserve an existing `.outline/audit/queue.json` before the new run writes one. `.outline/` is usually gitignored, so a `write` to the queue path destroys the prior campaign's ledger (fix attempts, decisions, commit map) with no VCS or snapshot recovery. Rename it first, for example `mv .outline/audit/queue.json .outline/audit/queue.campaign<N>.json`, and verify the renamed file exists before any write to the queue path. Treat this as data at rest: never discard it on silence.
5. Invoke the skill normally only when the union is positive, the branch is unprotected, and any prior queue is preserved.

## Traps

- Do not manufacture scope for an empty union. Picking a base that yields a large diff (`against <first-commit>`) converts an unspecified request into an unbounded audit with a different cost profile. `against` and `scope` are user inputs, so surface the blocker and let the user choose: the orchestration contract says `do not silently audit the whole repo`.
- Do not re-run the preflight to be sure. If a prior invocation resolved an empty union and `git status --porcelain` is still empty, the second resolution returns the same answer. Re-running it and re-reporting the pass-through is a wasted turn: report the blocker once, with the counts, and stop.
- Prior review reports (`.outline/**/*review*report*.md`) are not a change-set. They are scoped to the commit range they audited and go stale as HEAD advances. Mining one mid-invocation converts a scoped request into an audit. If a report looks relevant, verify each claim against current HEAD and raise it as a separate proposal, never as grill-loop output.
- If a prior queue was already overwritten, do not fabricate it. Rebuild a clearly marked `reconstructed: true` file from what survives (`.outline/audit/raw/*.json`, `.outline/audit/iterations/*.json`, the closing report) and list the lost top-level fields explicitly.
- A large change-set dominated by generated or vendored files (`parser.c`, `grammar.json`, `node-types.json`, test corpora) can be cut to the authored surface, but name the cut and the evidence that already covers the generated files.

## Verify

The preflight printed the branch, the base, the union count, and the queue check. All three blockers have an answer, no skill ran against an empty union or a protected branch, and any prior queue exists under a preserved name before the new queue is written.
