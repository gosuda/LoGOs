// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package noder

import (
	"encoding/binary"
	"internal/pkgbits"
	"slices"

	"cmd/compile/internal/base"
	"cmd/compile/internal/inline"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
)

// A concrete instantiation does not establish the spelling of its shape:
// each package can be compiled with a different -d=maxshapelen.
var importedShapes map[string]bool

const importedShapesMagic = "LSHAPES1"

// Imported shape names sit in an optional trailing raw SectionMeta element
// emitted after ComputeFingerprint so compiler-only dedup hints never alter
// package fingerprints or plugin package hashes.
func (pr *pkgReader) readImportedShapes() {
	n := pr.NumElems(pkgbits.SectionMeta)
	if n <= 2 {
		return
	}
	idx := pkgbits.RelElemIdx(n - 1)
	r := pr.NewDecoderRaw(pkgbits.SectionMeta, idx)
	if len(r.Relocs) != 0 || r.Data.Len() < len(importedShapesMagic) {
		return
	}
	raw := pr.DataIdx(pkgbits.SectionMeta, idx)
	cur := raw[len(raw)-r.Data.Len():]
	if cur[:len(importedShapesMagic)] != importedShapesMagic {
		return
	}
	r.Data.Reset(cur[len(importedShapesMagic):])
	count, err := binary.ReadUvarint(&r.Data)
	assert(err == nil)
	if importedShapes == nil {
		importedShapes = make(map[string]bool)
	}
	for range count {
		slen, err := binary.ReadUvarint(&r.Data)
		assert(err == nil && uint64(r.Data.Len()) >= slen)
		cur = raw[len(raw)-r.Data.Len():]
		importedShapes[cur[:slen]] = true
		r.Data.Reset(cur[slen:])
	}
	assert(r.Data.Len() == 0)
}

func (l *linker) writeImportedShapes() {
	var shapes []string
	for _, fn := range typecheck.Target.Funcs {
		if fn.OClosure == nil && fn.LSym != nil && fn.LSym.Func() != nil {
			if dict := bodyReader[fn].dict; dict != nil && dict.shaped {
				shapes = append(shapes, fn.LSym.Name)
			}
		}
	}
	if len(shapes) == 0 {
		return
	}
	slices.Sort(shapes)
	w := l.pw.NewEncoderRaw(pkgbits.SectionMeta)
	w.Data.WriteString(importedShapesMagic)
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], uint64(len(shapes)))
	w.Data.Write(buf[:n])
	for _, name := range shapes {
		n := binary.PutUvarint(buf[:], uint64(len(name)))
		w.Data.Write(buf[:n])
		w.Data.WriteString(name)
	}
	w.Flush()
}

func allowGenericsDedup() bool {
	const defaultMaxShapeLen = 500
	return base.Debug.GenericsDedup == 1 && !base.Ctxt.Flag_linkshared && !base.Ctxt.Flag_shared &&
		base.Debug.MaxShapeLen == defaultMaxShapeLen &&
		!base.Ctxt.IsFIPS() && !base.Flag.CompilingRuntime && !types.IsNoInstrumentPkg(types.LocalPkg) &&
		!base.Flag.Cfg.Instrumenting && !base.Flag.Cfg.ASanRequested && !base.Flag.Cfg.MSanRequested
}

func (pri pkgReaderIndex) nativeImportedInstantiation() bool {
	return pri.pr != localPkgReader && pri.dict.hasTypeParams() && !pri.dict.hasComptime()
}

func (pri pkgReaderIndex) shapedSibling() *ir.Func {
	obj := pri.dict.shapedObj
	if obj == nil {
		return nil
	}
	if obj.Func != nil || pri.methodSym == nil || obj.Op() != ir.OTYPE {
		return obj.Func
	}
	for _, m := range obj.Type().Methods() {
		if m.Sym != pri.methodSym {
			continue
		}
		if name, ok := m.Nname.(*ir.Name); ok && name.Func != nil {
			return name.Func
		}
	}
	return nil
}

var comptimeWrapperTypes map[*types.Type]bool

func (r *reader) recordComptimeWrapper(typ *types.Type) {
	if base.Debug.GenericsDedup != 1 || !r.dict.hasComptime() {
		return
	}
	if comptimeWrapperTypes == nil {
		comptimeWrapperTypes = make(map[*types.Type]bool)
	}
	comptimeWrapperTypes[typ] = true
}

