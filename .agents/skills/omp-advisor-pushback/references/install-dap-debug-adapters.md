---
name: install-dap-debug-adapters
description: 'Use when installing or repairing debugpy, gdb, lldb-dap, dlv, or rdbg for the omp debug tool on Debian/Ubuntu. Restore PATH and interpreter visibility, then prove adapter wiring. Not for using an already-working debugger session.'
---

# Install debug adapters

The `debug` tool spawns adapters by bare name from PATH. An adapter outside PATH remains invisible. A Python module installed for another interpreter also remains invisible.

## Procedure

1. Probe adapter names on PATH.

```bash
for b in gdb lldb-dap debugpy dlv rdbg; do printf '%-10s %s\n' "$b" "$(command -v "$b" 2>/dev/null || echo MISSING)"; done
```

2. Probe `debugpy` with the same interpreter the tool will spawn. It is a Python module, not a binary.

```bash
python3 -c 'import debugpy; print(debugpy.__version__)'
```

3. Confirm package binary paths before scripting installation. Fetch `https://packages.ubuntu.com/<suite>/amd64/<pkg>/filelist` rather than guessing.
4. Prefer the non-root installation when sudo needs a password. Create the `dlv` symlink only if `~/.local/bin` is on PATH.

```bash
python3 -m pip install --upgrade debugpy
go install github.com/go-delve/delve/cmd/dlv@latest
ln -sfn "$(go env GOPATH)/bin/dlv" ~/.local/bin/dlv   # only if ~/.local/bin is on PATH
```

5. Use the package installation when root access is available.

```bash
set -euo pipefail
LLVM_VER=21
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends gdb "lldb-${LLVM_VER}" python3-debugpy delve ruby
ln -sfn "/usr/bin/lldb-dap-${LLVM_VER}" /usr/local/bin/lldb-dap
```

6. Run version-report blocks under `set +e`. Guard `lldb-dap` invocations with `timeout 5` because the DAP server reads stdin.

## Package facts for Ubuntu 26.04

| Adapter | Source | Trap |
|---|---|---|
| gdb | apt `gdb` | None |
| lldb-dap | apt `lldb-21` | Ships `/usr/bin/lldb-dap-21` only, with no bare `lldb-dap`. Symlink it. |
| debugpy | apt `python3-debugpy` | Installs into `/usr/lib/python3/dist-packages`. A conda/mise python3 cannot import it. |
| dlv | apt `delve` (1.24) or newer `go install ...@latest` | `go install` writes to `$(go env GOPATH)/bin`, usually outside PATH. |
| rdbg | apt `ruby` | Already bundled since Ruby 3.x. |

## Traps

- Version-report abort: `cmd --version | head -1` under `pipefail` can terminate the script on SIGPIPE.
- `No active debug session`: `set_breakpoint` requires an earlier `launch` or `attach`. This is the ordering contract, not an installation failure.
- Binary presence alone: a resolved executable does not prove adapter wiring.

## Verify

Drive one real session per adapter through `launch`, `set_breakpoint`, `continue`, and `variables` before reporting success.
