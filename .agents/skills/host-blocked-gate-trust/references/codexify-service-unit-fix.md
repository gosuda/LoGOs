---
name: codexify-service-unit-fix
description: 'Use when codexify.service shows a bad unit file setting because the generator over-quotes WorkingDirectory=, or when codexify service enable re-breaks the unit after a fix. Repair is one unquote re-verified via codexify doctor, and the regeneration trap forbids re-enabling to confirm.'
---

# Codexify service unit fix

## Symptom
`codexify service enable` fails: `Failed to start codexify.service: Unit codexify.service has a bad unit file setting.` Doctor shows `FAIL service: active=inactive; enabled=enabled`.

## Diagnosis
1. `systemd-analyze --user verify ~/.config/systemd/user/codexify.service` names the exact line. Expected: `WorkingDirectory= path is not absolute: "/home/alpha/.codexify"`.
2. Root cause: codexify's unit generator shell-quotes every value. systemd dequotes `ExecStart=` and `Environment=`, but `WorkingDirectory=` takes a raw path, so literal `"` make it non-absolute → fatal `LoadState=bad-setting`.

## Fix
Edit `~/.config/systemd/user/codexify.service`: strip quotes from `WorkingDirectory=` only. Leave `ExecStart=`/`Environment=` quoting: both are spec-legal.

```
WorkingDirectory=/home/alpha/.codexify
```

Then: `systemctl --user daemon-reload && systemd-analyze --user verify ~/.config/systemd/user/codexify.service && systemctl --user restart codexify.service`

## Verification
- `systemctl --user is-active codexify.service` → `active`.
- `codexify doctor` → expect service PASS, health now checked (no longer skipped).
- Health may read HTTP 503 for ~15-20s right after start: bridge warmup indexing 9 MCP servers. Wait and re-probe `http://127.0.0.1:3000/health` before diagnosing a real fault.

## Traps
- NEVER re-run `codexify service enable` to "confirm": it regenerates the unit and rewrites the quoted path, re-breaking it.
- The bug lives in the binary's unit generator (source not on this machine; `~/codexify` is a workspace, binary in `~/.codexify/bin`). A codexify self-update or future `service enable` re-breaks the unit: re-apply the one-line unquote. Correct generator behavior upstream: quote only ExecStart arguments, never `WorkingDirectory=`.
- Journal history (`journalctl --user -u codexify.service --no-pager`) shows the bad-setting load failures with timestamps, useful to confirm the fix timeline.
