---
name: sloplint-warm-run-phase-profile
description: "Use when a sloplint warm or cold run is slow, a perf finding names a stage, or c4 ratios need attribution: phase-time the real corpus before naming a fault."
---

# Profile a sloplint run by phase before naming the fault

A perf finding that names a stage ("cache load dominates") is a hypothesis. In the 2026-10-20 run the named stage was 7% of the warm run; the serial walk, finalize, and render passes were 80%.

## Corpus and binary

1. Never `cd`: it fails silently on this host and the run lints the repo instead (`files=214` is the repo; the Go corpus is ~100k files). Use `env -C <corpus> <bin> --fail-on never`.
2. Home is write-jailed outside the repo. Hard-link the corpus under the gitignored `.outline/`: `cp -al ~/go/pkg/mod <repo>/.outline/prof-corpus/go`, then create an empty `sloplint.toml` in it. Hard links share inodes with `~/go/pkg/mod`: never write into the copy in place. To remove it: `find <copy> -type d -exec chmod u+w {} +` then `rm -rf`. Count `~/go/pkg/mod` files before and after.
3. The release profile has `strip = "symbols"`. A profiling build needs `CARGO_PROFILE_RELEASE_STRIP=none CARGO_PROFILE_RELEASE_DEBUG=line-tables-only RUSTFLAGS="-C force-frame-pointers=yes"` and its own `--target-dir` (e.g. `/tmp/prof-target`). Re-record after every rebuild, or the symbols will not match.
4. Use a private `XDG_CACHE_HOME` under `/tmp`. Run once cold to fill it, then time warm runs. Check that warm output equals cold output with `cmp`.

## Phase timers (temporary)

- In one `eval` cell: save the original text of `lib.rs` and `main.rs`, insert `eprintln!("PHASE <name> {:.3}", t.elapsed().as_secs_f64())` after each stage of `execute` (discover, cache load, analyze, store, merge) and around `emit`, build into the profiling target dir, then restore the files in a `finally` block and assert byte equality. Run `git status --porcelain` to confirm the tree is clean.
- Also time `drop(execution)` after emit: freeing a 500k-finding report cost about 0.4 s.
- `perf script -F tid | sort | uniq -c | sort -rn | head -1` gives the main thread. `perf report --tid=<tid> --children --sort symbol -g none` attributes serial cost. `perf report --sort tid` does not exist.

## Measure the change

- Alternate old and new binaries in pairs (5 or more) and report medians. The box is usually loaded (load 40-300 on 80 cores), so record the load and trust ratios over absolute times.
- Before committing a perf change, check that agent and JSON output are byte-identical, old vs new, cold and warm, on the full corpus.
- A changed walk or merge order needs a determinism test across `--jobs 1/2/8`, and a mutation probe (for example, take the max error instead of the min) to show the test can fail.

## Traps

- Removing an output-stage safety layer (StripStream) needs committed hostile-input tests for every field, including the file path and C1 controls (U+009B). Check each test with a mutant escaper.
- Bundle nothing: walk, pool and load, finalize and sort, and emit are separate mechanisms. When splitting history afterwards, keep a `backup/<name>` ref first and rebuild the per-commit file states from the final tree, gating each commit (fmt, clippy, tests).
