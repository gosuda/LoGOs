// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"fmt"
	"go/constant"
	"testing"

	"cmd/compile/internal/ir"
	"cmd/compile/internal/types"
	"cmd/internal/src"
)

func staticNameTestVar(fn *ir.Func, name string) *ir.Name {
	n := ir.NewNameAt(src.NoXPos, types.LocalPkg.Lookup(name), types.Types[types.TSTRING])
	n.Class = ir.PAUTO
	n.Curfn = fn
	return n
}

func staticNameTestConst(s string) ir.Node {
	return ir.NewBasicLit(src.NoXPos, types.Types[types.TSTRING], constant.MakeString(s))
}

func staticNameTestDef(fn *ir.Func, n *ir.Name, y ir.Node) *ir.AssignStmt {
	as := ir.NewAssignStmt(src.NoXPos, n, y)
	as.Def = true
	n.Defn = as
	fn.Body = append(fn.Body, as)
	return as
}

func staticNameTestAssign(fn *ir.Func, n *ir.Name, y ir.Node) {
	fn.Body = append(fn.Body, ir.NewAssignStmt(src.NoXPos, n, y))
}

func staticNameTestProver(fn *ir.Func) *staticNameProver {
	ro := &ir.ReassignOracle{}
	ro.Init(fn)
	return newStaticNameProver(ro)
}

func staticNameTestCheck(t *testing.T, p *staticNameProver, arg ir.Node, want string, wantOK bool) {
	t.Helper()
	got, ok := staticMethodNamePreWalk(arg, p)
	if ok != wantOK || (wantOK && got != want) {
		t.Fatalf("staticMethodNamePreWalk(%v) = (%q, %v), want (%q, %v)", arg, got, ok, want, wantOK)
	}
}

func staticNameTestChainWithCalls(t *testing.T, n int, order []int) (*ir.Func, []ir.Node) {
	t.Helper()
	fn := regionTestFn()
	names := make([]*ir.Name, n)
	for i := range names {
		names[i] = staticNameTestVar(fn, fmt.Sprintf("a%d", i))
	}
	staticNameTestDef(fn, names[0], staticNameTestConst("M"))
	for i := 1; i < n; i++ {
		staticNameTestDef(fn, names[i], names[i-1])
	}
	args := make([]ir.Node, 0, len(order))
	for _, idx := range order {
		arg := names[idx]
		fn.Body = append(fn.Body, regionTestCall("sink", types.Types[types.TSTRING], arg))
		args = append(args, arg)
	}
	return fn, args
}

func TestStaticMethodNameChainStepsLinear(t *testing.T) {
	defer func() { ir.CurFunc = nil }()
	defer func() {
		staticValues = nil
		shapeConvSources = nil
		staticMethodNames = nil
	}()
	measure := func(n int, order []int) int64 {
		t.Helper()
		fn, args := staticNameTestChainWithCalls(t, n, order)
		p := analyzePreWalk(fn)
		for _, arg := range args {
			got, ok := staticMethodNames[arg]
			if !ok || got != "M" {
				t.Fatalf("staticMethodNames[%v] = (%q, %v), want (%q, true)", arg, got, ok, "M")
			}
		}
		return p.steps
	}
	forward := func(n int) []int {
		order := make([]int, n)
		for i := range order {
			order[i] = i
		}
		return order
	}
	reverse := func(n int) []int {
		order := make([]int, n)
		for i := range order {
			order[i] = n - 1 - i
		}
		return order
	}
	s64 := measure(64, forward(64))
	s128 := measure(128, forward(128))
	s128r := measure(128, reverse(128))
	if s64 > 8*64 {
		t.Fatalf("steps for N=64 = %d, want <= %d", s64, 8*64)
	}
	if s128 > 8*128 || s128r > 8*128 {
		t.Fatalf("steps for N=128 = %d (forward), %d (reverse), want <= %d", s128, s128r, 8*128)
	}
	if s128 > 2*s64+32 || s128r > 2*s64+32 {
		t.Fatalf("steps grow superlinearly: N=64 %d, N=128 %d (forward), %d (reverse)", s64, s128, s128r)
	}
}

