---
name: omp-tui-pty-smoke-verification
description: 'Use when a change to input routing, focus, the status line, slash commands, session lifecycle, or a plugin UI surface needs end-to-end TUI proof: drive a real PTY under `hub`, check the stale-install hardlink trap first, grep one distinctive token.'
---

# TUI smoke verification through a real PTY

## Procedure

1. Create a scratch repo: `git init /tmp/omp-<feature>-smoke` with one trivial `package.json` (gives the model something to read).
2. Pin background writers off or the digest and purity checks flake: write `.omp/config.yml` in the scratch repo with `advisor.enabled: false`, `compaction.idleEnabled: false`, and `autolearn.enabled: false`. All three are default-off keys that the user's global config turns on. Set `PI_NO_TITLE=1` in the env.
3. Launch under `hub`, never bash: run `hub start` with `application: "bun"` and `args: ["run", "/abs/path/to/packages/coding-agent/src/cli.ts"]`. Use the absolute cli path and set `cwd` to the scratch repo, with `PI_NO_TITLE=1` in the env. Name it (`side-smoke`). Do not pass a readiness regex with `(?i)` because it is unsupported. Wait with a simple pattern like `Opus` or poll `hub logs`.

## Driving

- Send text with `hub send`, wait on output with `hub wait` plus `pattern`, and read frames with `hub logs`.
- Autocomplete trap: a slash command with subcommands (e.g. `/side end`) can stick in the composer with the completion dropdown open. Enter then accepts the completion instead of submitting. Symptom: the wait times out and logs show the command unsubmitted with the dropdown. Fix: send one more ENTER (keys: `["ENTER"]`).
- Status-line identity: `(sub)` in the bar is the subscription-billing marker, not a subagent indicator.
- Real turns cost real API calls, so use trivial questions (`what is 2+2?`, `read package.json`).

## Invariant checks (after the feature's destroy path)

- Parent session files live at `~/.omp/agent/sessions/<sanitized-cwd>/<timestamp>_<id>.jsonl` (not `~/.omp/sessions`). Artifact dir equals the file name minus `.jsonl`.
- Strongest: sha256 the parent file before the feature and compare after (byte-identical).
- Weaker but valid: grep the parent jsonl for feature content (must be 0) and `find` for leftover feature files (must be 0).
- Stop the TUI with `hub stop` when done.

## Traps

- Session pollution: the session-storage default dir is the real user store. Any test or smoke writing sessions must pass an explicit `sessionDir`, or it pollutes `~/.omp/agent/sessions`.
- Ambiguous wait pattern: `hub wait` matches ANY line including refusals, so when two outcomes share a substring, read `hub logs` to confirm which appeared.
- Stale state: verify PR or body state with fresh fetches, never stale files or advisor claims.

## Verify

The feature works in the live PTY session, with input, output, and status line observed through `hub logs`. The parent session file is byte-identical or feature-content-free after the feature's destroy path. `hub stop` ran afterward.

## Plugin surface mode

When the change under proof is a plugin surface (a status line, widget, header, notification, or anything gated on `ctx.hasUI`), the same launch-and-drive spine gains a plugin-surface assertion target: unit tests cannot prove the host renders it, only a real TUI render can.

1. Check for a stale install before every run, because `omp plugin install <path>` hardlinks the source tree into `~/.omp/plugins/node_modules/<pkg>` and any editor write of a new inode freezes the copy at install time, so a same-name install shadows `--plugin-dir`.

   ```bash
   ls -ld ~/.omp/plugins/node_modules/<pkg>          # a real dir = stale copy; a symlink = fine
   grep -c <new-symbol> ~/.omp/plugins/node_modules/<pkg>/src/index.ts   # 0 = stale
   ```

2. Repoint the install at the working tree when the check shows a real directory. Plain `link` fails with `EISDIR: illegal operation on a directory, unlink` while a directory install occupies the slot, so uninstall first:

   ```bash
   omp plugin uninstall <pkg>
   omp plugin link /abs/path/to/repo
   ls -ld ~/.omp/plugins/node_modules/<pkg>          # now a symlink
   ```

   After linking, edits take effect on the next omp start with no reinstall.

3. Launch with a model that triggers the plugin path: `hub start` with `application: "omp"`, `args: ["--model", "<model-that-triggers-your-path>"]`, `cwd: "/tmp"`, `pty: true`, the plugin's env var, and a readiness log pattern (for example `╭`, timeout 90).

4. Send one short prompt, wait about 25 seconds for the turn, and grep the logs for the narrowest distinctive token first. TUI redraws fragment text across cell updates, so a multi-word grep can miss rendered content; a single glyph (for example `●|○`) beats a phrase. A total miss on both a glyph and a phrase means the code did not run, and the stale install is suspect before the host.

5. Drive the negative branch too, usually a second session on a model that takes the other path, and confirm the opposite output. One passing render is half a proof. Stop each session when done.

6. Isolate "plugin not loaded" from "UI not rendering" with `omp -p "..."`: print mode runs with `ctx.hasUI === false`, so it proves loading, not UI. Ask the model to echo a heading it would only see after injection.

Verify: the pane shows the new behavior on the positive path and the opposite output on the negative path, and `ls -ld ~/.omp/plugins/node_modules/<pkg>` shows a symlink to the working tree.
