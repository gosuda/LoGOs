// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gc

import (
	"maps"
	"slices"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/reflectdata"
	"cmd/compile/internal/ssagen"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
	"cmd/internal/goobj"
	"cmd/internal/obj"
)

func preassignSymIdxs(symABIs *ssagen.SymABIs) {
	usedTypes := make(map[*types.Type]bool)
	var visit func(*types.Type)
	visit = func(t *types.Type) {
		if t == nil || usedTypes[t] {
			return
		}
		usedTypes[t] = true
		switch t.Kind() {
		case types.TPTR, types.TSLICE, types.TARRAY, types.TCHAN:
			visit(t.Elem())
		case types.TMAP:
			visit(t.Key())
			visit(t.Elem())
		case types.TSTRUCT:
			for _, f := range t.Fields() {
				visit(f.Type)
			}
		case types.TFUNC:
			for _, f := range t.RecvParamsResults() {
				visit(f.Type)
			}
		case types.TINTER:
			for _, m := range t.AllMethods() {
				visit(m.Type)
			}
		}
		if t.Sym() != nil && !t.IsInterface() {
			for _, m := range t.Methods() {
				visit(m.Type)
			}
		}
	}

	// Number syms in plain traversal order: syms already in Text
	// first, in list order, then Target.Funcs, then Externs vars.
	// Numbering externs first shifted every text index by the
	// extern count. The named-type numbering loop below stays last.
	for _, s := range base.Ctxt.Text {
		if canNumberExportSym(s) {
			base.Ctxt.NumberSymEarly(s)
		}
	}

	for _, fn := range typecheck.Target.Funcs {
		if funcShouldBeIndexed(fn, symABIs) {
			if s := fn.Linksym(); canNumberExportSym(s) {
				base.Ctxt.NumberSymEarly(s)
			}
		}
		for _, dcl := range fn.Dcl {
			if dcl.Op() == ir.ONAME && dcl.Used() {
				visit(dcl.Type())
			}
		}
		for _, cv := range fn.ClosureVars {
			if cv.Used() {
				visit(cv.Type())
			}
		}
	}

	for _, n := range typecheck.Target.Externs {
		switch n.Op() {
		case ir.ONAME:
			if n.Class == ir.PEXTERN && n.Sym().Pkg == types.LocalPkg && n.Sym().Linkname == "" && !n.LogosCtGlobal() {
				if s := n.Linksym(); canNumberExportSym(s) {
					base.Ctxt.NumberSymEarly(s)
				}
			}
		case ir.OTYPE:
			visit(n.Type())
		}
	}
	queuedTypes := make(map[*types.Type]bool)
	reflectdata.ForEachRuntimeType(func(t *types.Type) {
		queuedTypes[t] = true
		visit(t)
	})

	// Main's backend loop calls NeedRuntimeType for every OTYPE extern
	// before NumberSyms, so these are provably queued and numbering
	// them forces no descriptor.
	for _, n := range typecheck.Target.Externs {
		if n.Op() == ir.OTYPE {
			queuedTypes[n.Type()] = true
			visit(n.Type())
		}
	}

	for _, name := range slices.Sorted(maps.Keys(types.LocalPkg.Syms)) {
		n, ok := types.LocalPkg.Syms[name].Def.(*ir.Name)
		if !ok || n.Op() != ir.OTYPE || n.Alias() || !usedTypes[n.Type()] {
			continue
		}
		t := n.Type()
		if reflectdata.TypeCanBeDupok(t) || t.Sym().Pkg != types.LocalPkg {
			continue
		}
		// Only number provably queued descriptors; unqueued descriptors
		// keep the -1 export fallback. Writing *T emits T and
		// WriteRuntimeTypes emits *T for a queued named T, so either
		// queued form numbers both T and *T.
		if queuedTypes[t] || queuedTypes[t.PtrTo()] {
			if canNumberExportSym(types.TypeSym(t).Linksym()) {
				base.Ctxt.NumberSymEarly(types.TypeSym(t).Linksym())
			}
		}
		if queuedTypes[t] || queuedTypes[t.PtrTo()] {
			if canNumberExportSym(types.TypeSym(t.PtrTo()).Linksym()) {
				base.Ctxt.NumberSymEarly(types.TypeSym(t.PtrTo()).Linksym())
			}
		}
	}

	// Freeze the early set so the same descriptor indices are published by
	// early pre-backend exports and serial post-backend exports; descriptors
	// first queued by SSA heap allocation stay -1 in both, and actual
	// object numbering is unchanged.
	base.Ctxt.FreezeEarlySymIdxs()
}

func canNumberExportSym(s *obj.LSym) bool {
	return s.PkgIdx == goobj.PkgIdxInvalid && !s.Indexed() && !s.ContentAddressable() && !base.Ctxt.IsNonPkgSym(s)
}

func funcShouldBeIndexed(fn *ir.Func, symABIs *ssagen.SymABIs) bool {
	if fn.ABI != obj.ABIInternal || ir.IsBlank(fn.Nname) || fn.Sym().Linkname != "" {
		return false
	}
	return len(fn.Body) != 0 || fn.WasmImport != nil || ir.IsIntrinsicSym(fn.Sym()) && !symABIs.HasDef(fn.Sym())
}
