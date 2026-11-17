---
name: execute-byte-exact-plan-literals
description: 'Use when an approved plan mandates byte-for-byte literals across carriers or a `GONE` assertion conflicts with the mandated text. Extract by line index, assert equality on the first edited file before any fan-out, and match whole lines. Not for propagating a text block across carriers without escape corruption: use propagate-doctrine-block-without-escape-corruption.'
---

# Executing byte-exact plan literals

A plan that says to reproduce text byte-for-byte is a contract. The rendered plan view elides, truncates, and reflows long lines. A literal retyped from it reads correctly, passes review by eye, and carries a dropped flag into every downstream carrier before anyone notices.

## Procedure

1. Extract each mandated literal mechanically, never from memory or the rendered view:

```python
from pathlib import Path
plan = Path(PLAN_PATH).read_text().splitlines()
DIRECTIVE = plan[65]   # 0-indexed; the fenced literal's line
RIP_ENTRY = plan[71]
```

2. When the terminal is the only reader, use the `:raw` suffix such as `path:63-74:raw` so nothing is elided.
3. Assert byte equality on the first edited file before any sync, codegen, or cascade step fans it out:

```python
canon = Path(TARGET).read_text().splitlines()
print("line31==BANNED:", canon[30] == BANNED)
print("line32==DIRECTIVE:", canon[31] == DIRECTIVE)
```

   A generator that copies the canonical into N tails faithfully copies a wrong canonical N times. Assert first, generate second.
4. Write the proof script against plan literals, not against the edit. Match whole lines, because a substring or `in` check passes on a self-consistently wrong line and proves nothing:

```python
fail = []
def check(ok, msg):
    if not ok: fail.append(msg)

for p in CARRIERS:
    lines = p.read_text().splitlines()
    idx = [i for i, l in enumerate(lines) if l == DIRECTIVE]
    check(len(idx) == 1, f"{p}: whole-line count {len(idx)}")
```

5. Check each `GONE` assertion for collision with the plan's own mandated text before running it. A plan can demand a string appear nowhere while its own literal contains that string. Example: `git rip` must appear nowhere beside a directive stating `git rip` is not a command. Fix the assertion, never the literal: take the faithful reading such as no line instructs running it, then filter:

```python
stray = [l for l in grep_output.splitlines()
         if l.split(":", 2)[-1] != DIRECTIVE]
check(not stray, f"present outside directive: {stray}")
```

6. Report a defective assertion or an unreachable plan fact in the final summary. Silently satisfying a broken assertion by weakening the literal is the worst outcome.
7. Sweep tree-wide appears-nowhere claims past tracked files. `git grep` searches tracked files only, so also run the `grep` tool with `gitignore: false` over untracked and ignored files.
8. Re-run every command the plan cites as proof instead of trusting it. Plan ground facts are measurements someone took earlier, and flags and CLI behavior drift. One plan claimed `rip --graveyard` prints the graveyard path, but the flag requires a value and exits 2. Derive the fact from a command that works and report the correction.

## Traps

- The retyped line reads correctly and passes review by eye: the rendered view elides and reflows, so the damage reaches every downstream carrier silently.
- A substring match proves nothing: a self-consistently wrong line passes an `in` check.
- Weakening the literal to satisfy a broken assertion hides a plan defect: fix the assertion and report it instead.

## Verify

Byte equality holds on the first edited file. The whole-line proof script passes against the plan literals. Every `GONE` assertion reports zero hits outside the mandated text. Every plan-cited command was re-run, and the final summary names plan defects.
