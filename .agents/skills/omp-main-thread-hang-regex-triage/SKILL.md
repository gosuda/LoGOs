---
name: omp-main-thread-hang-regex-triage
description: Use when an omp session hangs at 100% CPU with ui.loop-blocked phase=unknown; identifies a backtracking TTSR rule regex from perf frames and session texts.
---

# omp main-thread hang: regex triage

Use this procedure when an omp process is pinned at about 100% CPU, the TUI is frozen, SIGTERM does nothing, and the logs show `ui.loop-blocked` with `phase: "unknown"`. Treat the cause as unproven until a timed probe reproduces it.

## 1. Confirm that the main thread is CPU-bound

- Logs: `~/.omp/logs/omp.<date>.<pid>.log`. Timestamps use the local offset (+09:00), but session JSONL timestamps are UTC.
- When `cpuMs ~= blockedMs` in a `ui.loop-blocked` event, the main thread was busy running code. It was not waiting on I/O.
- Run `perf record -F 499 -g -t <main tid> -- sleep 3`, then `perf script -F ip,dso`. If about 99% of samples fall in `[anon:JSJITCode]`, the thread is running JIT-compiled JavaScript or a regex.

## 2. Find out which RegExp API is running

The bun binary is stripped, ptrace is blocked (Yama scope 1), and Bun 1.4.4 rejects `BUN_JSC_logJITCodeForPerf`. Compare native frames instead:

- Write small Bun scripts that loop on an exponential regex through `test`, `exec`, `search`, `match`, `replace`, `split`, and `matchAll`. Warm each one first with about 400k fast calls, so it reaches the same JIT tier as a long-running session.
- Profile each script and compare its top three native frames with those of the hung process.
- On bun 1.4.4 x64, warmed `RegExp.prototype.test` gives `1f80084 <- 26523bc <- 2652120`. TTSR calls `condition.test(text)` in `export/ttsr.ts`.

A matching stack names the API. It does not name the regex or the input. Say so in every report.

## 3. Find the slow condition and the text that triggers it

- A hung `test` call never returns, so it never logs a TTSR match. When the log shows 0 TTSR matches, TTSR is still a suspect.
- Collect strings of 800 or more characters from the last entries of the main session JSONL and of the subagent JSONLs that changed just before the block. Include assistant text, thinking, and each `toolCall` argument.
- Run the user's rule conditions against each string in a child process that you can kill. Load the rules with `discoverRuleFromMarkdown`, compile them with `compileRuleCondition`, and use `Bun.spawnSync({ timeout: 4000, killSignal: "SIGKILL" })`. The child prints `S<i>` before it tests condition i. When the child times out, the last `S<i>` it printed names the culprit.
- Do not trust an in-process timer for this. `Worker.terminate()` does not stop a running regex.
- To link a culprit to a block, check that the block started within seconds after the matching text was saved.
- Time growing prefixes of the text (36, 40, 44 lines, and so on). Exponential growth confirms the cause.

## 4. Known culprit shape and how to fix a rule

Backtracking on indented-line loops: `(?:\1[ \t]+[^\n]*\n|[ \t]*\n)*?`. Here `[ \t]+[^\n]*` can split the indentation of each line in many ways, so cost grows about 5 times per extra line.

To make the rule linear, change the line body to `\1[ \t]+[^ \t\n][^\n]*\n|[ \t]*\n`. Back up `~/.omp/agent/rules/` first. Then compare the old and new pattern on many random inputs: the match results must be identical. Running sessions keep the old rules until they restart.

## 5. Unsticking a hung session

Ask the user before you kill a process. `kill -9 <pid>` is required because SIGTERM is ignored. Then run `omp -c` to resume. Messages are saved one by one, so only the message in flight is lost.

## Upstream references

- can1357/oh-my-pi issue #19360 and draft PR #19362 move backtracking user conditions into a child process that is killed after 500 ms.
- Issue #5372 is the broader wedge tracker. Secret obfuscation is a separate cause recorded there.
- CONTRIBUTING requires at least one sentence in the PR body written by the user, and says not to open an issue for work you are about to submit.
