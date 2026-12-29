// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package obj

import (
	"cmd/internal/goobj"
	"cmd/internal/objabi"
	"slices"
)

func genLogosFuncInfoSyms(ctxt *Link) bool {
	infosyms := make([]*LSym, 0, len(ctxt.Text))
	symidx := int32(len(ctxt.defs))
	// Only the encoded bytes escape this loop. Reuse the tables between functions.
	var files []goobj.CUFileIndex
	var tree []goobj.InlTreeNode
	for _, s := range ctxt.Text {
		fn := s.Func()
		if fn == nil {
			continue
		}
		pc := &fn.Pcln
		files = slices.Grow(files[:0], len(pc.UsedFiles))
		for f := range pc.UsedFiles {
			files = append(files, f)
		}
		slices.Sort(files)
		tree = slices.Grow(tree[:0], len(pc.InlTree.nodes))
		for _, inl := range pc.InlTree.nodes {
			f, l := ctxt.getFileIndexAndLine(inl.Pos)
			tree = append(tree, goobj.InlTreeNode{
				Parent:   int32(inl.Parent),
				File:     goobj.CUFileIndex(f),
				Line:     l,
				Func:     makeSymRef(inl.Func),
				ParentPC: inl.ParentPC,
			})
		}

		o := goobj.FuncInfo{
			Args:      uint32(fn.Args),
			Locals:    uint32(fn.Locals),
			FuncID:    fn.FuncID,
			FuncFlag:  fn.FuncFlag,
			StartLine: fn.StartLine,
			File:      files,
			InlTree:   tree,
		}
		p := o.Bytes()
		isym := &LSym{
			Type:   objabi.SDATA,
			PkgIdx: goobj.PkgIdxSelf,
			SymIdx: symidx,
			P:      p,
			Size:   int64(len(p)),
		}
		isym.Set(AttrIndexed, true)
		symidx++
		infosyms = append(infosyms, isym)
		fn.FuncInfoSym = isym

		auxsyms := []*LSym{fn.dwarfRangesSym, fn.dwarfLocSym, fn.dwarfDebugLinesSym, fn.dwarfInfoSym}
		if wi := fn.WasmImport; wi != nil {
			auxsyms = append(auxsyms, wi.AuxSym)
		}
		if we := fn.WasmExport; we != nil {
			auxsyms = append(auxsyms, we.AuxSym)
		}
		for _, s := range auxsyms {
			if s == nil || s.Size == 0 {
				continue
			}
			if s.OnList() {
				panic("a symbol is added to defs multiple times")
			}
			s.PkgIdx = goobj.PkgIdxSelf
			s.SymIdx = symidx
			s.Set(AttrIndexed, true)
			s.Set(AttrOnList, true)
			symidx++
			infosyms = append(infosyms, s)
		}
	}
	ctxt.defs = append(ctxt.defs, infosyms...)
	return true
}
