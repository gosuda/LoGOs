---
name: go-vettool-analyzer-pitfalls
description: "Use when building a go vet -vettool linter on unitchecker, wrapping analysis.Analyzers, or testing fact-exporting analyzers with analysistest."
---

# go vet -vettool analyzer pitfalls

Verified against golang.org/x/tools v0.52.0 and Go 1.27.

## Facts-only (VetxOnly) units
- `go vet` runs the tool on every dependency, standard library included, with `VetxOnly: true` in the unit `.cfg` file. The `.cfg` path is always the last argument.
- unitchecker keeps any analyzer that has `FactTypes` or that Requires a fact producer. An aggregator analyzer that Requires every analyzer (for example a nolint checker) pulls the whole catalog into stdlib units. Symptoms: crashes in third-party analyzers on stdlib code, then `could not import fmt (no package vetx file for "fmt")` on every package.
- Fix: decode the `.cfg` (`{"VetxOnly": bool}`) before calling `unitchecker.Main`. In a facts-only unit, pass only the analyzers that use facts, directly or through Requires. Add the aggregator only in reporting units.
- `-V=full` and `-flags` calls never carry your own flags, so call `unitchecker.Main()` with no analyzers for them.

## Panic recovery
- Never recover panics in a facts-only unit. unitchecker writes the partial vetx file and exits 0, and the go command caches incomplete facts with no error.
- In reporting units, wrap `Run` with recover and return `fmt.Errorf("panic: %v\n%s", p, debug.Stack())`.

## Fact encoding must be deterministic
- unitchecker and analysistest panic with `encoding of *T fact is nondeterministic` when a fact holds a map, because gob writes maps in random order.
- Fix: add `GobEncode`/`GobDecode` that write the map as a slice sorted by key, and rebuild the map on decode. Interface values inside the fact still need `gob.Register`.

## analysistest with fact-exporting analyzers
- analysistest reports every exported fact that has no `// want` comment as `unexpected fact`. Upstream fixtures (gVisor checklocks, checkescape) annotate only diagnostics.
- Fix: pass `analysistest.Run` a `Testing` wrapper whose `Errorf` drops only messages containing `": unexpected fact: "`. Missed and unexpected diagnostics still fail, because they use different messages.

## Generic types
- `types.Sizes.Sizeof` panics (gcsizes.go assertion) on a type parameter, or on an array or struct that contains one. Check for type parameters first, and treat such sizes as unknown.

## End-to-end tests of the built binary
- Build the binary once in TestMain. Give child processes `GOCACHE` from `go env GOCACHE`, otherwise every run starts with a cold cache.
- Also set `GO111MODULE=on`, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `GOWORK=off` and `GOFLAGS=-mod=mod`. When a custom `Env` is used, set `PWD` too.
- printf diagnostics point at the format verb, not at the argument. staticcheck SA5009 also reports a direct `fmt.Printf` misuse. Call a local printf wrapper in fixtures so only `[printf]` reports.
