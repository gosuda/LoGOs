// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types_test

import "bytes"

// goTypesPanicSource restores the Go termination check. In LoGOs mode,
// types2 records even resultless calls in Info.LogosPanicCalls for narrowing.
func goTypesPanicSource(src []byte) []byte {
	const logos = `	case _Panic:
		// panic(x)
		if check.sig != nil && (check.conf.Logos || check.sig.results.Len() > 0) {
			panics := &check.isPanic
			if check.conf.Logos {
				panics = &check.Info.LogosPanicCalls
			}
			if *panics == nil {
				*panics = make(map[*syntax.CallExpr]bool)
			}
			(*panics)[call] = true
		}
`
	const upstream = `	case _Panic:
		// panic(x)
		// record panic call if inside a function with result parameters
		// (for use in Checker.isTerminating)
		if check.sig != nil && check.sig.results.Len() > 0 {
			// function has result parameters
			p := check.isPanic
			if p == nil {
				// allocate lazily
				p = make(map[*syntax.CallExpr]bool)
				check.isPanic = p
			}
			p[call] = true
		}
`
	if bytes.Count(src, []byte(logos)) != 1 {
		panic("go/types generation: expected exactly one loGo/s panic registration guard")
	}
	return bytes.Replace(src, []byte(logos), []byte(upstream), 1)
}
