---
name: diagnose-flaky-socket-fixture
description: "Use when a Rust test with a TCP/socket fixture fails intermittently under load: reproduce, read the real panic, fix the fixture's assumptions, prove with before/after stress counts, and classify unrelated whole-suite flakes."
---

# Diagnose and fix a flaky socket fixture

A socket fixture flakes for fixture reasons far more often than for product reasons. Timing constants are usually the symptom, not the cause.

## 1. Reproduce before touching anything

Run the suspect tests in a tight loop and count failures. Never reason from a single failure.

```sh
fails=0
for i in $(seq 1 40); do
  cargo nextest run --locked -p <crate> --lib '<module>::<test>' 2>&1 | grep -q FAILED && fails=$((fails+1))
done
echo "failures=$fails/40"
```

If the loop is green, widen to the whole crate library suite (`--lib --no-fail-fast`) in the same loop; load from sibling tests is often what triggers it.

## 2. Read the actual panic, never the assertion name

```sh
cargo nextest run -p <crate> --lib '<filter>' 2>&1 | grep -A6 'panicked at'
```

Capture the real payload. In one real case the assertion was `left == right` on a greeting line, and the left value was `GET / HTTP/1.1` — a stray connection, not a slow fixture.

## 3. Check the four fixture assumptions before editing any timeout

Each of these produces a flake that looks like a timeout:

1. **An idle read is treated as end of stream.** `read_line(...).unwrap_or(0) == 0` converts a `TimedOut`/`WouldBlock` error into EOF, so the server thread exits and the client waits on a dead fixture.
2. **The first line is trusted by position.** A listener on `127.0.0.1:0` can accept a connection from another test aimed at a recycled ephemeral port. Decide what a line *means*, then keep accepting what does not match.
3. **A wall-clock assertion competes with scheduling.** Only relax an assertion after proving the timeout is consumed, not before.
4. **A shared fixture is asserted from a second test.** Check whether the failing test shares state or a port with a sibling.

## 4. Fix the fixture, keep the assertions

```rust
/// Reads one protocol line, waiting through idle read timeouts.
///
/// Returns false at end of stream or after the test stops the fixture. An idle
/// read is not a client that went away, and a listener on a reused port can
/// accept a stray connection from another test, so the fixture decides what a
/// line means instead of panicking on the first one it does not expect.
fn read_line(reader: &mut impl BufRead, line: &mut String, stop: &AtomicBool) -> bool {
    loop {
        line.clear();
        match reader.read_line(line) {
            Ok(0) => return false,
            Ok(_) => return true,
            Err(error)
                if matches!(error.kind(), io::ErrorKind::WouldBlock | io::ErrorKind::TimedOut) =>
            {
                if stop.load(Ordering::Acquire) {
                    return false;
                }
            }
            Err(error) => panic!("fixture read: {error}"),
        }
    }
}
```

For a non-matching first line, `return` from the connection thread so the accept loop continues. Do not raise the socket timeout to hide either defect.

## 5. Prove it with counts, not impressions

Re-run step 1's loop at a larger N and report both numbers: `21/40 before, 0/60 after`. Then run the crate suite:

```sh
cargo nextest run --locked -p <crate> --no-fail-fast
```

## 6. Classify whole-workspace failures honestly

A whole-workspace run mixes every crate under test parallelism, so it surfaces unrelated flakes. For each one-off failure:

- Re-run that single test 3-5 times in isolation and record the count.
- Confirm it shares no file with your change (`git diff --name-only`).
- If it passes in isolation and shares nothing, report it as a pre-existing load-sensitive flake in the PR body with the isolated counts. Never widen the patch to a test you have not reproduced failing.
- If it reproduces in isolation, run step 1 on it and fix the actual defect.

## 7. Gate before publishing

`cargo fmt --all -- --check`, `cargo check --locked --workspace --all-targets`, the workspace clippy lane with `-D warnings`, the affected crate suite, and at least one full workspace `nextest` run. Report unpiped exit codes.

## Traps

- `cargo nextest ... | tail` reports the pipe's status, not the tool's. Read the exit code or grep for the summary line.
- Increasing a `set_read_timeout` value converts a reproducible fixture defect into a rarer one. Fix the assumption.
- A test that passes 12/12 in its own crate but fails once per full workspace run is a load flake, not a regression from your change; say so with the counts and stop there.
