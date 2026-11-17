---
name: windows-realpath-verbatim-prefix
description: "Use when Node path comparisons silently fail on Windows CI: realpathSync returns \\\\?\\ verbatim-prefixed paths and preserves caller casing, breaking path.relative and case-variant detection."
---

# Windows realpathSync verbatim prefix

## Symptom

Tests or guards that compare a `realpathSync` result against a `path.relative`/`startsWith` baseline pass on Linux/macOS but silently fail on Windows: the comparison never matches, so case-variant or symlink aliases escape detection.

## Root cause

Node's `fs.realpathSync` on win32 returns `\\?\`-verbatim-prefixed paths (`\\?\D:\repo\file`). `path.win32.relative` cannot relate a `\\?\`-prefixed path to an unprefixed root — it returns the absolute target unchanged, so `toPosix(relative(root, real))` yields `//?/d:/...` which matches nothing. Additionally, win32 `realpathSync` preserves the *caller's* casing rather than normalizing to on-disk case, so `DATA/A.TXT` never canonicalizes to `data/a.txt`.

## Fix

1. Strip the prefix at every `realpathSync` call site:

```typescript
function canonicalRealpath(path: string): string {
	const real = realpathSync(path);
	if (sep !== "\\") return real;
	if (real.startsWith("\\\\?\\UNC\\")) return `\\\\${real.slice(8)}`;
	if (real.startsWith("\\\\?\\")) return real.slice(4);
	return real;
}
```

2. For case-variant detection, do not trust realpath casing on win32. Probe the filesystem by file identity — create a probe file, `lstatSync` a differently-cased variant, compare `dev`+`ino` — then fold case (`toLowerCase`) on *both* sides of every path comparison (scope literals, glob patterns, entry lists) only when the probe reports folding. Case-sensitive filesystems keep byte-exact comparisons.

## Other Win32 portability traps seen in the same sweep

- TAB and LF are illegal in Win32 filenames — filter them from cross-platform filename fixtures.
- `rename` onto a nonempty directory reports `EPERM`, not `EISDIR`.
- POSIX `#!/bin/sh` shims on PATH are never executed on Windows; write a `bun.cmd`/`tool.cmd` twin and use `;` as the PATH delimiter.
- A Windows absolute path (`D:\a\...`) embedded as an ESM import specifier is invalid; wrap with `pathToFileURL(...).href`.
- `resolve(root, "/posix/abs")` on win32 yields `D:\posix\abs` (drive-qualified), not the POSIX string — compute expectations with the same `resolve` call rather than hardcoding.
