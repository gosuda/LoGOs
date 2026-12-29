// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package obj

import (
	"bytes"
	"cmd/internal/goobj"
	"cmd/internal/src"
	"fmt"
	"testing"
)

func TestFuncInfoSyms(t *testing.T) {
	first, second := new(LSym), new(LSym)
	ctxt := &Link{Text: []*LSym{first, second}}
	fn := first.NewFuncInfo()
	fn.Args, fn.Locals = 0x1234, 0x5678
	fn.FuncID, fn.FuncFlag, fn.StartLine = 7, 2, -2
	fn.Pcln.UsedFiles = map[goobj.CUFileIndex]struct{}{256: {}, 0: {}}
	callee := &LSym{PkgIdx: 3, SymIdx: 4}
	callee.Set(AttrIndexed, true)
	file := src.NewFileBase("p.go", "p.go")
	pos := ctxt.PosTable.XPos(src.MakePos(file, 23, 1))
	fn.Pcln.InlTree.Add(-1, pos, callee, "callee")
	fn.Pcln.InlTree.setParentPC(0, 42)
	second.NewFuncInfo()
	genFuncInfoSyms(ctxt)

	// Inspect the first symbol after emitting the second to catch buffer reuse.
	want := []byte{
		0x34, 0x12, 0, 0, 0x78, 0x56, 0, 0, 7, 2, 0, 0, 0xfe, 0xff, 0xff, 0xff,
		2, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, // sorted files
		1, 0, 0, 0, // one inline call
		0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 23, 0, 0, 0,
		3, 0, 0, 0, 4, 0, 0, 0, 42, 0, 0, 0,
	}
	for i, data := range [][]byte{want, make([]byte, 24)} {
		s := ctxt.Text[i].Func().FuncInfoSym
		if s.Size != int64(len(data)) || !bytes.Equal(s.P, data) {
			t.Errorf("symbol %d: size %d, data %x, want size %d, data %x", i, s.Size, s.P, len(data), data)
		}
	}
}

func BenchmarkGenFuncInfoSyms(b *testing.B) {
	for _, calls := range []int{0, 4, 64} {
		b.Run(fmt.Sprintf("Inline%d", calls), func(b *testing.B) {
			ctxt := &Link{Text: make([]*LSym, 128)}
			file := src.NewFileBase("p.go", "p.go")
			pos := ctxt.PosTable.XPos(src.MakePos(file, 23, 1))
			callee := &LSym{PkgIdx: 3, SymIdx: 4}
			callee.Set(AttrIndexed, true)
			for i := range ctxt.Text {
				ctxt.Text[i] = new(LSym)
				fn := ctxt.Text[i].NewFuncInfo()
				fn.Pcln.UsedFiles = map[goobj.CUFileIndex]struct{}{0: {}}
				for j := range calls {
					fn.Pcln.InlTree.Add(j-1, pos, callee, "callee")
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				ctxt.defs = ctxt.defs[:0]
				genFuncInfoSyms(ctxt)
			}
		})
	}
}
