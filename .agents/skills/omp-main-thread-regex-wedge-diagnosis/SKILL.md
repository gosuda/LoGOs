---
name: omp-main-thread-regex-wedge-diagnosis
description: Use when an omp session is pinned at 100% CPU with ui.loop-blocked phase=unknown and the stack is anonymous JIT code; identifies RegExp.test wedges and the TTSR rule behind them.
---

# Diagnose an omp main-thread regex wedge

## Symptom
- `ui.loop-blocked` with `phase: "unknown"` and `cpuMs ~= blockedMs` in `~/.omp/logs/omp.*.log`.
- Process in state R at about 100% CPU. SIGTERM does nothing.
- `perf record -g -t <main tid> -- sleep 3` puts more than 99% of samples in `[anon:JSJITCode]`.

## Identify the RegExp API without JS symbols
Bun is stripped, `BUN_JSC_logJITCodeForPerf` is rejected, and ptrace_scope=1 blocks gdb. Compare native frames instead:
1. Write a script that warms one call form (`re.test`, `exec`, `search`, `match`, `replace`, `split`) about 400k times on short input, then runs a catastrophic pattern.
2. `perf record -g` the script and print the top 3 native frames with `perf script -F ip,dso`.
3. Match against the hung process. The frame sets differ for each API and are stable for one bun build. On Bun 1.4.4 the warmed `RegExp.prototype.test` was `1f80084 <- 26523bc <- 2652120`.
4. A match with `.test` points at TTSR (`StreamBuffer` timing via `condition.test`), not at the secret obfuscation (`replace`).

## Find the rule and the input
- Collect strings of 800 characters or more from the last 400 JSONL lines of each session file active at the hang time: text, thinking, tool-call args, and the JSON of each tool call.
- Run every compiled user condition (`compileRuleCondition`, `discoverRuleFromMarkdown`) against each string in a `Bun.spawnSync` child that has a SIGKILL timeout. The child prints `S<i>` before each condition, so a kill names the culprit.
- Measure the cost curve on line prefixes. Exponential growth per added line confirms catastrophic backtracking.
- Typical culprit: `(?:\1[ \t]+[^\n]*\n|[ \t]*\n)*`. Fix: require a non-blank first character (`[ \t]+[^ \t\n][^\n]*`). Before replacing the rule, prove equivalence with a random differential test.

## Proof rules
- A slow rule on saved input that came before a block is a likely cause, not proof. Say "proven" only when the timing and the input together reproduce the block length.
- `Worker.terminate()` does not stop a running regex. Only a child process kill bounds it.
- Patched rule files take effect only in new sessions. To stop a hung session: `kill -9 <pid>`, then `omp -c`.

## Upstream state (can1357/oh-my-pi)
- Issue #19360 and PR #19362: a killable child for backtrack-prone user TTSR conditions.
- #5372: wedge reports from many users. #9125: loop sentinel.
- CONTRIBUTING requires at least one sentence in the PR body written by the human, and a human review of every changed file.
