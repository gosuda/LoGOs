---
name: tui-pty-render-verification
description: "Verify TUI paint, cursor position, or key handling on a live PTY with pyte VT emulation; use for rendered-row or caret-column claims, not for exit codes or view-string tests."
---

Verify TUI paint, cursor placement, and key handling on a live PTY with a VT emulator. Exit codes and view-string tests do not prove paint.

## Harness

1. Build first and run the prebuilt executable. Build output must not enter the terminal capture. If another job can rebuild the executable, copy it to a unique scratch snapshot, preserve executable permissions, hash the snapshot, and launch that snapshot. Record source path, snapshot path, hash, arguments, and environment. Hashing the mutable build path after launch or after the run does not identify the launched image.
2. Drive the PTY directly with `pty.openpty()`, `Popen` using the slave for stdin/stdout/stderr and `start_new_session=True`, then close the parent's slave. Read the master with `select` and `os.read`. Use a fresh HOME/config/data/cwd and an explicit credential-free environment when testing an agent.
3. Wait for the app's painted prompt before sending keys. Preloaded input races raw mode and can be canonical-mode echo rather than application paint.
4. Send the exact terminal bytes. In a raw terminal, submit commonly requires CR (`\r`), while LF can be a distinct chord; use the application's contract. Keep the PTY open until the intended exit interaction.
5. After each key, pump output, feed the incremental UTF-8 decoder and VT emulator, then capture rows and cursor position. Record input hex and cumulative raw-byte offsets for every frame. Inspect a send helper before concluding its caller omitted a pump.
6. Exercise normal application exit and record the child status. Use termination only in `finally` cleanup or an explicitly tested failure path. Preserve captures on failure.

## Evidence traps

- An unchanged cumulative byte count after a real pump means no new output arrived. It does not prove the harness skipped a read. An unchanged rendered frame can be a valid observed no-op.
- If a later capture has an empty byte interval but still displays an error, locate the first frame that displayed it. Attribute raw-byte evidence to that first frame or to the explicitly named cumulative stream, not the empty later interval.
- A Cargo/build job can atomically replace a binary while probes run. Launch an immutable snapshot before making hash-bound claims. Old captures still establish observed behavior, but a post-run hash of a mutable path is not certified launch identity.
- To emulate a legacy terminal, do not answer the Kitty keyboard capability query. A `CSI ?0u` reply still advertises protocol support; it is not a legacy refusal. Record the exact reply for enhanced profiles.
- A composer or submit hint may remain visible while a turn is busy. Derive idle predicates from actual state-bearing paint, and require a known busy frame to falsify the predicate. A fast turn that settles before that frame is captured makes the negative control inconclusive, not passed.
- `script -qec CMD FILE` writes the typescript to FILE. Its footer can overwrite the final frame. Prefer direct PTY capture; otherwise exclude the footer before emulation.
- Confirm prompt and entered text appear together in the expected row. A caret column alone does not prove paint. Canonical echo and build output can mimic application text.
- Resize both the PTY geometry and emulator, notify the child, pump, and capture. A narrow startup refusal does not establish behavior after resizing an already active session.
- Derive byte-exact expectations from contract semantics, not current output or reviewer claims. Equivalent terminal sequences can omit counts. Mutation-prove regression pins: restore the bug, require its failure signature, restore the fix, and require success.

## Cursor-tracking seams

Every emitted byte that moves the real cursor must pass through the renderer's cursor-model owner. Bare carriage returns, anchor moves, or text written outside that owner can desynchronize real paint from internally correct cursor arithmetic.
