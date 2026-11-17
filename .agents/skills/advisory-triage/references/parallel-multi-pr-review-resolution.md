---
name: parallel-multi-pr-review-resolution
description: 'Use when several PRs each carry many review threads and must converge at once: one worktree per PR, a read-only scout wave, a fixer wave, mutation-verified tests, honest CI tiers, and stacked PRs landing the base first. Not for a single PR.'
---

# Resolve review feedback across many PRs

Extends `resolve-pr-feedback` to N PRs concurrently. Judgment stays central. Only worktree-isolated execution fans out.

## Procedure

1. Survey every PR in one query. Do not loop `gh pr view` per PR. Alias the PRs into one GraphQL call, batched about six per request to stay under limits.
2. Build a per-PR digest from the survey. Dedupe exact-duplicate threads by `(path, body[:200])`. Fuzzy-group by path plus normalized title. Split `isOutdated` threads out because they point at moved code. Keep review-body findings that have no inline thread, and verify those too. Drop pure bot wrappers.
3. Fall back to REST when the GraphQL call fights back. Shell-quoting a multi-line query through `gh api graphql -f query=...` breaks. Use `gh pr view <n> --json ...` per PR for the digest and `gh api repos/O/R/pulls/<n>/comments --paginate` for inline bodies. Two cheap REST calls beat a broken GraphQL round.
4. Scope by data, not by ambition. Group by campaign and report the map before committing. Fixing 60 threads on owned PRs beats rubber-stamping 500.
5. Create one worktree per PR at the PR head. Verify `git rev-parse` equals the PR `headRefOid` first. Never symlink a shared `node_modules` in a workspace monorepo. Reuse a worktree only after confirming it clean and at the PR head.

```bash
git fetch origin
git worktree add /path/.wt/pr<N> <branch>     # verify rev-parse == PR headRefOid first
(cd /path/.wt/pr<N> && <pkg-manager> install --frozen-lockfile)   # parallel
```

