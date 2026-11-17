---
name: ghidra-headless-on-write-jailed-host
description: 'Use when running snap Ghidra analyzeHeadless from the write-jailed omp harness. Covers the XDG_CONFIG_HOME redirect, JDK 21 pin, dot-path and image-base traps, FDE function seeding for stripped Rust binaries, liveness checks, and collect-artifacts traps.'
---

# Ghidra headless on this write-jailed host

Running analyzeHeadless (snap install) from the omp harness on this workstation.

## Failure signatures

- `Error: analyzeHeadless not found in PATH`: snap only exposes `ghidra`/`ghidraRun`; the real binary is `/snap/ghidra/current/ghidra/support/analyzeHeadless`.
- `Unable to prompt user for JDK path, no TTY detected`: two distinct root causes, both misleading:
  1. Ghidra's config dir cannot be created: LaunchSupport saves the discovered JDK under `~/.config/ghidra/ghidra_<version>_PUBLIC`, and the session write-jail blocks home-dir writes (parent dir alpha-owned, mkdir still EACCES; do not chase permissions/ACLs).
  2. JDK version mismatch: `java` on PATH is Homebrew 27, outside Ghidra's supported range (Ghidra 12.1.2 wants **exactly 21**: `application.java.min=21`, `application.java.max=` empty but 25 is rejected as unsupported); LaunchSupport then falls into the prompt branch. The "unsupported java version" WARNING can also fire when the config-dir save fails first; fix XDG first, then judge the JDK message.
- `Path element starting with '.' is not permitted`: the project directory path may not contain dot-prefixed elements (`.ghidra-proj` fails); use `ghidra-proj`.
- `JAVA_HOME` must be the JDK **home** dir (`/usr/lib/jvm/java-21-openjdk-amd64`), not a `bin/java` path. Snap confinement cannot see the Homebrew JDK even when `java` resolves on PATH.

## Working recipe

```sh
mkdir -p /home/alpha/.cache/ghidra-xdg
XDG_CONFIG_HOME=/home/alpha/.cache/ghidra-xdg \
JAVA_HOME=/usr/lib/jvm/java-21-openjdk-amd64 \
PATH=/snap/ghidra/current/ghidra/support:$PATH \
GHIDRA_HEADLESS_MAXMEM=48G \
  /snap/ghidra/current/ghidra/support/analyzeHeadless <projdir> <projname> \
    -import <target> -scriptPath "<dir1>;<dir2>" \
    -preScript <Pre.java> <args> -postScript <Post.java> <args> \
    -log <log> -analysisTimeoutPerFile <secs>
```

- Redirect `XDG_CONFIG_HOME` into `~/.cache` (jail-permitted).
- Raise `GHIDRA_HEADLESS_MAXMEM` (default 2G) for large binaries; 48G worked for a 184 MB binary.
- Raise `-analysisTimeoutPerFile` (skill default 1800 truncates big analyses; 21600 used for 113 MB .text).
- Omit `-deleteProject` to keep the project for `-process` re-runs.
- `ghidra-job.sh start` daemonizes: launcher exit 0 only means spawn; confirm with `ghidra-job.sh status` (`PROCESS_ALIVE: yes`, `RUNNER_HEARTBEAT_AGE_SECONDS` fresh). A 184 MB stripped binary spends ~25+ min in auto-analysis with `STATE: launching` and zero function progress; heartbeats, not state, prove liveness.
- GhidraScript `println` goes to stdout, which is block-buffered through pipes, so progress lines are invisible mid-run. Liveness = log mtime + java CPU; real progress evidence = status.txt/summary.txt appearing at export phase.

## Stripped Rust binaries: seed FDE function starts

Ghidra flow analysis on a stripped Rust binary merges megabytes into mega-functions (found 1,500 of 175,452 FDE starts; one "function" spanned 0x59b0d0→0xad4c53d). Fix: a preScript that calls `createFunction` at every `.eh_frame` FDE start BEFORE analysis. Traps:

- Ghidra rebases PIE images (observed +0x100000: ELF .init 0x444000 → Ghidra 0x544000 `_DT_INIT`). Translate: `toAddr(currentProgram.getImageBase().getOffset() + vaddr)`. Probe first with ~5 known addrs and `-noanalysis`: `existing=1` on a known function proves the offset.
- Expect floods of `LSDACallSiteTable` / `ClearFlowAndRepairCmd` errors during seeding. They are normal; FDE starts include landing pads and overlap repairs.
- Working preScript: `devin-reverse-output/decompiled/ghidra/scripts/DefineFunctionsFromFile.java` (reads hex-addr file, adds imageBase, `createFunction(a, null)`).

## collect-artifacts.sh traps (rust-reverse-engineering skill)

- `set -euo pipefail` + `sed ... 2>/dev/null | head -1` on absent ghidra status files: sed's exit 2 propagates past the silenced stderr and kills the script after disassembly completes (1.4 GB `disassembly.txt` written, no `reports/summary.md`). Workaround: pre-create empty `status.txt`, `runner-status.txt`, `summary.txt`, `warning-summary.txt` in `<out>/decompiled/ghidra/`, then rerun with `--no-disasm` (and `--no-ghidra` if the export runs separately via `ghidra-job.sh`).
- `--ghidra-timeout SEC` is per-function decompile timeout (default 60), not a total budget; cap with `--ghidra-max-functions N` for detached runs.
- Pass `-o <dir>` explicitly; default `<stem>-reverse-output` lands at repo root; keep it gitignored or under `.references/`.
- After the export completes, rerun the collector with `--no-disasm --no-ghidra` to rewrite `reports/summary.md` with the real pseudocode counts (the template's `skipped` label under `--no-ghidra` is cosmetic; the `Ghidra pseudocode files: N` line is the truth).
