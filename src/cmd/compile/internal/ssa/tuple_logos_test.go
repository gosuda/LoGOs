// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"testing"

	"cmd/compile/internal/types"
)

// The surviving selector must be as wide as its widest duplicate.
func TestTightenTupleSelectorsWidth(t *testing.T) {
	c := testConfig(t)
	i32, i64, u64 := c.config.Types.Int32, c.config.Types.Int64, c.config.Types.UInt64
	for _, tt := range []struct {
		name          string
		op            Op
		a, b          *types.Type
		first, second *types.Type
	}{
		{"Select0 narrow first", OpSelect0, i32, i64, i64, u64},
		{"Select1 narrow first", OpSelect1, i32, i64, u64, i64},
		{"Select0 wide first", OpSelect0, i64, i32, u64, u64},
		{"Select1 wide first", OpSelect1, i64, i32, u64, u64},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fun := c.Fun("entry",
				Bloc("entry",
					Valu("mem", OpInitMem, types.TypeMem, 0, nil),
					Valu("x", OpArg, u64, 0, nil),
					Valu("mul", OpMul64uhilo, types.NewTuple(u64, u64), 0, nil, "x", "x"),
					Valu("a", tt.op, tt.a, 0, nil, "mul"),
					Valu("b", tt.op, tt.b, 0, nil, "mul"),
					Exit("mem")))
			tightenTupleSelectors(fun.f)
			CheckFunc(fun.f)

			a, b := fun.values["a"], fun.values["b"]
			if b.Op != OpCopy || b.Args[0] != a {
				t.Fatalf("b = %s, want copy of %s", b.LongString(), a)
			}
			if a.Type != i64 || b.Type != i64 {
				t.Errorf("selector kinds = %v and %v, want int64", a.Type.Kind(), b.Type.Kind())
			}
			if typ := fun.values["mul"].Type; typ.FieldType(0) != tt.first || typ.FieldType(1) != tt.second {
				t.Errorf("tuple kinds = (%v, %v), want (%v, %v)", typ.FieldType(0).Kind(), typ.FieldType(1).Kind(), tt.first.Kind(), tt.second.Kind())
			}
		})
	}
}
