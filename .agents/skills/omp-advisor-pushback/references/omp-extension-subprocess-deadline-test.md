---
name: omp-extension-subprocess-deadline-test
description: 'Use when writing bun tests for an oh-my-pi extension that shells out to a subprocess. Covers the 30s `EXTENSION_HANDLER_TIMEOUT_MS` fail-open deadline, the hanging and returning `codex` fakes, and per-route signal coverage. Not for TUI smoke verification: use omp-tui-pty-smoke-verification.'
---

# Test extension subprocess deadlines in bun

oh-my-pi enforces `EXTENSION_HANDLER_TIMEOUT_MS` at 30_000ms with `Promise.race` and does not abort the handler. An extension that shells out must bound each call with its own `AbortController` deadline below 30s and drive its own SIGKILL. The recipe comes from the `codex-reflector` extension and applies to any extension under test, so an unbounded call fails with `Extension "..." error: handler timed out after 30000ms` plus an orphaned child.

## Procedure

1. Export `testSetBudgetMs(ms)` as an injectable seam that mutates the deadline's default budget variable, mirroring `testSetExtensionHandlerTimeoutMs`. Shrink the budget to 100-300ms in the test and restore it in `finally`. The seam lets a test fire the real deadline instead of waiting 30s.
2. Fake the subprocess on `PATH`. Create the fake with `mkdtempSync`, write an executable `codex` that logs `$$` before `exec sleep 30`, then `chmodSync(fake, 0o755)` and prepend the directory to `process.env.PATH`. Restore `PATH` and run `rmSync(binDir, { recursive, force })` in `finally`. Use `exec` so SIGKILL hits `sleep` directly and no orphaned grandchild survives.

   ```sh
   #!/bin/sh
   echo $$ >> "<binDir>/invoked.log"
   exec sleep 30
   ```

3. Drive the real handler. Stub `pi` so its `on(name, fn)` stores handlers in a `Map`, then call `codexReflector(pi)` and fetch the route with `handlers.get(route)`. Invoke it with a route-valid event and a minimal ctx `{ cwd: ".", hasUI: false, ui: { notify(){} } }` cast `as unknown as Parameters<...>`.
4. Assert fail-open: `result === undefined` and `elapsed < 5_000`. This proves the deadline fired rather than the 25s `CODEX_TIMEOUT`.
5. Assert the fake actually spawned with `existsSync(invokeLog)`. Without this check a mis-shaped event short-circuits to `undefined` before spawning and the test false-passes.
6. Assert the kill: read each logged PID and `await waitForPidGone(pid, 4_000)`, a bounded poll of `process.kill(pid, 0)` where the catch means ESRCH and the process is gone. Poll rather than check once, because the abort promise resolves on `finish(false)` before `close` and the child briefly lingers. The PID recorded before `exec` identifies the post-exec process.
7. Set the per-test timeout to `15_000` as the third argument to `test`. A dropped-signal regression then fails loudly on the real timeout instead of hanging the suite.

## Per-route signal threading

- The post-spawn abort handling lives inside `if (extraSignal) { ... }` in `invokeCodex`.
- A route that drops `signal` from `invokeCodex(..., signal)` gets `extraSignal === undefined`, so neither the early-abort guard nor the post-spawn SIGKILL runs. The child then blocks on `CODEX_TIMEOUT`.
- Every route with its own `invokeCodex(..., signal)` call needs its own hanging-subprocess test, table-driven across routes.
- A test where the deadline fires regardless of routing does not prove threading, because only an event that reaches `invokeCodex` exercises the guard.
- The indirect path (a prompt builder calling `matryoshkaCompact`) needs a large-input case with content above `MAX_COMPACT_CHARS`.

## Returning-verdict fake

1. Write the verdict to the `-o <outPath>` file, never stdout. `invokeCodex` spawns with `stdio: ["pipe", "ignore", "ignore"]` and reads the file after exit, so a stdout echo yields `raw === ""`, which parses as UNCERTAIN and makes the test tautological.
2. Parse the arguments for `-o`, write the verdict there, and `exit 0`. The close code is then 0 with a null signal, so the run counts as the success path. No deadline shrinking is needed for this fake.

   ```sh
   #!/bin/sh
   out=""
   while [ $# -gt 0 ]; do
     case "$1" in -o) out="$2"; shift 2 ;; *) shift ;; esac
   done
   [ -n "$out" ] && printf '%s\n' "PASS" > "$out"
   exit 0
   ```

3. Build the script in a TS template literal, where `${...}` interpolates and `$#`, `$1`, `$2`, `$out` stay literal shell. Embed the verdict via `${JSON.stringify(verdict)}` so a spaced verdict such as `FAIL: missing guard` stays one shell argument.
4. Spy on `pi.sendMessage` by making the stub push to a `sendMessageCalls` array, and table-drive PASS / UNCERTAIN / FAIL. Non-FAIL settles with `result === undefined`, FAIL blocks with `result.decision === "block"` where the reason contains the output, and `sendMessageCalls.length === 0` in every case.
5. Keep the zero-injection assertion in every verdict case. `sendMessage` injects a conversation message, so the agent re-stops and loops every PASS to the continuation cap, and even `triggerTurn:false` does not help. Settle through `notifyUI` (non-conversation), never `sendMessage`.
6. Assert settles, blocks, and no injection, not whether `notifyUI` fired, because that is a display choice rather than a contract.

## Traps

- Budget too small: the deadline fires before the spawn, the invocation log stays empty, and the test fails machine-dependently. Keep the budget above the fake's spawn-plus-log time and far below the real timeout, about 300ms.
- Tautological returning fake: the fake echoed to stdout instead of writing the `-o` file. Read `invokeCodex`'s `stdio` and result-read path before writing a returning fake.
- Leak check matching the wrapper: `pgrep -af "sleep 30"` can match the test command line. Verify with `pgrep -x sleep` plus parent attribution via `ps -o ppid,args`. Allow about 1s of reaping grace before asserting no leak, because a SIGKILLed child can be momentarily unreaped.
- Stray sibling leak: concurrent subagents or CI may run in an isolated checkout. A `sleep 30` parented to a different bun is not this tree's leak.

## Verify

Remove one route's `signal` argument and confirm its hanging-subprocess test fails. Restore it and confirm the test passes. Confirm `pgrep -x sleep` shows no surviving children after the suite.
