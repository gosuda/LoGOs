---
name: stale-tmpdir-mktemp-guard
description: "Use when a tool's launcher dies with \"mktemp: failed to create directory\" after its TMPDIR was deleted, or when wrapping launchers so a stale/unset TMPDIR can't break them: normalize TMPDIR to a guaranteed-writable dir before exec."
---

Java/JVM-style launchers (apalache-mc, quint's apalache server) run `mktemp -d -t PREFIX` inside `$TMPDIR`. If TMPDIR was exported earlier and later deleted, or is unset where the script falls back to `$(pwd)/tmp`, the launcher dies before doing work. Symptom: `mktemp: failed to create directory via template '<dir>/SANYXXXXXXXXXX': No such file or directory`.

Guard in a wrapper (not the dist script, which is a release artifact):

```bash
REAL=/abs/path/to/real-launcher
if [ -z "${TMPDIR:-}" ] || [ ! -d "$TMPDIR" ] || [ ! -w "$TMPDIR" ]; then
    TMPDIR="${HOME}/tmp/<tool>-tmp"; mkdir -p "$TMPDIR"
fi
export TMPDIR
exec "$REAL" "$@"
```

Checks to run after installing such a wrapper:

```bash
env TMPDIR=/nonexistent <tool> version      # stale dir
env -u TMPDIR <tool> version               # unset
env TMPDIR=/nonexistent <tool> <real-work> # end-to-end through the guard
```

Do NOT bake a fixed TMPDIR into the environment; only repair the variable when it is missing, gone, or unwritable.
