// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"cmd/internal/objabi"
	"cmd/link/internal/loader"
	"strings"
)

// traceOffHook names a writer hook and its zero-behavior stub.
type traceOffHook struct {
	hook string
	stub string
}

// traceOffHooks lists every tracer writer entry reachable from core runtime
// paths outside the tracer subsystem itself. Deliberately absent:
// runtime.trace (the boot print, not the tracer), runtime.traceback* (panic
// traces), runtime.tracemalloc (the memory profiler), and the enabled-state
// guards (traceEnabled, traceShuttingDown, traceAllocFreeEnabled is in the
// list because malloc treats it as an event gate; its stub returns false).
var traceOffHooks = []traceOffHook{
	{"runtime.traceAcquire", "runtime.traceOffAcquire"},
	{"runtime.traceAcquireEnabled", "runtime.traceOffAcquire"},
	{"runtime.traceAdvance", "runtime.traceOffAdvance"},
	{"runtime.traceAllocFreeEnabled", "runtime.traceOffFalse"},
	{"runtime.traceLockInit", "runtime.traceOffVoid"},
	{"runtime.traceLocker.GCDone", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GCMarkAssistDone", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GCMarkAssistStart", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GCStart", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GCSweepDone", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GCSweepSpan", "runtime.traceOffLockerUintptr"},
	{"runtime.traceLocker.GCSweepStart", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GoCreate", "runtime.traceOffGoCreate"},
	{"runtime.traceLocker.GoEnd", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GoPark", "runtime.traceOffGoPark"},
	{"runtime.traceLocker.GoStart", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GoStop", "runtime.traceOffGoStop"},
	{"runtime.traceLocker.GoSwitch", "runtime.traceOffGoSwitch"},
	{"runtime.traceLocker.GoCreateSyscall", "runtime.traceOffGoCreateSyscall"},
	{"runtime.traceLocker.GoDestroySyscall", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GoSysCall", "runtime.traceOffLocker"},
	{"runtime.traceLocker.GoSysExit", "runtime.traceOffLockerBool"},
	{"runtime.traceLocker.GoUnpark", "runtime.traceOffGoUnpark"},
	{"runtime.traceLocker.Gomaxprocs", "runtime.traceOffLockerInt32"},
	{"runtime.traceLocker.GoroutineStackAlloc", "runtime.traceOffLocker2Uintptr"},
	{"runtime.traceLocker.GoroutineStackFree", "runtime.traceOffLockerUintptr"},
	{"runtime.traceLocker.HeapAlloc", "runtime.traceOffLockerUint64"},
	{"runtime.traceLocker.HeapGoal", "runtime.traceOffLocker"},
	{"runtime.traceLocker.HeapObjectAlloc", "runtime.traceOffHeapObjectAlloc"},
	{"runtime.traceLocker.HeapObjectFree", "runtime.traceOffLockerUintptr"},
	{"runtime.traceLocker.ProcStart", "runtime.traceOffLocker"},
	{"runtime.traceLocker.ProcSteal", "runtime.traceOffLockerP"},
	{"runtime.traceLocker.ProcStop", "runtime.traceOffLockerP"},
	{"runtime.traceLocker.STWDone", "runtime.traceOffLocker"},
	{"runtime.traceLocker.STWStart", "runtime.traceOffSTWStart"},
	{"runtime.traceLocker.SpanAlloc", "runtime.traceOffLockerMspan"},
	{"runtime.traceLocker.SpanFree", "runtime.traceOffLockerMspan"},
	{"runtime.traceLocker.ok", "runtime.traceOffLockerFalse"},
	{"runtime.traceReader", "runtime.traceOffG"},
	{"runtime.traceReaderAvailable", "runtime.traceOffG"},
	{"runtime.traceRelease", "runtime.traceOffRelease"},
	{"runtime.traceThreadDestroy", "runtime.traceOffM"},
}

// traceOffAnchors are symbols that exist only when the runtime/trace package
// is linked. Any one of them disables the trim.
var traceOffAnchors = []string{
	"runtime/trace..inittask",
	"runtime/trace.Start",
	"runtime/trace.NewTask",
}

type traceOffCall struct {
	src  loader.Sym
	idx  int
	hook loader.Sym
}

type traceOffPlan struct {
	stubs map[loader.Sym]loader.Sym
	calls []traceOffCall
}

func (d *deadcodePass) deferTraceHooks() {
	if d.ctxt.HeadType != objabi.Hjs && d.ctxt.HeadType != objabi.Hwasip1 {
		return
	}
	ldr := d.ldr
	for _, a := range traceOffAnchors {
		if ldr.Lookup(a, 0) != 0 || ldr.Lookup(a, abiInternalVer) != 0 {
			return
		}
	}

	plan := &traceOffPlan{stubs: make(map[loader.Sym]loader.Sym)}
	for _, h := range traceOffHooks {
		for _, version := range []int{0, abiInternalVer} {
			hook := ldr.Lookup(h.hook, version)
			if hook == 0 {
				continue
			}
			stub := ldr.Lookup(h.stub, version)
			if stub == 0 {
				stub = ldr.Lookup(h.stub, 0)
			}
			plan.stubs[hook] = stub
		}
	}
	for i, n := 1, ldr.NSym(); i < n; i++ {
		s := loader.Sym(i)
		if ldr.SymType(s).IsText() && !plan.collect(ldr, s) {
			return
		}
	}
	d.traceOff = plan
}

func (p *traceOffPlan) collect(ldr *loader.Loader, s loader.Sym) bool {
	relocs := ldr.Relocs(s)
	for i := 0; i < relocs.Count(); i++ {
		r := relocs.At(i)
		if !r.Type().IsDirectCall() {
			continue
		}
		stub, hook := p.stubs[r.Sym()]
		if !hook {
			continue
		}
		pkg := ldr.SymPkg(s)
		if pkg == "" {
			pkg, _, _ = strings.Cut(ldr.SymName(s), ".")
		}
		if pkg != "runtime" {
			return false
		}
		if !r.Weak() && stub != 0 {
			p.calls = append(p.calls, traceOffCall{src: s, idx: i, hook: r.Sym()})
		}
	}
	return true
}

func (d *deadcodePass) resolveTraceHooks() {
	plan := d.traceOff
	d.traceOff = nil
	ldr := d.ldr
	if hasTraceControlRef(ldr) {
		for _, call := range plan.calls {
			if ldr.AttrReachable(call.src) {
				d.mark(call.hook, call.src)
			}
		}
		return
	}

	var src loader.Sym
	var su *loader.SymbolBuilder
	for _, call := range plan.calls {
		if src != call.src {
			src = call.src
			su = ldr.MakeSymbolUpdater(src)
		}
		stub := plan.stubs[call.hook]
		su.SetRelocSym(call.idx, stub)
		if d.ctxt.Debugvlog > 1 {
			d.ctxt.Logf("traceoff: rewrite %s ref to %s\n", ldr.SymName(src), ldr.SymName(stub))
		}
		if ldr.AttrReachable(src) {
			d.mark(stub, src)
		}
	}
}

func hasTraceControlRef(ldr *loader.Loader) bool {
	for _, name := range []string{"runtime.StartTrace", "runtime.ReadTrace", "runtime.StopTrace"} {
		for _, version := range []int{0, abiInternalVer} {
			if s := ldr.Lookup(name, version); s != 0 && ldr.AttrReachable(s) {
				return true
			}
		}
	}
	return false
}