func TestStaticMethodNamePreWalkVerdicts(t *testing.T) {
	defer func() { ir.CurFunc = nil }()

	t.Run("StaticChain", func(t *testing.T) {
		fn := regionTestFn()
		a := staticNameTestVar(fn, "a")
		b := staticNameTestVar(fn, "b")
		staticNameTestDef(fn, a, staticNameTestConst("M"))
		staticNameTestDef(fn, b, a)
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, a, "M", true)
		staticNameTestCheck(t, p, b, "M", true)
		staticNameTestCheck(t, p, staticNameTestConst("M"), "M", true)
	})

	t.Run("ReassignedSource", func(t *testing.T) {
		fn := regionTestFn()
		a := staticNameTestVar(fn, "a")
		b := staticNameTestVar(fn, "b")
		other := staticNameTestVar(fn, "other")
		staticNameTestDef(fn, a, staticNameTestConst("M"))
		staticNameTestDef(fn, b, a)
		staticNameTestAssign(fn, a, other)
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, b, "", false)
		staticNameTestCheck(t, p, a, "", false)
	})

	t.Run("ReassignedLeaf", func(t *testing.T) {
		fn := regionTestFn()
		a := staticNameTestVar(fn, "a")
		b := staticNameTestVar(fn, "b")
		other := staticNameTestVar(fn, "other")
		staticNameTestDef(fn, a, staticNameTestConst("M"))
		staticNameTestDef(fn, b, a)
		staticNameTestAssign(fn, b, other)
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, b, "", false)
		staticNameTestCheck(t, p, a, "M", true)
	})

	t.Run("AddressTaken", func(t *testing.T) {
		fn := regionTestFn()
		a := staticNameTestVar(fn, "a")
		b := staticNameTestVar(fn, "b")
		staticNameTestDef(fn, a, staticNameTestConst("M"))
		staticNameTestDef(fn, b, a)
		a.SetAddrtaken(true)
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, a, "", false)
		staticNameTestCheck(t, p, b, "", false)
	})

	t.Run("Captured", func(t *testing.T) {
		fn := regionTestFn()
		outer := staticNameTestVar(fn, "outer")
		inner := staticNameTestVar(fn, "outer")
		b := staticNameTestVar(fn, "b")
		staticNameTestDef(fn, outer, staticNameTestConst("M"))
		inner.SetIsClosureVar(true)
		inner.Defn = outer
		staticNameTestDef(fn, b, inner)
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, outer, "M", true)
		staticNameTestCheck(t, p, inner, "", false)
		staticNameTestCheck(t, p, b, "", false)
	})

	t.Run("NonStaticRHS", func(t *testing.T) {
		fn := regionTestFn()
		param := staticNameTestVar(fn, "param")
		param.Class = ir.PPARAM
		a := staticNameTestVar(fn, "a")
		b := staticNameTestVar(fn, "b")
		staticNameTestDef(fn, a, param)
		staticNameTestDef(fn, b, ir.NewBasicLit(src.NoXPos, types.Types[types.TINT], constant.MakeInt64(3)))
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, a, "", false)
		staticNameTestCheck(t, p, b, "", false)
	})

	t.Run("Cycle", func(t *testing.T) {
		fn := regionTestFn()
		a := staticNameTestVar(fn, "a")
		b := staticNameTestVar(fn, "b")
		staticNameTestDef(fn, a, b)
		staticNameTestDef(fn, b, a)
		p := staticNameTestProver(fn)
		staticNameTestCheck(t, p, a, "", false)
		staticNameTestCheck(t, p, b, "", false)
	})
}

func TestFindAssignRHSPreOrderInit(t *testing.T) {
	defer func() { ir.CurFunc = nil }()

	fn := regionTestFn()
	tmp := ir.NewNameAt(src.NoXPos, types.LocalPkg.Lookup(".autotmp_recv"), types.Types[types.TSTRING])
	tmp.Class = ir.PAUTO
	tmp.Curfn = fn
	tmp.SetAutoTemp(true)

	rhsWant := staticNameTestConst("M")
	initAssign := ir.NewAssignStmt(src.NoXPos, tmp, rhsWant)

	call := regionTestCall("sink", types.Types[types.TSTRING], tmp)
	call.PtrInit().Append(initAssign)
	fn.Body = append(fn.Body, call)

	gotRHS, gotAssign := findAssignRHS(tmp, call)
	if gotRHS != rhsWant || gotAssign != initAssign {
		t.Fatalf("findAssignRHS(tmp, call) = (%v, %v), want (%v, %v)", gotRHS, gotAssign, rhsWant, initAssign)
	}
}
