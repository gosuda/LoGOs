---
name: go-analyzer-shared-flag-isolation
description: "Use when a Go vettool or linter builds third-party go/analysis analyzers more than once per process (parallel tests, multiple modes) and races on their package-global flags or shared Analyzer fields."
---

# Isolate shared go/analysis analyzers across concurrent builds

## Symptom
`go test -race` reports races in `flag.(*FlagSet).Set`, in a constructor such as `contextcheck.NewAnalyzer` (it writes the package global `pkgprefix`), or in writes to `Analyzer.Name` / `Analyzer.Run`. A second symptom: one build's mode flags leak into another build's results.

## Causes
- Upstream analyzers (errcheck, go-critic `analyzer.Analyzer`, gVisor checklocks) bind their flags to package globals and read them inside `Run`.
- go-critic caches its checker list from the first run's flags (`prepareGocritic`) unless `DisableCache` is set.
- A wrapper that assigns `a.Name` or `a.Run` on a shared `*analysis.Analyzer` mutates every user of that analyzer.

## Recipe
1. Never mutate a shared analyzer. To wrap one, make a copy: `w := *a; w.Run = ...`. Keep the `Requires` pointers. unitchecker keys actions by analyzer pointer and keys facts by (package, object, fact type), so a copied root keeps result and fact identity.
2. For analyzers that read their flags from globals, write a per-build copy:
   - Build a new `analysis.Analyzer` field by field. Do NOT copy the upstream struct with `*upstream`: that copies its `flag.FlagSet`, which reads the `actual` map that another goroutine's `Set` writes.
   - Give the copy its own FlagSet. Seed each flag from the upstream `flag.Flag.DefValue`, which never changes, not from `Value.String()`. Then apply this mode's values.
   - Validate a value in the copy flag's `Set` by parsing into a fresh value: `reflect.TypeAssert[flag.Value](reflect.New(reflect.TypeOf(f.Value).Elem()))`. This keeps bad CLI values a parse-time error (exit 2).
   - The copy's `Run` locks a per-analyzer mutex with `defer` unlock, writes every copy flag into the upstream FlagSet, then calls the upstream `Run`.
3. If an analyzer's options are the same in every mode, build it once with `sync.OnceValue` (for example contextcheck).
4. Do not reimplement an upstream analyzer to avoid its globals. A rewrite drifts on `#tag` selection, `excludeonly`, per-checker `@check.param` flags, and the set of registered checkers.

## Proof
- Add a test that builds every mode on several goroutines and runs each engine over a tiny package. Also assert one mode-dependent result, for example errcheck blank assignments reported only in standard and above.
- Red check without touching the working tree: `go test -race -overlay=<json mapping changed files to HEAD copies in /tmp>`. Never restore files with a shell redirect: on a full disk the redirect truncates the source to 0 bytes.
