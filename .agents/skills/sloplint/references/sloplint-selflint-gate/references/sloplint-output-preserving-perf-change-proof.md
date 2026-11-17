---
name: sloplint-output-preserving-perf-change-proof
description: "Use when landing a sloplint performance change that must keep output byte-identical: clean baseline worktree build, large-corpus identity check across formats, alternating warm A/B, main-thread perf attribution, per-mechanism commit split."
---

# Prove a sloplint perf change keeps output byte-identical

Repo: `/home/alpha/lint/complexity-linter`. `cd` is broken in the harness shell: run every command as `env -C <dir> <cmd>`.

## 1. Baseline binary from a clean tree
Never trust `target/release` as "old": it may hold a later build.
```bash
R=/home/alpha/lint/complexity-linter; BASE=<commit>
git -C $R worktree add --detach $R/.outline/worktree/base-$BASE $BASE
env -C $R/.outline/worktree/base-$BASE cargo build --release -p sloplint --target-dir /tmp/base-target
```
Build the candidate into its own dir: `--target-dir /tmp/new-target`.

## 2. Corpus
`~/go/pkg/mod` (about 100k files, 500k findings) is the c4-go scale corpus. Home is write-jailed except the repo, so hard-link it under the gitignored `.outline`:
```bash
D=$R/.outline/prof-corpus; mkdir -p $D && cp -al ~/go/pkg/mod $D/go && : > $D/go/sloplint.toml
```
Hard links share inodes with the real module cache: never write files in place. Before cleanup the module dirs are read-only: `find $D -type d -exec chmod u+w {} + && rm -rf $D`, then confirm `find ~/go/pkg/mod -type f | wc -l` is unchanged.
Assert `files=` in the summary is far above the repo's ~214 files; a wrong cwd silently lints the repo.

## 3. Byte identity (all four, plus statuses)
Run both binaries with `--fail-on never --no-cache`: agent, `--format json`, `--format human <one subtree>`, and human output on the baseline worktree itself. `cmp` each pair. Also run with the default fail-on and check that the exit status matches (1 when findings exist). Warm runs need a per-binary `XDG_CACHE_HOME`, because the cache key includes the binary bytes.

## 4. Timing
Fill each binary's cache once, then run 5-7 alternating OLD/NEW warm pairs under `/usr/bin/time -f '%e'` and report medians plus `uptime` load. This box always runs other tenants (load 20-130 on 80 cores). Report ratios as indicative, never as a c4 gate pass.

## 5. Attribution
- The release profile sets `strip = "symbols"`. Profile with `CARGO_PROFILE_RELEASE_STRIP=none CARGO_PROFILE_RELEASE_DEBUG=line-tables-only RUSTFLAGS="-C force-frame-pointers=yes"`.
- `perf record -F 1999 -g`, stdout to `/dev/null`.
- Main thread = the busiest tid: `perf script -F tid | sort | uniq -c | sort -rn | head -1`. Use `perf report --tid=<tid> --percentage relative`, `--children` for stages and `--no-children` for self time.
- Inlined frames (for example a `drop WorldFile` frame) can hide the real owner. Confirm with the per-symbol self list before you name a cause.
- For phase wall times, add temporary `eprintln!` timers in an `eval` cell, build to its own target dir, and restore byte-exact in `finally`.

## 6. Tests and mutation
For every new fast path, add a test that compares against a simple reference. Mutate the fast path (boundary, width, range), confirm the test fails, then restore from a saved string and assert equality. Never use `git restore` on uncommitted work.

## 7. Land
Split one mechanism per commit. Build intermediate file states from `git show <base>:<path>` plus final function spans, and gate each commit with `cargo fmt --check`, `cargo clippy -p sloplint -p sloplint-core --all-targets`, and `cargo test -p sloplint -p sloplint-core`. Then assert that every file at HEAD equals the verified tree. Run the full workspace gate, `cargo deny check`, and selflint (`sloplint . --no-cache`, deny must be 0). Record the remaining measured costs in `TECHNICAL_DEBT.md`. Remove the worktree, the corpus, and `/tmp` scratch: use `rip -f` for untracked files, and `rm -rf` only for target dirs.

## Traps
- Review advisories often misread pre-change semantics. Read `git show <base>:<file>` before accepting an ordering or behavior claim.
- `std::process::exit` after flushing is the stable way to skip teardown. `ExitCode::exit_process` is unstable.
- `itoa` is already in the lock file through `sonic-rs`. The rules ban narrowing `as` casts.
