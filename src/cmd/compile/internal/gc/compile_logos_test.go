// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gc

import (
	"os"
	"slices"
	"testing"

	"cmd/compile/internal/amd64"
	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/ssagen"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
	"cmd/compile/internal/walk"
	"cmd/internal/obj"
	"cmd/internal/src"
)

func TestMain(m *testing.M) {
	amd64.Init(&ssagen.Arch)
	base.Ctxt = obj.Linknew(ssagen.Arch.LinkArch)
	types.LocalPkg = types.NewPkg("p", "p")
	types.PtrSize = 8
	types.RegSize = 8
	types.MaxWidth = 1 << 50
	typecheck.InitUniverse()
	typecheck.InitRuntime()
	os.Exit(m.Run())
}

func TestSortCompileQueueLargestFirst(t *testing.T) {
	oldQueue := compilequeue
	oldWork := base.Debug.CompileQueueWork
	t.Cleanup(func() { compilequeue = oldQueue })
	t.Cleanup(func() { base.Debug.CompileQueueWork = oldWork })
	base.Debug.CompileQueueWork = 1
	defer func() { ir.CurFunc = nil }()

	newFunc := func(name string, numStmts, depth int) *ir.Func {
		fn := ir.NewFunc(src.NoXPos, src.NoXPos, types.LocalPkg.Lookup(name), types.NewSignature(nil, nil, nil))
		fn.Dcl = []*ir.Name{}
		var body ir.Nodes
		for range numStmts {
			stmt := ir.Nodes{ir.NewReturnStmt(src.NoXPos, nil)}
			for range depth {
				blk := ir.NewBlockStmt(src.NoXPos, nil)
				blk.List = stmt
				stmt = ir.Nodes{blk}
			}
			body = append(body, stmt...)
		}
		fn.Body = body
		if len(fn.Body) != numStmts {
			t.Fatalf("%s: len(Body) = %d, want %d", name, len(fn.Body), numStmts)
		}
		walk.Walk(fn)
		return fn
	}
	wide := newFunc("wide", 8, 0)
	mid := newFunc("mid", 3, 7)
	deep := newFunc("deep", 1, 32)

	if !(len(wide.Body) > len(mid.Body) && len(mid.Body) > len(deep.Body)) {
		t.Fatalf("body lengths wide=%d mid=%d deep=%d, want strictly decreasing",
			len(wide.Body), len(mid.Body), len(deep.Body))
	}
	if !(wide.NumPreWalkNodes < mid.NumPreWalkNodes && mid.NumPreWalkNodes < deep.NumPreWalkNodes) {
		t.Fatalf("weights wide=%d mid=%d deep=%d, want strictly increasing",
			wide.NumPreWalkNodes, mid.NumPreWalkNodes, deep.NumPreWalkNodes)
	}

	tests := []struct {
		name    string
		work    int
		want    []*ir.Func
		wantPop string
	}{
		{"CompileQueueWork=0", 0, []*ir.Func{wide, mid, deep}, "[wide mid deep]"},
		{"CompileQueueWork=1", 1, []*ir.Func{deep, mid, wide}, "[deep mid wide]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base.Debug.CompileQueueWork = tc.work
			compilequeue = []*ir.Func{mid, deep, wide}
			orderCompileQueue()
			slices.Reverse(compilequeue)
			if !slices.Equal(compilequeue, tc.want) {
				var got []string
				for _, fn := range compilequeue {
					got = append(got, ir.FuncName(fn))
				}
				t.Fatalf("pop order = %v, want %s", got, tc.wantPop)
			}
		})
	}
}
