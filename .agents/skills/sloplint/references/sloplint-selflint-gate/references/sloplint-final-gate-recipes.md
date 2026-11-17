---
name: sloplint-final-gate-recipes
description: "Re-run sloplint final evidence gates: TSan/ASan sanitizer recipes, c4 perf harness, CLI acceptance runner, and the host traps (ptrace_scope, ETXTBSY fd inheritance, quiet box)."
---

Use when re-verifying the complexity-linter (~ complexity-linter, branch `audit-integration`) final gates or the c4 performance verdict; not for grammar-corpus work (use sloplint-grammar-gate-recipe) or sloplint adapter debugging (use sloplint-adapter-gap-debug).

## Sanitizers

- TSan, verified green: `rustup run nightly env RUSTFLAGS="-Zsanitizer=thread" CARGO_TARGET_DIR=/tmp/tsan-target cargo test -Zbuild-std --target x86_64-unknown-linux-gnu -p sloplint --tests`. The doctest step cannot run under `-Zsanitizer` (rustc rejects mixed sanitizer ABIs in rustdoc); run `--tests` only.
- ASan: same shape with `-Zsanitizer=address`, plus `ASAN_OPTIONS=detect_leaks=0` on the command env. LSan cannot run on this host: `/proc/sys/kernel/yama/ptrace_scope` is 1 and it needs ptrace. Under `cargo test` the spawned child still dies with an LSan fatal even though a probe shows `ASAN_OPTIONS` reaches the test process; mechanism unexplained, so never claim env scrubbing. Executing the instrumented test binary directly passes.
- ETXTBSY (os error 26) when a test execs a copy it just wrote: a sibling test's fork can inherit the destination write fd past our own close; rename keeps the inode and fsync does not close a forked fd. The fix (1759cd0) is fsync + rename plus a bounded ETXTBSY-only retry at spawn sites (`spawn_forgiving` in `crates/sloplint/tests/pipeline_remaining/cache_location.rs`).

## c4 perf gate

- The accepted harness is `local://audit-final-performance-runner.py` (or the recipe recorded in `local://sloplint-full-audit.md` §6.2). Binary: `/tmp/perf-gate-target/release/sloplint` (rebuild with `cargo build --release -p sloplint --target-dir /tmp/perf-gate-target`). Corpora: `~/go/pkg/mod` (go) and `~/compiler/bamTiScript` (ts); gate argvs: cold `--no-cache`, warm default, hyperfine `--runs 1` cold / `--warmup 1 --runs 3` warm.
- Only run it when the box is quiet: `uptime` 1-minute load below ~2. Sibling campaigns (dalgona builds, ruk_core crash tests, bitcoin-rs) hold load at 15-40 for hours; a ratio measured under that is not comparable.
- Never write a hand-rolled benchmark as a substitute; the advisory rejects a forked gate.
- Standing result: c4-go 0.3128 FAIL vs 0.25 (cold n=1, warm n=3, hyperfine flagged outliers). The warm floor is semantic read+rehash; crossing 0.25 needs an mtime/size shortcut, which is a cache-contract change, not a bug fix.

## CLI acceptance

- Runner persisted at `.outline/acceptance/sloplint-final-cli-acceptance.py`; evidence at `.outline/acceptance/<head>/`. Invoke: `uv run --no-project .outline/acceptance/sloplint-final-cli-acceptance.py --binary <release binary> --repo <checkout> --evidence-dir <out>`. All 13 cases passed at d103678.
- Keep evidence and runners out of `/tmp`; it dies at reboot and a `/tmp` script named `bisect.py` shadows the stdlib.

## Host traps

- `cd` is unavailable; use `env -C <dir> <cmd>`.
- `git checkout --` stages under this harness's gitconfig; never use it for restore.
- difftastic as the external diff driver hides pure-formatting diffs; check `git diff` numbers, not just hunks.
- `procs` sort syntax is `--sortd cpu` (not `--sort`).
