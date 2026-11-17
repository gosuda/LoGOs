---
name: go-source-tree-nested-module-trap
description: "Use when tests in a Go source tree or Go fork checkout fail in bulk with \"main module (X) does not contain package .../src/bytes\" or \"could not import fmt (can't find import)\": the checkout sits below another repository's go.mod."
---

# Go source tree nested below another module

## Symptom

Many tests of one package in a GOROOT checkout fail at once with:

```
could not import bytes (can't find import: "bytes": main module (<outer module>)
does not contain package <outer module>/<path to checkout>/src/bytes
```

Observed case: 38 tests of `cmd/compile/internal/logos/lint` in a Go fork worktree at `<repo>/.outline/worktree/<name>`, where `<repo>` has a `go.mod`. In the same place `cmd/internal/testdir` and the `cmd/go` script tests passed.

## Cause

`internal/exportdata` (`lookupGorootExport`) finds standard library export data with `go list -export -f {{.Export}} <GOROOT>/src/<pkg>` and `cmd.Dir = GOROOT`. GOROOT has no `go.mod`. The go command walks up, finds the `go.mod` of the enclosing repository, takes it as the main module, and rejects the directory.

The cause is the location of the checkout. It is the same for every revision, so it is not evidence against the change under test.

## Confirm

Run the lookup by hand, as the test runs it:

```
cd <GOROOT> && PWD=<GOROOT> GOROOT=<GOROOT> <GOROOT>/bin/go list -export -f '{{.Export}}' <GOROOT>/src/bytes
```

It fails with the same message.

## Fix without a second checkout or a rebuild

1. Make a link at a path with no `go.mod` above it: `ln -sfn <GOROOT> /tmp/<link>`.
2. Run the test through the link: cwd `/tmp/<link>/src`, `PWD=/tmp/<link>/src`, `GOROOT=/tmp/<link>`, binary `/tmp/<link>/bin/go`. Keep `GOCACHE`, `GOTMPDIR`, and `GOEXPERIMENT` as before. The build cache is reused.
3. Remove the link when the run ends.

The link alone is not enough. `os.Executable` resolves symlinks, so the go command finds the real GOROOT again. Set `GOROOT` explicitly.

## Report

Put the cause and the changed environment beside the pass. Do not call the failure pre-existing in the repository, and do not skip the gate.
