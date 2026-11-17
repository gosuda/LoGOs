---
name: mutation-probe-hygiene
description: "Use when the task is one of the Test proof and mutation procedures: Procedure proves a test or gate detects a fault by mutation, restore, and red/green evidence. Read the matching references/<slug>.md for the situation detail."
---

Use when mutation-probing Python code with a temporary source edit followed by restore, when splitting a commit into atomic buckets, or when a probe spawns lingering test processes.

Root cause paid for in full: a same-size `sed` edit restored within the same second leaves CPython's timestamp/size-validated `.pyc` cache valid, so the restored source silently runs the MUTANT bytecode. Every green/red below that is fiction.

## Mandatory protocol (no exceptions)

1. `export PYTHONDONTWRITEBYTECODE=1` for every probe run, and `find <dir> -name '__pycache__' -type d -exec rm -rf {} +` BEFORE each run (baseline, red, and restore-confirm). Never skip the restore-confirm purge.
2. Baseline first: focused test must print `OK` (grep for `^OK$`, not the tail) before neutering. No baseline, no probe.
3. Neuter with `sed -i`, then assert the neuter landed (`grep -c '<mutant marker>'` equals 1). A silent no-op sed is a false red.
4. Capture the red run to a log file; assert on the log (`FAILED`/`errors=`), never on a piped `$?`. Pipes mask exit codes; `timeout` especially (124 = hang, which for kill-path mutants IS the kill signal).
5. Restore per the conditional checkout rule below. Then `git status --porcelain` must be empty AND the focused test green again AND `git rev-parse HEAD` unchanged unless a new commit was intended. All three, every time.
6. One mutant per cycle; never stack neuters. Record: red evidence (exact failure line), restore proof (clean + green).

## Conditional checkout rule

`git checkout -- <file>` restores HEAD, not the pre-probe state, valid only when the pre-probe state IS HEAD. When the file carries uncommitted work, record `md5sum <file>` before neutering and restore by re-applying the pre-probe content, verifying md5 matches. Safer still: commit first, probe second. Never `cp` from a backup: same mtime/size re-triggers the pyc collision.

## Mode: kill-path mutants

Kill-neuter mutants hang instead of failing: wrap the red run in `timeout N` and treat 124 as the expected kill (termination is load-bearing). Reap ONLY the exact recorded pid (`pgrep -f '^<exact>$'` anchored; never broad `pkill -f`, which kills unrelated processes). Use `procs` over `ps` per project rule.

## Patch splitting

- Generate split input from the commit with context (`-U3`), never `--unidiff-zero`. Zero-context patches misposition insertions.
- Keep the pipeline byte-exact (shell pipes). Never round-trip a patch through a read/edit tool that reflows whitespace.
- Validate each bucket against the reset index with `git apply --cached --check` before applying; prove final tree equality (`git rev-parse 'HEAD^{tree}'`) plus suite green after any split rebuild.

## Edit-tool recovery

- Edit-tool bodies accept plus-rows only; minus-rows are destructively ignored. If a file is mangled, recover with `git checkout -- <file>` (or restore the recorded blob) followed by `py_compile`, then re-apply.

## Absorbed situations

- skill://mutation-probe-hygiene/references/audit-gate-script-by-bug-injection.md (references/audit-gate-script-by-bug-injection.md): Use when a purge or cleanup ask targets a gate, linter, or verification script, or an advisor calls one of its branches dead code. Inject one bug per check befo
- skill://mutation-probe-hygiene/references/audit-tests-when-flipping-production-default.md (references/audit-tests-when-flipping-production-default.md): Use when changing a production default constant that tests reference, such as a preset, mode, model, threshold, or flag. Classify every test site by role and re
- skill://mutation-probe-hygiene/references/cold-agent-ab-proof-via-completion.md (references/cold-agent-ab-proof-via-completion.md): Use when proving a prose or instruction edit changes agent behavior with control/candidate samples, especially when task subagents fail with provider 403 attest
- skill://mutation-probe-hygiene/references/diagnose-module-cache-test-pollution.md (references/diagnose-module-cache-test-pollution.md): Use when a test passes alone but fails in the full suite, vanishes on re-runs, or a module-level cache is a suspect. Reproduce on a pristine base, then inject a
- skill://mutation-probe-hygiene/references/gate-required-inventory-and-generated-fixtures.md (references/gate-required-inventory-and-generated-fixtures.md): Use when building a checker over a corpus, fixture set, or manifest-driven suite, or when a green gate coexists with missing deliverables. Asserts the required 
- skill://mutation-probe-hygiene/references/mutation-probe-restore-discipline.md (references/mutation-probe-restore-discipline.md): Use when running mutation probes (neuter-verify-restore) on files that carry uncommitted work: git checkout -- reverts to HEAD, not to the pre-probe state, so i
- skill://mutation-probe-hygiene/references/mutation-prove-test-purge.md (references/mutation-prove-test-purge.md): Apply tests-purge-unneeded in a large repo: classify via scouts, then prove-and-delete candidates per mechanism (tautology, umbrella-duplicate, row-duplicate, f
- skill://mutation-probe-hygiene/references/prove-atomic-file-publication-with-fsize.md (references/prove-atomic-file-publication-with-fsize.md): Prove atomic file publication and cleanup with strace plus per-child RLIMIT_FSIZE; distinguish I/O-failure proof from power-cut durability.
---

