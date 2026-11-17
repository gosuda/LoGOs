---
name: prove-atomic-file-publication-with-fsize
description: Prove atomic file publication and cleanup with strace plus per-child RLIMIT_FSIZE; distinguish I/O-failure proof from power-cut durability.
---

# Prove file publication with a real partial-write fault

Use for a native writer that must never publish a partial final file. Prefer actual kernel I/O to a mock that merely records fsync or rename calls.

## Preconditions

- Identify a focused existing test that calls the real writer and a fresh, disposable output directory.
- Get the exact test executable path from Cargo's observed output, not a guessed glob.
- Confirm strace and prlimit are available. Do not attach to an unrelated process or change the parent's resource limits.
- Keep raw logs and binary SHA-256. Never trace real credential bytes; use a known synthetic fixture.

## Positive proof

Run the exact test under `strace -f -yy -s256`, tracing file operations, write, fsync and fdatasync. Give it an isolated TMPDIR and capture stdout/stderr through pipes.

Require the named test to run and pass. Inspect the concrete trace, not only a broad pattern:

1. The temporary file is fully written and its fsync succeeds.
2. The same temporary file is published to the final path by the no-replace operation.
3. The actual parent-directory descriptor is fsynced after publication.
4. A replacement attempt returns EEXIST and preserves existing contents.

Do not mistake a second temporary-file fsync for the parent-directory fsync. Label this evidence **syscall ordering, not a power-cut campaign**.

## Real fault proof

Run the same writer with a small per-child file-size limit, such as `prlimit --fsize=8:8`. Keep strace outside that limit. Ignore SIGXFSZ only in the child before exec, using a fixed shell wrapper, so the write returns EFBIG and language cleanup can run. Default SIGXFSZ termination would test process death instead of the I/O-error path.

Keep stdout/stderr as pipes: regular output files would also be constrained and could fail before the writer is exercised.

Require all of:

- The exact test ran; a zero-test match is failure.
- A positive short write to the key's temporary file occurred.
- A subsequent write on that same file returned EFBIG.
- The test exited nonzero for that injected failure.
- No successful final publication occurred.
- The generated test directory exists and contains neither the final file nor a temporary file.
- The trace contains the target process's completed exit, not a truncated run.

A timeout or ptrace denial is not success. Retain the exact blocker.

## Recovery discipline

If a reporting script fails after both child runs completed, fix only the failed assessment step and analyze the retained traces. Do not rerun successful child work just to obtain another summary. Recover exit codes from completed main-process trace records; do not invent lost wrapper durations.

## Verified example

In bitcoin-rs, `sam::tests::write_key_file_atomic_and_no_replace` produced file fsync, linkat publication, then directory fsync. The injected run wrote 8 of 16 bytes, returned EFBIG on the remaining write, unlinked the temporary file, left no final key, and exited 101. The normal run exited 0. No power-failure guarantee was claimed.
