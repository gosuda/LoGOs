---
name: nextest-flake-evidence-integrity
description: "When whole-workspace cargo-nextest runs produce shifting, unreproducible failures in a shared-cache Rust workspace, validate the environment and preserve evidence before blaming source."
---

# Flake evidence integrity under cargo-nextest

Most "flakes" in a full workspace run are environment or attribution failures, not test bugs. Clear this checklist before reading a failure as a source defect.

## 1. Environment can invalidate every result

| Symptom | Real cause | Check | Fix |
|---|---|---|---|
| `StorageFull` / `No space left on device` with hundreds of GB free | inode exhaustion on `tmpfs` | `df -i /tmp` (also `df -h /tmp`) | Remove regenerable caches (`cargo` build-script cache, test temp dirs), then confirm headroom before rerunning |
| `ExecutableFileBusy` / `Text file busy` (os error 26) at process spawn | a concurrent build relinked `target/debug/<bin>` while a test exec'd it | any parallel `cargo` in the same target dir | Stage a private copy of the binary (wait for size+mtime stability) and exec that; or serialize the writers |
| Stale `libclang.so.NN` from a cached build script | host toolchain changed under `CARGO_BUILD_BUILD_DIR` | build-script stderr names the missing `.so` | `cargo clean -p <sys-crate>`; do not treat as a code gate failure |
| Failures only on the last block/height of a sync test | real liveness defect in retry/scheduling | failing node's `stderr.log`: `applied_height` stuck while `header_height` is higher | Fix the retry rule; never inflate the timeout |

Point `CARGO_BUILD_BUILD_DIR` (or `CARGO_TARGET_DIR`) at a bytes-and-inodes-plentiful filesystem before a long campaign.

## 2. Capture evidence before nextest rotates it

The harness writes per-run directories (`target/process-harness/<suite>/run-XXXX/`) that later runs overwrite. Loop with `--failure-output=immediate` and copy each referenced run directory in the same iteration:

```bash
for i in $(seq 1 5); do
  cargo nextest run --locked --workspace --no-fail-fast --failure-output=immediate \
    > /tmp/run-$i.log 2>&1
  echo "run $i exit=$?"
  for d in $(grep -o 'target/process-harness/[a-z]*/run-[A-Za-z0-9]*' /tmp/run-$i.log | sort -u); do
    [ -d "$d" ] && cp -r "$d" /tmp/ev-run-$i-$(basename "$d")
  done
  grep -E 'FAIL |Summary' /tmp/run-$i.log
done
```

Use unique log prefixes per writer; shared `/tmp/<name>-*.log` paths get overwritten when several loops run at once, which silently voids the evidence.

## 3. Filters must be proven to match

`cargo nextest run -E 'test(<substring>)'` silently runs zero tests when nothing matches, and a green summary of `0 tests run` looks like success. Always read the summary count, and list names first:

```bash
cargo nextest list -p <pkg> --message-format terse | grep -i <fragment>
```

Unit tests inside a crate are filtered by their module path (`addrman::tests::...`), not by the file's integration-test name.

## 4. Pipelines hide the gate exit

`cargo clippy ... | tail` returns `tail`'s status. Capture the exit directly (`cmd > log 2>&1; echo $?`) or set `-o pipefail`. `set -e` plus a redirect is enough.

## 5. Distinguish load-sensitive tests from load-sensitive tests' assumptions

When a test fails fast (< 0.1 s) it is an assertion; when it fails at its own deadline it is a wait. For assertion failures under load, look for assumptions that entropy, recycled ephemeral ports, or shared process state can break:

- A fixture listening on `127.0.0.1:0` can accept a stranger aimed at a recycled port. Accept only a connection whose first line matches the expected greeting, bound that greeting read separately from the line reads, and wait through idle read timeouts rather than panicking on the first line.
- A test that reads `first()` of an ordered list (for example `getpeerinfo`) can read a stranger's row. Select by the identity the test created.
- A test that learns two entries into a hash-bucketed table (address manager style) can lose one to a bucket-and-position collision. Pin the table secret, or assert only on what the rule under test owns.
- A test that dials immediately after another thread reports a state change can still observe the old state. Wait on the observable invariant (a generation counter or liveness probe), not on the notifying thread's word.

## 6. Report honestly

State which runs were green, which were invalidated and why, and any pre-existing failure whose owning files are byte-identical to the base branch. `git diff --stat <base> -- <path>` being empty is the evidence that separates "this branch broke it" from "this test interacts badly with the suite".
