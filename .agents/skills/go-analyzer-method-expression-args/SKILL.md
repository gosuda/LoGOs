---
name: go-analyzer-method-expression-args
description: "Use when a go/analysis analyzer maps call arguments to callee parameters, receivers, or callbacks; method expressions like (*T).M(x, a) shift call.Args by one."
---

# Method-expression arguments in Go analyzers

## Defect class
For `(*T).M(recv, a, b)` or `T.M(recv, a)`, `TypesInfo.Selections[sel].Kind() == types.MethodExpr`. The receiver is `call.Args[0]`, and `sel.X` is the type, not a value. Any code that indexes `call.Args` with a parameter index from `sig.Params()` is off by one. Any code that reads the receiver from `sel.X` gets no key.

## Rule
- Put the split in one function: `callOperands(call) (sel, recv, args)`. For `MethodExpr` with `len(call.Args) > 0`, return `call.Args[0]` and `call.Args[1:]`. Otherwise return `sel.X` and `call.Args`.
- Route every site through it: receiver keys, parameter substitution, callback lookup, held-callback checks, and the walk that marks invoked arguments.
- A walk that must visit every argument (receiver included) iterates `call.Args` and indexes the parameter set with `i - (len(call.Args) - len(args))`.
- Grep every `call.Args[` and `.Args` use in the analyzer after a fix. One fixed site with others left behind is the usual follow-up review finding.

## Proof
Add fixtures for each path: a direct method expression on the mutex or target type, an embedded or promoted method, a user method with parameters, and a method that takes and calls a callback (a function literal and a method value). Keep a silent case with a different object. Red-prove with `go test -overlay` that replaces the changed files with their `git show HEAD:` versions.
