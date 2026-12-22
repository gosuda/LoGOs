// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ir

// CompiledByImport reports whether f belongs to a generic instantiation
// supplied by an import. Closures follow their caller, including after inlining.
func (f *Func) CompiledByImport() bool {
	f = f.Outermost()
	return f != nil && f.flags&funcCompiledByImport != 0
}

func (f *Func) SetCompiledByImport(b bool) { f.flags.set(funcCompiledByImport, b) }
