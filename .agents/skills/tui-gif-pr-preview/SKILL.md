---
name: tui-gif-pr-preview
description: "Terminal, TUI, PTY, and browser UI verification and demo recording: recording animated GIF previews via asciinema and agg without browser capture, headless DOM and rendered state verification for static UI, Bun PTY Terminal.write exact-once backpressure handling, end-to-end TUI PTY smoke testing, interactive PTY fork and honest child waitpid exit probing, PTY rawText timeout cell-diff fragmentation triage, and rendered-row caret-column live screen buffer inspection."
---

# Record a terminal demo GIF without a browser

Headless browser capture of a terminal UI can hang silently on restricted hosts. Chrome launches, frame capture never starts, and empty `vhs*` frame dirs are the only evidence. Terminal-native recording with asciinema and agg avoids the browser entirely.

## Procedure

1. Install both tools with the host overrides in place:

```sh
UV_TOOL_BIN_DIR=<repo>/node_modules/.bin uv tool install asciinema
# the agg crate on crates.io is an unrelated library, so install from git:
TMPDIR=<writable-home-dir> \
CARGO_TARGET_DIR=<writable>/cargo-target \
CARGO_BUILD_BUILD_DIR=<writable>/cargo-build \
RUSTC_WRAPPER= \
  cargo install --locked --git https://github.com/asciinema/agg
```

2. Make the demo self-driving. Wrap the production component in a script that feeds its own keystrokes on timers. A steps array of `{ keys, holdMs, perCharMs }` calls `component.handleInput()` and then triggers a full repaint. No PTY input is needed because the cast records the real renderer with real timing.

3. Honor component gates. An ask-dialog `/` filter that engages only when options overflow the body needs the rows count pinned as the tests pin it. Use `Object.defineProperty(process.stdout, "rows", { configurable: true, value: 16 })`. Otherwise the recording shows the key doing nothing.

4. Record the cast and patch its geometry:

```sh
XDG_CONFIG_HOME=<writable>/.config asciinema rec --overwrite \
  -c "bun run demo.ts --nav" out.cast
sed -i '1s/"width": 80/"width": <real-width>/' out.cast
```

Headless casts record 80x24, so patch the width to the real terminal size.

5. Render the GIF and extract a check frame:

```sh
~/.cargo/bin/agg --font-size 14 --speed 1.1 --last-frame-duration 1200 \
  --theme monokai out.cast out.gif
ffmpeg -y -v error -i out.gif -vf "select=eq(n\,<mid-frame>)" -frames:v 1 mid.png
```

6. Host the GIF without a browser session. `gh gist create` rejects binaries and GitHub user-attachments needs a browser, so push an orphan assets branch to the fork and embed via `https://raw.githubusercontent.com/<fork>/pr-assets/<name>/<path>.gif`:

```sh
git switch --orphan pr-assets/<name>
git -c core.hooksPath=/dev/null commit
```

Use the plain commit form when git-branchless panics on orphan switches. Never commit binaries into the PR branch itself because they merge into upstream history forever.

## Traps

- `~/.local/bin` symlink EACCES: install asciinema with `UV_TOOL_BIN_DIR` into the repo.
- Host env pinning `CARGO_BUILD_BUILD_DIR` into a full `/tmp` while `sccache` dies there: override `TMPDIR`, `CARGO_TARGET_DIR`, and `CARGO_BUILD_BUILD_DIR` for the install.
- `~/.config` unwritable: set `XDG_CONFIG_HOME` to a writable dir when running asciinema.
- Empty vhs frame dirs after Chrome launched: abort VHS and pivot, and do not retry env vars.
- Every cast frame identical after a keystroke: the component gated the feature (row overflow, focus, count threshold). Read the gate, and do not blame the recorder.
- Image inspection tools cannot animate GIFs: verify via a mid-frame extraction, and expect the first frame to be pre-paint blank.

## Verify

The extracted `mid.png` shows the feature engaged (focus moved, filter count visible). The embedded raw URL serves `200 image/gif`, is CORS-open, and animates inline in the PR.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | Absorbed Trigger | Reference Link |
|---|---|---|
| `skill://tui-gif-pr-preview/references/browser-verify-static-ui.md` | 'Use when proving vanilla-JS behavior in a static no-framework site after edits or subagent HTML rebuilds. Verifies t... | [skill://tui-gif-pr-preview/references/browser-verify-static-ui.md](references/browser-verify-static-ui.md) |
| `skill://tui-gif-pr-preview/references/bun-terminal-write-exact-once.md` | 'Use when a Bun PTY wrapper interprets Terminal.write() return values or adds backpressure retries: short or zero ret... | [skill://tui-gif-pr-preview/references/bun-terminal-write-exact-once.md](references/bun-terminal-write-exact-once.md) |
| `skill://tui-gif-pr-preview/references/omp-tui-pty-smoke-verification.md` | 'Use when a change to input routing, focus, the status line, slash commands, session lifecycle, or a plugin UI surfac... | [skill://tui-gif-pr-preview/references/omp-tui-pty-smoke-verification.md](references/omp-tui-pty-smoke-verification.md) |
| `skill://tui-gif-pr-preview/references/pty-tui-probe-honest-exit.md` | "Drive a terminal TUI under pty.fork, answer its capability queries, and verify child exit via waitpid — not a driver... | [skill://tui-gif-pr-preview/references/pty-tui-probe-honest-exit.md](references/pty-tui-probe-honest-exit.md) |
| `skill://tui-gif-pr-preview/references/tui-pty-rawtext-check-triage.md` | 'Use when a TUI e2e PTY waitFor(rawText.includes(...)) check times out while a file marker proves the component rende... | [skill://tui-gif-pr-preview/references/tui-pty-rawtext-check-triage.md](references/tui-pty-rawtext-check-triage.md) |
| `skill://tui-gif-pr-preview/references/tui-pty-render-verification.md` | "Verify TUI paint, cursor position, or key handling on a live PTY with pyte VT emulation; use for rendered-row or car... | [skill://tui-gif-pr-preview/references/tui-pty-render-verification.md](references/tui-pty-render-verification.md) |
