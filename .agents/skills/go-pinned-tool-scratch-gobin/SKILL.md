---
name: go-pinned-tool-scratch-gobin
description: "Use when a Go lint or analysis tool fails with \"executable file not found in $PATH\" or \"export data version N is greater than maximum supported version\", or when the installed tool version differs from the repository pin."
---

# Run a repo-pinned Go tool from a scratch GOBIN

A Go analysis tool built with an older Go release cannot read export data from a newer toolchain. The failure looks like a code or cache problem, but it is a stale binary. Build the pinned version into a scratch directory instead of replacing the user's global binary.

## Symptoms

- `exec: "<tool>": executable file not found in $PATH` while the binary exists in `$(go env GOPATH)/bin`. That directory is often not on the agent shell's PATH.
- `internal error in importing "os" (cannot decode "os", export data version 5 is greater than maximum supported version 4)` or the same for other standard packages.
- A lint target that fails on an unmodified tree.

## Procedure

1. Find the pin. Look in the `Makefile` (`*_VERSION :=` variables and the `install` target), CI workflows, and `go.mod` tool directives.
2. Read the installed version and the Go release that built it:
   `go version -m "$(go env GOPATH)/bin/<tool>"`
   Compare the `mod` line with the pin and the first line with `go version`.
3. If they differ, build the pinned version into disposable scratch. Do not overwrite the global binary:
   `GOBIN=/tmp/<tool>-bin go install <module>/cmd/<tool>@<pinned version>`
4. Confirm the build: `go version -m /tmp/<tool>-bin/<tool>` shows the pinned module version and the current Go release.
5. Run the repository's own target with the scratch directory first on PATH:
   `PATH="/tmp/<tool>-bin:$PATH" make lint`
6. Record the result on the unmodified tree before any change lands. A clean result means later findings belong to the change.

## Rules

- Never replace the user's global tool binary without a request. Report the mismatch and name the repository's install command (for example `make install`) as the user's option.
- Give every subagent the exact `PATH=...` command. A subagent that runs the stale binary chases false failures.
- The scratch directory under `/tmp` does not survive a reboot. Rebuild it when it is missing.
- An empty search of PATH does not prove the tool is absent. Check `$(go env GOPATH)/bin` and `$(go env GOBIN)` first.
