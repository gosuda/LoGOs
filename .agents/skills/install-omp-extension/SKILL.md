---
name: install-omp-extension
description: "Use when installing a standalone omp extension or hook that is not part of a packaged plugin artifact. Also covers adding a coding-agent harness or provider to Traycer."
---

# Install an omp extension for the current user

An installable omp extension is a single default-export hook factory `.ts` file that omp discovers at session start.

## Procedure

1. Confirm `omp` is on PATH with `command -v omp && omp --version`. Confirm any runtime the extension requires is on PATH too, for example `codex exec` for codex-reflector. The repo README names its requirements.
2. Pick the discovery surface. omp auto-discovers `*.ts` at session startup in `~/.omp/agent/extensions/` (user) or `<repo>/.omp/extensions/` (project), and in `~/.omp/hooks/` or `<repo>/.omp/hooks/` for hooks. A repo declaring `omp.extensions` in `package.json` is an extension, so it goes in the extensions dir. `omp -e <repo>` loads per invocation only and is not a persistent install.
3. Prove the file is standalone before copying. An extension installs as one file only when it imports nothing relative from the repo. Node built-ins are fine, and `import type ... from "@oh-my-pi/pi-coding-agent/..."` is type-only and erased at runtime, so the lone `.ts` stays self-contained. Scan the module with `^\s*(import|require\()` and confirm only `node:*` and `import type` lines remain.
4. Copy by default, and symlink only when the install must track the checkout. `mkdir -p ~/.omp/agent/extensions`, then `cp "$(pwd)/omp/<module>.ts" ~/.omp/agent/extensions/<module>.ts`. Copy means repo edits do not propagate, so re-copy to update. Ask when the user did not choose, because the two surfaces differ in update behavior. Confirm the copy with `cmp "$(pwd)/omp/<module>.ts" ~/.omp/agent/extensions/<module>.ts && echo IDENTICAL` (or `sha256sum` both).
5. Smoke-test the installed file under `bun`:

```sh
bun -e 'const m = await import(process.env.HOME + "/.omp/agent/extensions/<module>.ts"); if (typeof m.default !== "function") process.exit(1); console.log("OK hook factory")'
```

The type-only `@oh-my-pi` import is erased at runtime, so the installed file loads standalone.

## Traps

- `omp plugin list` shows only installed plugin packages, not auto-discovered extensions in the extensions dir. Confirm discovery from the README and from working sibling `.ts` files in the same dir.
- The install is per user account (`~/.omp/agent`), not OS-wide. omp documents no system-level extension dir.
- Many extensions ship a kill switch env var such as `CODEX_REFLECTOR_ENABLED=0`. Mention it when reporting the install.
- Overlapping siblings already in the dir, for example two codex reviewers, would double work. Flag them, do not auto-remove.

## Verify

The smoke test prints `OK hook factory` and exits 0, and `cmp` reported `IDENTICAL` for the copied file.

## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://install-omp-extension/references/add-omp-builtin-tool.md` | Use when adding a first-party built-in tool to oh-my-pi `packages/coding-agent/src/tools/` (BUILTIN_TOOLS wiring, nat... | [skill://install-omp-extension/references/add-omp-builtin-tool.md](references/add-omp-builtin-tool.md) |
| `skill://install-omp-extension/references/oh-my-pi-plugin-morph-development.md` | Use when developing, verifying, committing, releasing, or updating routing guidance in `~/odin/oh-my-pi-plugin-morph`... | [skill://install-omp-extension/references/oh-my-pi-plugin-morph-development.md](references/oh-my-pi-plugin-morph-development.md) |
| `skill://install-omp-extension/references/omp-muse-code-plugin-workflow.md` | Use when working on `~/odin/oh-my-pi-plugin-muse-code` (Meta Muse Code provider plugin): live-verified wire contract ... | [skill://install-omp-extension/references/omp-muse-code-plugin-workflow.md](references/omp-muse-code-plugin-workflow.md) |
| `skill://install-omp-extension/references/omp-plugin-import-sidecar.md` | Use when making an oh-my-pi plugin start fast by emitting a hash-bound `.omp-imports.json` sidecar next to the prebui... | [skill://install-omp-extension/references/omp-plugin-import-sidecar.md](references/omp-plugin-import-sidecar.md) |
| `skill://install-omp-extension/references/omp-plugin-manifest-gated-tools.md` | Use when adding optional TUI-toggleable tools to an oh-my-pi plugin through `omp.settings` in package.json, gating `r... | [skill://install-omp-extension/references/omp-plugin-manifest-gated-tools.md](references/omp-plugin-manifest-gated-tools.md) |
| `skill://install-omp-extension/references/omp-provider-plugin-compiled-marketplace-proof.md` | Use when verifying an omp provider or OAuth plugin end to end through a released compiled binary and a clean `HOME` p... | [skill://install-omp-extension/references/omp-provider-plugin-compiled-marketplace-proof.md](references/omp-provider-plugin-compiled-marketplace-proof.md) |
| `skill://install-omp-extension/references/omp-provider-plugin-gotchas.md` | Use when building an omp custom-API streamSimple provider with wrapped fetch, AuthStorage rotation, or OAuth paste-co... | [skill://install-omp-extension/references/omp-provider-plugin-gotchas.md](references/omp-provider-plugin-gotchas.md) |
| `skill://install-omp-extension/references/verify-omp-plugin-package-artifacts.md` | Use when an omp plugin publishes a generated `dist` entrypoint or a staged native addon that stale or development art... | [skill://install-omp-extension/references/verify-omp-plugin-package-artifacts.md](references/verify-omp-plugin-package-artifacts.md) |

## Absorbed situations

- traycer-add-coding-agent-harness (references/traycer-add-coding-agent-harness.md): Use when adding a coding-agent harness or provider to Traycer (`traycerai/traycer` protocol plus gui-app), including freezing the live protocol major, guarded compat schemas, provider maps, and the version-line TUI trap. Not for building a coding agent outside the Traycer host.
