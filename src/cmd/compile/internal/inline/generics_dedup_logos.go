// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package inline

import (
	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/internal/obj"
)

type deferredInlSym struct {
	callee      *ir.Func
	initClosure bool
}

var deferredInlSyms map[*ir.Func][]deferredInlSym

func deferClosureInit(callerfn, fn *ir.Func) bool {
	return deferInlSym(callerfn, deferredInlSym{callee: fn, initClosure: true})
}

func deferDwarfPrecursor(callerfn, fn *ir.Func) bool {
	return deferInlSym(callerfn, deferredInlSym{callee: fn})
}

func deferInlSym(callerfn *ir.Func, effect deferredInlSym) bool {
	if !callerfn.CompiledByImport() {
		return false
	}
	if deferredInlSyms == nil {
		deferredInlSyms = make(map[*ir.Func][]deferredInlSym)
	}
	outer := callerfn.Outermost()
	deferredInlSyms[outer] = append(deferredInlSyms[outer], effect)
	return true
}

// FlushDeferredSymEffects replays deferred inlining side effects for kept callers in slice
// order so symbol creation stays deterministic (see noder.DropUnusedImportedInsts).
func FlushDeferredSymEffects(kept []*ir.Func) {
	if deferredInlSyms == nil {
		return
	}
	for _, fn := range kept {
		for _, s := range deferredInlSyms[fn] {
			if s.initClosure {
				ir.InitLSym(s.callee, true)
			} else if sym := s.callee.Linksym(); !sym.WasInlined() {
				base.Ctxt.DwFixups.SetPrecursorFunc(sym, s.callee)
				sym.Set(obj.AttrWasInlined, true)
			}
		}
	}
	deferredInlSyms = nil
}
