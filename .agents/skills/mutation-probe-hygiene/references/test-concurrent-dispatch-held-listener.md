---
name: test-concurrent-dispatch-held-listener
description: 'Use when testing a busy/concurrency guard in an Eio server whose turn blocks on a provider call: hold the turn with an accept-never-reply TCP listener, pin the rejection message not just the code, escape with a cancel notification, and mutation-probe the guard.'
---

# Testing a concurrent-dispatch busy guard in an Eio server

Recipe proven in reed's ACP suite (test_acp.ml, "concurrent prompt is rejected").

## The problem

A dispatch-level guard (`session.busy -> reject`) is only observable while a
turn is genuinely in flight. A dead provider fails the turn too fast; the
second request then sees `busy = false` and the guard never fires.

## The recipe

1. Hold the first turn: bind a `Unix.socket` listener on loopback port 0,
   `listen` but never `accept`. Point the provider `base_url` at
   `http://localhost:<port>` (NOT `127.0.0.1`: IP literals may fail the
   transport's host validation with "invalid host name"). The connect succeeds,
   the HTTP write succeeds, the read blocks forever: `busy` stays set.
2. Isolate ambient state: `Unix.putenv "XDG_DATA_HOME" <fresh tmpdir>` and a
   dummy `api_key_env`, or `session/new` fails on "journal already exists" from
   a prior run or the user's real data dir.
3. Pin the message, not the code: the colliding second turn also answers
   -32000 ("turn failed"), so asserting only the error code is a false
   positive. Assert `message = "turn already running"`.
4. Escape deterministically: append a `session/cancel` notification after
   the second prompt. `Runtime.cancel` fails the op switch and unwinds the
   blocked read, so `serve` exits at EOF instead of hanging the suite. Without
   it the test hangs (dune has no per-test timeout).
5. Mutation-probe: neuter the guard (`when session.busy && false`), expect
   RED on the pinned message, restore, md5-verify.

## Traps hit while building it

- `Unix.putenv` leaks: restore or use a unique env name per test.
- A first failing run can leave a journal in the user's real
  `~/.local/share/rd`, so always scope XDG_DATA_HOME before the first run.
- Synchronous-busy vs fork-set busy is a TOCTOU: the guard check runs on the
  dispatch thread before the forked fiber sets the flag. If the test goes RED
  with the guard present, that is the product bug (set busy in `proceed`
  before `Fiber.fork`), not test flakiness.
- A green run proves one scheduler interleaving; the probe is what makes the
  test load-bearing.
