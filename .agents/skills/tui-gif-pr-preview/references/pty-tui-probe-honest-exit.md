---
name: pty-tui-probe-honest-exit
description: "Drive a terminal TUI under pty.fork, answer its capability queries, and verify child exit via waitpid — not a driver SIGKILL."
---

Probe a TUI program headlessly under `pty.fork`, feeding it the
terminal answers it expects, and — when the claim under test is
"the app exits" — verify with `os.waitpid(pid, WNOHANG)`, never with
a driver kill that runs first.

Use when: capturing TUI behavior, slash commands, palettes, teardown
sequences, or onboarding gates for a binary you cannot read.

## Skeleton

```python
import os, pty, select, time, re, fcntl, termios, struct
pid, fd = pty.fork()
if pid == 0:
    os.execvpe(target, argv, env); os._exit(1)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', ROWS, COLS, 0, 0))
```

The child expects its terminal to answer capability queries. Auto-reply
to each, once:

```python
ANSWERS = [
 (b'\x1b]11;?\x07', b'\x1b]11;rgb:0000/0000/0000\x07'),  # OSC 11 bg
 (b'\x1b[?2027$p', b'\x1b[?2027;0$y'),                  # DECRQSS grapheme
 (b'\x1b[?2026$p', b'\x1b[?2026;1$y'),                  # DECRQSS sync
 (b'\x1b[>q',       b'\x1bP>q|XTerm(380)\x1b\\'),       # XTVERSION
 (b'\x1b[?u',       b'\x1b[?0u'),                       # kitty keyboard
 (b'\x1b[c',        b'\x1b[?62;22c'),                   # DA
]
```

`drain(t)` loops `select`/`os.read`, appends to a transcript buffer, and
writes each answer when its query first appears. `send()` writes raw
bytes (send `'\r'` for Enter, `'\x1b'` for bare Esc, `'\x03'` Ctrl+C).

## The honest-exit rule

To prove "the process exits on Ctrl+C / Esc / whatever":

```python
def alive():
    try:
        p, _ = os.waitpid(pid, os.WNOHANG)
        return p == 0
    except ChildProcessError:
        return False
```

Do NOT `os.kill(pid, 9)` before checking — a liveness check after the
driver's own SIGKILL proves nothing. Cleanup kill belongs in a
`finally` that runs only `if alive()`.

## Traps

- Unanswered capability queries stall the TUI's first paint. Answer all
  of them before asserting on screen state.
- Sending Esc inside a multi-byte sequence (`\x1b[`, `\x1b]`) is not a
  bare Esc. Send `'\x1b'` alone to test the cancel binding.
- A session that falls into a sign-in/error flow never reaches the
  surface you meant to probe. Snapshot the screen before and after each
  keystroke so you can see which surface you are actually on.
- `TERM=xterm-256color`, set `COLUMNS`/`LINES` env AND the TIOCSWINSZ
  ioctl; some frameworks read one, some the other.
