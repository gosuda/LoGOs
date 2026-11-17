---
name: claude-home-pre-commit-via-prek
description: 'Use when running the pre-commit gate in ~/.claude (or a sibling repo) and pre-commit dies with PermissionError on ~/.local/share/virtualenv/.../pip-*.lock while building its hook environment: run the same config with prek instead.'
---

# Pre-commit gate in ~/.claude via prek

## Symptom

`pre-commit run --files ...` in `/home/alpha/.claude` fails before any hook runs:

```
An unexpected error has occurred: CalledProcessError: command: ('/usr/bin/python3', '-mvirtualenv', ...)
PermissionError: [Errno 13] Permission denied: '/home/alpha/.local/share/virtualenv/wheel/3.14/image/1/CopyPipInstall/pip-*.lock'
```

Cause: the harness write jail blocks `~/.local/share/virtualenv`, so pre-commit cannot build the Python env for `pre-commit/pre-commit-hooks`. The files were not checked. This is an environment failure, not a gate failure.

## Fix

Run the same `.pre-commit-config.yaml` with `prek` (installed at `/home/linuxbrew/.linuxbrew/bin/prek`). It does not need the virtualenv seeder:

```bash
cd /home/alpha/.claude
prek run --files <changed files...>; echo "exit=$?"
```

Expected hooks: trim trailing whitespace, check json, mixed line ending, fix utf-8 byte order marker. Exit 0 means the gate passed.

Done when: `prek` exits 0 on every file you will stage. Report in the handoff that pre-commit was blocked by the sandbox and prek ran the same hooks.

## Notes

- These hooks check each file on its own, so one `prek` run over all changed files covers every commit group.
- `.git/hooks/pre-commit` is not installed in this repo, so `git commit` does not run the gate. Run it yourself before staging.
- For the plugin submodule `~/.claude/claude`, the voice gate is separate: `python3 scripts/check-voice.py <file>`.
- Do not change pre-commit's cache or virtualenv paths to get around the jail. prek is the supported route.
