---
name: sloplint-sanitizer-host-exclusions
description: Use when running TSan/ASan gates on sloplint at /home/alpha/lint/complexity-linter; two tests are host-incompatible with instrumented builds
---

Use when running sanitizer gates (TSan/ASan via `-Zbuild-std`) on the sloplint workspace at `/home/alpha/lint/complexity-linter`.

## Host-incompatible tests (this machine)

Two tests in `crates/sloplint/tests/pipeline_remaining/` cannot run under sanitizer instrumentation — the failures are in the sanitizer runtime, not product code:

- `bounded_read_reserve::linux::sparse_file_that_cannot_be_buffered_fails_as_io_instead_of_aborting` — the test enforces `ulimit -v` on the spawned child; TSan needs an unlimited address space for shadow memory (re-exec `setrlimit` fails, exit 66), ASan cannot map its ~15 TB shadow (exit 1). Expected exit 3 only occurs natively.
- `cache_location::unix_only::an_unreadable_executable_cannot_break_a_no_cache_run` — copies the instrumented binary and `chmod 111`s it; LSan exit machinery cannot ptrace an execute-only process under `ptrace_scope=1` (fatal LSan error after the lint itself succeeds). `ASAN_OPTIONS=detect_leaks=0` does NOT prevent this — LSan still initializes and aborts.

Filter them with `-- --skip sparse_file_that_cannot_be_buffered --skip an_unreadable_executable_cannot_break` and report the gate as conditional (passed N, filtered M), never green.

## Recipe

```
rustup run nightly env RUSTFLAGS="-Zsanitizer=thread" CARGO_TARGET_DIR=/tmp/tsan-target RUSTC_WRAPPER='' \
  cargo test -Zbuild-std --target x86_64-unknown-linux-gnu -p sloplint --tests -- --skip sparse_file_that_cannot_be_buffered
```

Same shape with `-Zsanitizer=address`, `CARGO_TARGET_DIR=/tmp/asan-target`, `ASAN_OPTIONS=detect_leaks=0`, plus the second `--skip`.

## Traps

- Sanitizer runs exceed 300 s: pass an explicit larger `timeout` (async background jobs cap at 300 s regardless; the `fixtures_match_expected` test alone runs >60 s instrumented).
- Direct-binary fallback probe: `find /tmp/asan-target/x86_64-unknown-linux-gnu/debug -name sloplint -type f`, then run `check . --no-cache` in a scratch dir — proves the instrumented binary works outside cargo-test's spawn environment.
- Never capture a gate's exit code after `| tail` — that returns tail's status. Redirect to a file, then check `$?`.
- `--tests` only: doctests reject the sanitizer ABI.