# Prove file pu
- skill://mutation-probe-hygiene/references/prove-cancellation-guard-and-its-wiring.md (references/prove-cancellation-guard-and-its-wiring.md): Use when proving an RAII cancellation guard and its callsite wiring for an async spawn-before-return factory. Run three behavior tests plus the wiring mutation 
- skill://mutation-probe-hygiene/references/prove-pid-collision-retry-in-vivo.md (references/prove-pid-collision-retry-in-vivo.md): Use when a test creates pid-named directories with an EEXIST retry and the retry branch must be proven in vivo rather than assumed from a green suite.'
---

# P
- skill://mutation-probe-hygiene/references/prove-test-fix-not-just-green.md (references/prove-test-fix-not-just-green.md): Use when mutation-verifying a regression test or suite fix after removing a global mock, adding a seam, or repairing a vacuous guard. Neuter the guard, capture 
- skill://mutation-probe-hygiene/references/reed-mutation-purge-workflow.md (references/reed-mutation-purge-workflow.md): Use when a plan or review asks to delete tests that catch nothing in reed: apply one source mutation at a time, run the scoped alcotest suite, restore, and keep
- skill://mutation-probe-hygiene/references/reed-scope-and-deviation-discipline.md (references/reed-scope-and-deviation-discipline.md): Use when a plan''s premise proves false, a candidate doesn''t match its classification, or a finding falls outside the asked scope in reed. Record the empirical
- skill://mutation-probe-hygiene/references/reed-verification-honesty.md (references/reed-verification-honesty.md): Use when reporting verification honestly in reed: record the mechanism not just the outcome, mark unverifiable proofs explicitly, never claim all-green from a s
- skill://mutation-probe-hygiene/references/rust-redgreen-proof-target-dir-isolation.md (references/rust-redgreen-proof-target-dir-isolation.md): Use when reproducing failing-first (base-red / fix-green) test evidence across git worktrees with cargo or nextest, or when a base proof run passes suspiciously
- skill://mutation-probe-hygiene/references/test-concurrent-dispatch-held-listener.md (references/test-concurrent-dispatch-held-listener.md): Use when testing a busy/concurrency guard in an Eio server whose turn blocks on a provider call: hold the turn with an accept-never-reply TCP listener, pin the 
- skill://mutation-probe-hygiene/references/test-llm-prompt-literal-contracts.md (references/test-llm-prompt-literal-contracts.md): Use when a literal string produced in one place is matched in another inside composed LLM prompts, with nothing deterministic enforcing agreement. Slice asserti
- skill://mutation-probe-hygiene/references/triage-stale-expectation-vs-defect.md (references/triage-stale-expectation-vs-defect.md): Use when a check, test row, gate, or reviewer claim reports something broken and you are about to edit code or docs to satisfy it. Decides whether the code or t
- skill://mutation-probe-hygiene/references/verify-declared-minimum-runtime.md (references/verify-declared-minimum-runtime.md): Use when a claim rests on a proxy instead of the real target: fetch the declared minimum runtime (`MIN_PYTHON`, MSRV, `engines.node`) and run a legal and illega
- skill://mutation-probe-hygiene/references/verify-delegated-test-claims.md (references/verify-delegated-test-claims.md): Use when a subagent or contributor reports that new tests cover a fix, before accepting the work, committing, or replying to a reviewer that a finding is closed
- skill://mutation-probe-hygiene/references/worktree-review-fix-mutation-restore.md (references/worktree-review-fix-mutation-restore.md): Use when mutation testing inside a review-fix worktree after a parallel fixer wave, or when `bun x biome check` ignores worktree paths: restore with `cp` instea