func clearComptimeWrappers() {
	if base.Debug.GenericsDedup == 1 {
		comptimeWrapperTypes = nil
	}
}

// Ownership starts at non-generic imported declarations and follows the
// types and bodies they instantiate, before inlining alters those edges.
func findImportedInsts() {
	if len(haveWrapperTypes) == 0 || !allowGenericsDedup() {
		return
	}

	var work []*ir.Func
	var markFunc func(*ir.Func)
	markFunc = func(fn *ir.Func) {
		if fn == nil {
			return
		}
		pri, ok := bodyReader[fn]
		if !ok || !pri.nativeImportedInstantiation() || fn.CompiledByImport() {
			return
		}
		if fn.OClosure == nil && pri.dict.shaped && !importedShapes[fn.Linksym().Name] {
			return
		}
		fn.SetCompiledByImport(true)
		work = append(work, fn)

		if fn.OClosure == nil {
			markFunc(pri.shapedSibling())
		}
	}

	seen := make(map[*types.Type]bool)
	var markType func(*types.Type)
	markType = func(t *types.Type) {
		if t == nil || seen[t] || comptimeWrapperTypes[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case types.TPTR, types.TSLICE, types.TARRAY, types.TCHAN:
			markType(t.Elem())
		case types.TMAP:
			markType(t.Key())
			markType(t.Elem())
		case types.TSTRUCT:
			for _, f := range t.Fields() {
				markType(f.Type)
			}
		case types.TFUNC:
			for _, f := range t.RecvParamsResults() {
				markType(f.Type)
			}
		case types.TINTER:
			return
		}
		if !t.IsFullyInstantiated() {
			return
		}
		for _, m := range t.Methods() {
			if name, ok := m.Nname.(*ir.Name); ok {
				markFunc(name.Func)
			}
		}
	}

	for _, t := range haveWrapperTypes {
		markType(t)
	}
	for len(work) != 0 {
		fn := work[len(work)-1]
		work = work[:len(work)-1]
		markType(fn.Type())
		ir.VisitFuncAndClosures(fn, func(n ir.Node) {
			markType(n.Type())
			if callee := referencedFunc(n); callee != nil {
				markFunc(callee)
			}
		})
	}
}

func referencedFunc(n ir.Node) *ir.Func {
	switch n.Op() {
	case ir.ONAME:
		if name := n.(*ir.Name); name.Class == ir.PFUNC {
			return name.Func
		}
	case ir.ODOTMETH, ir.OMETHVALUE, ir.OMETHEXPR:
		if name := ir.MethodExprName(n); name != nil {
			return name.Func
		}
	}
	return nil
}

func retainedImportedInsts(target *ir.Package) map[*ir.Func]bool {
	keep := make(map[*ir.Func]bool)
	scanned := make(map[*ir.Func]bool)
	for changed := true; changed; {
		changed = false
		for _, fn := range target.Funcs {
			if scanned[fn] || fn.CompiledByImport() && !keep[fn.Outermost()] {
				continue
			}
			scanned[fn] = true
			ir.Visit(fn, func(n ir.Node) {
				callee := referencedFunc(n)
				if closure, ok := n.(*ir.ClosureExpr); ok {
					callee = closure.Func
				}
				if callee == nil || !callee.CompiledByImport() {
					return
				}
				if outer := callee.Outermost(); !keep[outer] {
					keep[outer] = true
					changed = true
				}
			})
		}
	}
	return keep
}

// DropUnusedImportedInsts removes only proven duplicates that have no
// remaining local users after inlining and wrapper generation. Keep the
// entire reachable graph so escape analysis sees the bodies we compile.
func DropUnusedImportedInsts(target *ir.Package) {
	if !slices.ContainsFunc(target.Funcs, (*ir.Func).CompiledByImport) {
		return
	}

	keep := retainedImportedInsts(target)

	target.Funcs = slices.DeleteFunc(target.Funcs, func(fn *ir.Func) bool {
		if !fn.CompiledByImport() || keep[fn.Outermost()] {
			return false
		}
		fn.Body = nil
		fn.Dcl = nil
		fn.ClosureVars = nil
		return true
	})

	var kept []*ir.Func
	for _, fn := range target.Funcs {
		if keep[fn] {
			fn.SetCompiledByImport(false)
			kept = append(kept, fn)
		}
	}
	inline.FlushDeferredSymEffects(kept)
}
