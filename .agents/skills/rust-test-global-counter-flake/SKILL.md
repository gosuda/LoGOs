---
name: rust-test-global-counter-flake
description: Use when a Rust test asserts a call count read from a process-wide static counter and fails intermittently under parallel cargo test.
---

# Flaky call-count tests from shared static counters

## Symptom
A test resets a `static AtomicUsize` counter, runs code, and asserts the count is 0 (or N). It passes alone and fails now and then in a full `cargo test` run. Other tests that run in parallel increment the same counter.

## Prove it
1. Run the full lib 5 times and record the failures, for example `1 of 5`.
2. Find the counter: `grep` for the `static ...: AtomicUsize` and every `fetch_add` site.
3. Check whether the code under test fans out to worker threads (rayon, a thread pool). If it does, a `thread_local!` counter is wrong, because it misses work done on those threads.

## Fix: count only watched objects
- Replace the counter with `LazyLock<Mutex<HashMap<usize, usize>>>`, keyed by a stable identity of the object under test, such as the buffer address `bytes.as_ptr().addr()`.
- At the increment site, increment only an existing entry (`get_mut`). Insert nothing. This keeps unwatched objects out of the map, so it cannot grow.
- Give tests `watch(obj)`, which inserts a 0 entry, and `unwatch(obj)`, which removes it. The test calls watch before the code under test, reads the count, unwatches, and only then asserts. Unwatching before the asserts means a failed assert still leaves the map clean.
- Read the count for that object only: `count(obj)`.
- Use `addr()` rather than an `as usize` cast, and `unwrap_or_else(PoisonError::into_inner)` on the lock.

Why watch and unwatch, not a reset: a freed object's address can be reused by a new object, which would inherit a stale count. With the explicit watch window, an entry exists only while the test's object is alive.

## Verify
- Red: temporarily add one forbidden call to the code under test (for example `let _ = img.materialize();`) and show the test fails with `left: 1, right: 0`. Then remove it.
- Green: run the full lib 5 times, with zero failures.
- Run the workspace check and clippy, since the counters often sit behind a `test-seam` feature that other crates enable.
