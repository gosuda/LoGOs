// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"testing"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/types"
	"cmd/internal/src"
)

func preWalkNestedBody(depth int) ir.Nodes {
	body := ir.Nodes{ir.NewReturnStmt(src.NoXPos, nil)}
	for range depth {
		blk := ir.NewBlockStmt(src.NoXPos, nil)
		blk.List = body
		body = ir.Nodes{blk}
	}
	return body
}

func preWalkNestedFn(name string, depth int) *ir.Func {
	fn := ir.NewFunc(src.NoXPos, src.NoXPos, types.LocalPkg.Lookup(name), types.NewSignature(nil, nil, nil))
	fn.Dcl = []*ir.Name{}
	fn.Body = preWalkNestedBody(depth)
	return fn
}

func TestWalkPreWalkCountNestedNodes(t *testing.T) {
	defer func() { ir.CurFunc = nil }()
	oldCompileQueueWork := base.Debug.CompileQueueWork
	base.Debug.CompileQueueWork = 1
	defer func() { base.Debug.CompileQueueWork = oldCompileQueueWork }()

	for _, tc := range []struct {
		name  string
		depth int
	}{
		{"shallow", 0},
		{"nested", 1},
		{"deep", 32},
	} {
		fn := preWalkNestedFn(tc.name, tc.depth)
		if len(fn.Body) != 1 {
			t.Fatalf("%s: len(Body) = %d, want 1", tc.name, len(fn.Body))
		}
		Walk(fn)
		want := int32(2 + tc.depth)
		if fn.NumPreWalkNodes != want {
			t.Fatalf("%s: NumPreWalkNodes = %d, want %d", tc.name, fn.NumPreWalkNodes, want)
		}
	}
}

func TestWalkPreWalkCountClosureBodySeparately(t *testing.T) {
	defer func() { ir.CurFunc = nil }()
	oldCompileQueueWork := base.Debug.CompileQueueWork
	base.Debug.CompileQueueWork = 1
	defer func() { base.Debug.CompileQueueWork = oldCompileQueueWork }()

	sig := types.NewSignature(nil, nil, nil)
	types.CalcSize(sig)

	outer := ir.NewFunc(src.NoXPos, src.NoXPos, types.LocalPkg.Lookup("outer"), types.NewSignature(nil, nil, nil))
	outer.Dcl = []*ir.Name{}
	f := ir.NewNameAt(src.NoXPos, types.LocalPkg.Lookup("f"), sig)
	f.Class = ir.PAUTO
	f.Curfn = outer
	outer.Dcl = append(outer.Dcl, f)

	inner := ir.NewClosureFunc(src.NoXPos, src.NoXPos, ir.OCLOSURE, sig, outer, &ir.Package{}, 0)
	inner.Dcl = []*ir.Name{}
	inner.Body = preWalkNestedBody(8)

	assign := ir.NewAssignStmt(src.NoXPos, f, inner.OClosure)
	assign.SetTypecheck(1)
	outer.Body = ir.Nodes{assign}

	Walk(outer)
	if outer.NumPreWalkNodes != 4 {
		t.Fatalf("outer NumPreWalkNodes = %d, want 4", outer.NumPreWalkNodes)
	}

	Walk(inner)
	if inner.NumPreWalkNodes != 10 {
		t.Fatalf("inner NumPreWalkNodes = %d, want 10", inner.NumPreWalkNodes)
	}
}

func TestWalkPreWalkCountSkippedWhenDisabled(t *testing.T) {
	defer func() { ir.CurFunc = nil }()
	oldCompileQueueWork := base.Debug.CompileQueueWork
	base.Debug.CompileQueueWork = 0
	defer func() { base.Debug.CompileQueueWork = oldCompileQueueWork }()

	fn := preWalkNestedFn("disabled", 8)
	Walk(fn)
	if fn.NumPreWalkNodes != 0 {
		t.Fatalf("disabled: NumPreWalkNodes = %d, want 0", fn.NumPreWalkNodes)
	}
}
