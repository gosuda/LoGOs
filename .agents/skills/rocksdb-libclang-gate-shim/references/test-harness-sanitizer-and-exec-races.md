---
name: test-harness-sanitizer-and-exec-races
description: "Detect sanitizer-instrumented builds inside Rust integration tests (RUSTFLAGS -Zsanitizer and *SAN_OPTIONS channels) and fix exec-of-copied-binary ETXTBSY races via write-tmp + rename. Use when a test wraps a child in ulimit/setrlimit that sanitizers reject, or when spawning a freshly copied binary fails with os error 26."
---

Two harness defects recur in pipelines that spawn test binaries: sanitizer-incompatible resource caps, and exec-races on freshly copied executables.

## Detecting a sanitizer build inside a test

`cfg(sanitize)` is unstable, so detection must be runtime. Cover both invocation styles:

```rust
let sanitized = ["ASAN_OPTIONS", "TSAN_OPTIONS", "LSAN_OPTIONS", "UBSAN_OPTIONS"]
    .iter()
    .any(|name| std::env::var_os(name).is_some())
    || ["RUSTFLAGS", "RUSTDOCFLAGS"]
        .iter()
        .any(|name| std::env::var(name).is_ok_and(|v| v.contains("sanitizer")));
```

- `RUSTFLAGS="-Zsanitizer=thread"` exports no `*SAN_OPTIONS`; checking env vars alone misses it (measured failure: TSan died in `setrlimit` because the `ulimit -v` wrapper still applied).
- When a test wraps the child in `ulimit -v`/`RLIMIT_AS`, gate the wrapper on `!sanitized` and keep the wrapper on plain builds. The cap is what stops a broken guard from mapping a character device unbounded.
- A sanitizer child that hits `setrlimit` re-execs or aborts with "ThreadSanitizer setrlimit() failed 22" or an LSan fatal — those are harness failures, not product defects.

## Exec'ing a copied binary without ETXTBSY

`std::fs::copy(src, dst)` then `Command::new(dst)` can fail `Text file busy (os error 26)` under parallel load: the kernel may still hold the destination open for write. Stage and rename:

```rust
std::fs::copy(src, &staging)?;
chmod(&staging, mode);            // unix-only bit set before rename
std::fs::rename(&staging, &dst)?; // atomic, complete file
```

Rename lands the file fully-formed; the exec path never sees a partially written inode. Same pattern applies wherever a producer writes a file another process immediately executes or loads.

## Warm-cache store skip must keep the prune

If `Cache::store` writes exactly the files a run analyzed, it is also the only prune. A skip-on-all-hit must still fire when the analyzed set and the cached set differ in size:

```rust
let touched = analyzed.len() != cached.len()
    || analyzed.iter().any(|f| cached.get(&f.rel).is_none_or(|c| c.hash != f.output.hash));
```

Without the size check, deleted files keep stale entries forever.
