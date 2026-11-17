---
name: load-gated-hook-commit
description: "Committing and pushing when a pre-commit hook runs timing-sensitive test suites that fail under external host load; split commits by staged-package scope, gate retries on loadavg, bound test self-load with GOFLAGS."
---

Use when a commit is blocked not by a defect but by a pre-commit hook that runs timing-sensitive test suites on a contended host (external load: other sessions' builds, benchmarks). Applies wherever a hook runs `go test` (or similar) on the packages implied by staged paths; observed in gosuda/flats.

Procedure:

1. Prove environment, not code, before retrying. Run the failing tests solo and as a subset on the unmodified base (a detached worktree on `origin/main`): `go test -count=1 -run '^(Failing|Tests)$' -v <pkg>` on both trees. Identical failure on base = load class, not regression.
2. Check the hook's staged-package scope. In flats the hook tests only the packages implied by staged paths. Split the commit so packages without timing-sensitive suites land first; only the file set that forces the slow suite waits for a quiet host.
3. To split one file's hunks across commits, generate a unified diff (`GIT_EXTERNAL_DIFF= git diff --no-ext-diff <file>`; repo config may force difft output that `git apply` rejects), extract wanted hunks with awk keyed on `@@` count, `git apply --cached` the partial patch, then stage whole files with `git add`. Print the `@@` header only when the hunk is kept, or the patch is corrupt.
4. Gate retries on real quiet: poll `/proc/loadavg` every 5 min; commit only when load1 < 8 AND load5 < 12 AND load15 < 15 (a momentary load1 dip is not enough; the suite itself spikes load 10x mid-run). Bound the suite's self-load with `GOFLAGS=-parallel=1 git commit ...` (GOFLAGS is read by the hook's `go test` invocation). Run the loop as an async bash job: `for i in $(seq 1 N); do read l1 l5 l15 <<< $(cut -d' ' -f1-3 /proc/loadavg); if gate; then GOFLAGS=-parallel=1 git commit ... && git push && exit 0; fi; sleep 300; done`.
5. Push the independently committed work immediately; do not hold a green push hostage to a blocked commit.
6. Never `--no-verify`, never extend the hook's flake list to fit the host; hook files are invariant surface outside the change's scope.
7. Chain push after commit inside the same watcher so the landing is unattended; report the landed SHA plus `git status -sb` divergence.