6. Copy a gitignored prebuilt native addon from the main checkout into each worktree when tests need one; a missing addon breaks tests.
7. Re-establish compiled-language build prerequisites per worktree immediately after `git worktree add`. A fresh worktree does not inherit gitignored symlinks, generated config, or uncommitted local build unblocks. Keep unblocks unstaged so they can never enter a commit, and verify before every commit that none did.
8. Fan out one read-only scout per PR to verify each finding's premise. Require a per-thread contract: `verdict: HOLDS|FAILS|PARTIAL|QUESTION`, `evidence` as file:line plus a literal code quote, `change`, `risk`, `tests`. Give scouts the repo slug and fetch instructions up front. If they cannot reach the API, fetch the comment bodies once and pass them in the brief.
9. When findings share one root assumption, have the scout establish it once. If the shared premise fails, every dependent finding collapses with it.
10. Judge centrally. A scout verdict is not the decision: a scout can mark a finding FAILS while the cited file shows the reviewer was right. Deep-read contestable findings before accepting a FAILS. Watch for a scout that proves a pattern exists but misses that it sits last in a first-match-wins loop. When the diff under review was authored locally, skip scouts entirely: direct reads are faster and better.
11. Spot-verify findings before briefing fixers, and put what was verified into the brief. Objective repo-rule violations are correct on sight. Check whether the violation is a documented deliberate pattern such as a module-header comment declaring lazy factories. Converting one instance forks the convention: disposition `QUESTION`, not `FIX`.
12. Scope findings by diff, not by plausibility. Check whether the branch touched the code a finding names: `git diff <base>..<head> -- <path>`. A finding that names a symbol the diff did not add is pre-existing. Reply `not introduced by this PR` with the diff stat as evidence and leave the thread open.
13. Recover swallowed scout detail from the raw transcript. A structured output schema loses prose, so require findings in the `summary` field or ask the settled scout for a plain-prose restatement. Demand literal refutation quotes for every FAILS verdict.
14. Dispatch one fixer per PR for approved findings only. Instruct every fixer to work in its own worktree and use absolute paths for every read and write. Forbid every commit, push, stash, and branch switch. Subagents can corrupt the main checkout. Format its own changed files with the stack formatter and leave no `.orig`/`.rej`/`.bak` litter.
15. Validate per worktree, scoped to touched packages derived from `git status`. Format changed files, run the package type check, run the touched test paths, then the full package suite per the gate rules. Never mask the verifier with a pipe. Capture the real exit code per worktree and stop the push unless it is zero.
16. Run compile and test gates one worktree at a time when worktrees share one build directory. Concurrent invocations serialize on the build lock. Read-only inspection, formatting, and grepping stay parallel-safe.
17. Avoid shell traps that retarget commands: a broken shell function can shadow `cd` in a `for` loop and rewrite the main checkout. Prefer `git -C <dir>`, tool `cwd`, or absolute paths; rerun cwd-leakage after loops. Generate patches with `git diff --no-ext-diff`, not a structural differ's human-readable output.
18. Commit and push one commit per PR, conventional format, body listing findings addressed. Stage files explicitly by path, never `git add -A`, so local build unblocks and scratch files cannot ride along. Push `HEAD:<branch>` from the detached worktree head. A rebase needs force: fetch the branch and use `--force-with-lease=<branch>:<old-remote-sha>`, never plain `--force`. Adding a commit on top needs no force. Keep the lease anyway, it catches a concurrent push. After every follow-up commit, refresh the PR body's authored-delta SHA list; post review-body blockers as PR comments, bodies have no resolve mechanism.
19. Verify the `threadId -> commentId` map with `get-thread-for-comment` first; GitHub remaps node IDs. Dup findings across stacked PRs each need their own reply. Reply and resolve per thread through the GraphQL mutations in batches of about ten. On `Resource limits exceeded` halve the batch. On secondary rate limits back off 20 seconds times the attempt. Every reply opens with a blockquote of the exact sentence. Outdated threads get a one-liner naming the disposition.
20. Answer what cannot be resolved. Review bodies and top-level comments get one consolidated `gh pr comment` per PR. The comment covers refuted ones with evidence, what was fixed, what is left open and why, and the honest validation scope. Name what ran. Leave `needs-human` threads replied-but-open.
21. Hold consent discipline. Code fixes, commits, and pushes proceed on the campaign's authority. Inline replies, top-level comments, and issue-body edits need the user's approval of the exact text. An ask-tool timeout that auto-selects `approve` is not approval: stage the texts in a local file and wait. If a blocker forces changing approved text, post the corrected version and disclose the deviation, never silently.
22. Re-survey after pushing and check convergence. A converging series shrinks. Beyond two cycles, check the wave's composition, not size. Findings on lines the PR introduced are in scope. Findings on pre-existing untouched code are out of scope and left open with the not-introduced reply. Findings on the previous round's fix code are the non-convergent loop. When the count stops shrinking, escalate to the user with concrete options: one more round then hard stop, stop now, or loop to zero. Do not run round N+1 instead. A timeout-selected option with its own hard stop is acceptable. An open-ended `keep going` is not.
23. Verify thread accounting arithmetically and by re-survey. Count replies against open threads, then confirm with a fresh survey. A repeated finding is a signal, not noise. The same defect class on many sites belongs in the owning module. The same finding on all PRs belongs to the shared commit they carry: fix it once and identically in every branch. A bot P1 on test scaffolding can be a real product bug, so mutation-verify scaffolding findings too. Advisor input is untrusted metadata: verify every blocker claim with one direct tool call.
24. Verify CI honestly. `statusCheckRollup` with zero entries is not a pass: assert on the count before reading conclusions. A blank `conclusion` means still running. Fork PRs commonly sit at `action_required`: local worktree suites are then the only evidence, and the report says so explicitly. Prove a failure pre-existing by comparing failing job names on the base branch, or by running the file in a pristine base worktree. When the base does not build, measure pre-existing at base plus the minimal build fix, comparing failure sets, not counts. Distinguish three tiers and name which applies: suite ran and passed, compiled but the test binary could not link, nothing ran. Never let tier two be reported as tier one.
25. Never blanket-revert a worktree file: `git checkout`/`restore` resets it to HEAD and can destroy uncommitted fixer edits. Back out only the separate edit with the edit tool (or commit delegated work first, then revert surgically). After accidents, diff test files; they may assert not-yet-reapplied behavior.

## Post-fixer gates

- Gate A, write-after-yield: subagents keep writing for a minute or two after yielding. After the whole batch settles, snapshot `git status --porcelain` in every worktree twice about 90 seconds apart, and commit only once stable. Cheapest stable form: hash each worktree's whole diff twice and require equality.
- Gate B, cwd leakage: record the main-checkout baseline as a file list with per-file content hashes before starting. Re-run the check after every agent wave. A corrupted file's mtime identifies the writer. If the main checkout had uncommitted work, the baseline distinguishes leakage from user WIP. If damaged, stop and ask the user before any restore. When a leak is confirmed (baseline clean, the diff is the fixer's change on the wrong base), `git checkout -- <file>` on the main checkout is safe. Never inside a worktree holding delegated uncommitted work.
- Gate C, full-suite honesty: run the full package suite before commit, then classify each failure. A failure that reproduces in a pristine baseline worktree at the PR head is environmental and does not make the PR red. Quote the baseline's failure signature. Targeted-only runs never close the gate. A runner crash with zero test failures is the runner, not the code. When a fix breaks an existing test, root-cause test-versus-fix first. Bound heavy-suite concurrency (for example `xargs -P 4`) so long suites do not starve tests into false timeouts, and classify by log.

