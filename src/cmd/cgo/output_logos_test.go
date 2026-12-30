// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"cmd/internal/edit"
	"fmt"
	"go/ast"
	"testing"
)

// Measure writing all six output files without timing the C compiler.
func BenchmarkWrapperOutput(b *testing.B) {
	for _, count := range []int{1, 32, 256} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			prev := *objDir
			*objDir = b.TempDir()
			b.Cleanup(func() { *objDir = prev })

			names := make(map[string]*Name, count)
			for i := range count {
				key := fmt.Sprintf("wrap%04d", i)
				names[key] = &Name{
					C: key, Go: key, Kind: "func", Mangle: "_Cfunc_" + key,
					FuncType: &FuncType{Go: &ast.FuncType{Params: &ast.FieldList{}}},
				}
			}
			p := &Package{
				PackageName: "p", PackagePath: "p", IntSize: 8, PtrSize: 8,
				Name: names, Written: make(map[string]bool, count),
			}
			f := &File{Edit: edit.NewBuffer([]byte("package p\n")), Name: names}

			b.ReportAllocs()
			for b.Loop() {
				clear(p.Written)
				p.GoFiles, p.GccFiles = p.GoFiles[:0], p.GccFiles[:0]
				p.writeOutput(f, "p.go")
				p.writeDefs()
			}
		})
	}
}
