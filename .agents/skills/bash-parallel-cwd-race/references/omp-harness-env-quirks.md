---
name: omp-harness-env-quirks
description: "Confirmed omp harness environment quirks: sccache broken, cargo build dir shadowing target dir, cd broken, upstream TEST_FILTER alternation, relocated census binary, async bash timeouts"
---

# omp harness environment quirks

Empirically confirmed on this workstation (linux x64); rediscovery costs turns.

## Rust and cargo

- **`cd` is unreliable in bash calls.** Use `env -C <dir> <cmd>` or `git -C <dir>`. A bare `cd` inside a `bash` call can fail with `command not found: __zsh_like_cd` and leave the command in the wrong directory.
- **sccache breaks rustc.** Error signature: `invalid value: integer '13', expected variant index`. Always prefix cargo/rustc with `RUSTC_WRAPPER=`.
- **`CARGO_BUILD_BUILD_DIR` shadows the target dir.** The harness exports `CARGO_BUILD_BUILD_DIR=/tmp/cargo_cache/{workspace-path-hash}`, so a plain `cargo build --release` writes artifacts there and `target/release/<bin>` silently stays stale or missing. Tests that hardcode `target/release/...` then exercise the wrong binary. Prefix gates with `RUSTC_WRAPPER= CARGO_TARGET_DIR=$PWD/target env -u CARGO_BUILD_BUILD_DIR`.
- **Give parallel workers private target dirs.** `CARGO_TARGET_DIR=$PWD/target-<lane>` per subagent avoids lock contention; the parent keeps `./target`. Add `target-*/` to `.gitignore`.
- **Verify the binary you are timing.** A test that resolves its subject from a relative path runs whichever binary is there. Confirm with a timestamp or checksum before attributing a measurement, and prefer an env override such as `OXVIM_BIN` if the harness supports one.

## Shell behaviour

- **`eval`/`bash` pipelines capture the LAST command's exit.** `cmd | tail; echo $?` reports `tail`'s status. Redirect to a file and echo the command's own `$?`, or use `set -o pipefail`.
- **Async/background bash jobs default to a 300s kill cap**, regardless of a longer intended runtime. Pass an explicit `timeout` (e.g. 1800); confirmed honored well past 300s. A job killed at the cap is not a failure; rerun with a bigger budget.
- **`timeout -s TERM` does not reliably stop a hung process on a shared PTY.** Launch probes with `start_new_session=True` (Python) and kill the group, or `timeout -s KILL`.
- **`grep ' OK$'` finds nothing on colourised output.** Strip ANSI first: `sed -E 's/\x1b\[[0-9;]*[A-Za-z]//g' file | grep -c ' OK$'`. Also use `LC_ALL=C` on logs that may hold invalid UTF-8.
- **`wait` can be skipped by a pending advisor advisory.** Retry after handling the advisory; advisory text is guidance, not ground truth.

## Verification and diffing

- **difftastic/external git diff intermittently renders blank diffs.** Verify with `git -c diff.external= diff --stat`; `--no-ext-diff` also forces the internal diff.
- **perf on this host yields stripped `[unknown]` frames.** Sample stacks with `gdb -p <pid> -batch -ex 'thread apply all bt'`, or `timeout -s INT N gdb -q -batch -ex run -ex 'bt 20' --args <bin>`, instead of trusting perf attribution.
- **Instrument, measure, then remove the instrumentation in the same commit.** A temporary `eprintln!` counter behind an env var, run twice, answered in one turn a question that stack sampling could not.

## Upstream Neovim test suites

- **`$TEST_FILTER` is a Vim regex matched with `v:val =~ pattern`.** Alternation is `\|`, not `|`. A filter written `^Test_(a|b)$` selects zero tests and reports success, so an empty selection looks like a pass.
- **A relocated binary cannot resolve its runtime.** Copying `target/release/<bin>` outside the tree breaks runtime-root discovery, and every test file reports blocked with zero tests executed. Run the in-tree binary, or export the runtime variable the project honors.
- **The oldtest Makefile needs terminal-buffer rendering** (`jobstart(..., {'term': v:true})` read back as buffer lines). When that is unimplemented, drive `runtest.vim` directly and write an aggregated `messages` file yourself.
- **Pin the subject before a long census.** Copy the binary to a stable path, record its checksum, and let parallel workers commit around it; otherwise the census measures a moving tree.

## Sanitizer gates

- `-Zbuild-std` gates: see the `sloplint-sanitizer-host-exclusions` skill for the two host-incompatible tests (address-space rlimit vs shadow memory; LSan vs `ptrace_scope=1` on an exec-only binary). Long gates need an explicit `timeout`.