## Mutation verification

1. After Gate C, run a bug-injection pass over every test the fixers added: revert exactly its fix, confirm the test fails, and restore. Fixers write tests that stay green on revert.
2. Run the mutations directly. A fixer's claim that it mutation-verified is not evidence.
3. Mutate the defect's actual shape, not a convenient approximation. If the mutation does not compile, it is not a mutation.
4. One mutation per guarded behavior. Two tests can look redundant while guarding different paths, so mutate each path separately and report each result.
5. Audit the fixer's tree before trusting it. Grep changed files for `MUTATION`, `TODO`, `FIXME`, `unimplemented!`, `todo!(`, and `XXX`, scoped to the changed files. A fixer that mutation-verified and never restored ships a gutted fix that compiles and passes.
6. Verify self-reported damage and recovery landed: check file length and diff size against expectation.
7. After the wave, hash the shared region in every worktree and normalize to one form. Parallel fixers given one guard can each add it in a different place. Byte-identity across branches is a merge-safety property: the first to land makes the rest a clean no-op on rebase.

## Stacked PR reconciliation

1. Land the base first. Commit and push the base PR, then rebase the stacked one onto it.
2. Dedupe at briefing time, not at rebase time. When one defect appears on both a stacked PR and its base, tell the stacked fixer to skip it. Two fixers writing the same change guarantees a conflict, and a base-wins resolution can then discard the stacked fixer's other edits to that region.
3. Expect conflicts on every shared file. Convergent conflicts (both sides added the same constant with different prose) pick the base side. One spelling of a shared name must survive, or the stack breaks.
4. Never blanket `--ours`/`--theirs` without auditing each hunk. The two branches often fixed different findings in one file. After an auto-solve, grep for duplicate imports from the same module and re-read the merged region.
5. After resolving, typecheck and diff against the pre-rebase commit. A clean typecheck does not prove no fix was lost. Compare the pre-rebase blob with `git show <pre-rebase-sha>:<path>` for files where both sides had findings. Re-run key tests, because the base may have changed a signature the stacked branch calls.
6. Fix findings filed on the stacked PR that blame to base-owned code on the base, then rebase the stacked PR. Reply `fixed in #base, arrives via rebase` and resolve.
7. Delete merge litter before committing. `git rebase --continue` commits `*.orig` files an auto-merge tool left behind.
8. Re-verify the stack's own diff after every base update: `git rebase --onto <new-base-tip> <old-base-tip> <stacked>`, then check `git diff <new-base-tip>..HEAD -- <shared files>` shows only the stacked PR's own changes.
9. Shared whole-file snapshots such as per-package changelogs contaminate stacked diffs. Fix with one `git rebase -i` using `edit` stops at every commit whose tree snapshot is wrong. Hand-set the file at each stop, amend, and continue. Fixup-and-autosquash does not converge on shared-file content. Verify with `git show <commit>:<path>` at the tip, never the worktree.

## Traps

- A formatter run from the main checkout against absolute worktree paths reports `No files were processed`: run it with its working directory set to the worker's directory.
- A whole-file restore in a worktree holding delegated uncommitted edits wipes sibling production edits while tests stay green. Snapshot with `cp` before mutating and restore only the mutated file.
- Adding a fixture `kind` to a discriminated union: append the new variant. Dropping an existing kind type-errors later branches that still assign it, and the suite can still pass when that branch is dead at runtime.
- Reply-and-resolve counts are not proof of convergence. Confirm thread accounting with a fresh survey against the intended-open set.
- Backticks inside double-quoted `gh pr comment --body` execute as command substitution and silently lose text. Write bodies from a file and verify the posted content through the API.
- `git log -S` with empty output proves nothing about presence; check `git show <base>:<file>`.

## Verify

Re-survey shows the open-thread series shrinking to the deliberately open set. Every resolved thread carries a reply quoting its finding with the landing commit SHA. The CI report names which verification tier applies.
