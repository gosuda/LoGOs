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
	t.Cleanup(func() { compilequeue = oldQueue })
	defer func() { ir.CurFunc = nil }()

	newFunc := func(name string, depth int) *ir.Func {
		fn := ir.NewFunc(src.NoXPos, src.NoXPos, types.LocalPkg.Lookup(name), types.NewSignature(nil, nil, nil))
		fn.Dcl = []*ir.Name{}
		body := ir.Nodes{ir.NewReturnStmt(src.NoXPos, nil)}
		for range depth {
			blk := ir.NewBlockStmt(src.NoXPos, nil)
			blk.List = body
			body = ir.Nodes{blk}
		}
		fn.Body = body
		if len(fn.Body) != 1 {
			t.Fatalf("%s: len(Body) = %d, want 1", name, len(fn.Body))
		}
		walk.Walk(fn)
		return fn
	}
	shallow := newFunc("shallow", 0)
	mid := newFunc("mid", 7)
	deep := newFunc("deep", 32)

	if !(shallow.NumPreWalkNodes < mid.NumPreWalkNodes && mid.NumPreWalkNodes < deep.NumPreWalkNodes) {
		t.Fatalf("weights shallow=%d mid=%d deep=%d, want strictly increasing",
			shallow.NumPreWalkNodes, mid.NumPreWalkNodes, deep.NumPreWalkNodes)
	}

	compilequeue = []*ir.Func{shallow, deep, mid}
	sortCompileQueue()
	slices.Reverse(compilequeue)
	if !slices.Equal(compilequeue, []*ir.Func{deep, mid, shallow}) {
		var got []string
		for _, fn := range compilequeue {
			got = append(got, ir.FuncName(fn))
		}
		t.Fatalf("pop order = %v, want [deep mid shallow]", got)
	}
}
