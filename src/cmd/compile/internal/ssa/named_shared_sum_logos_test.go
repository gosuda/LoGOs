// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/types"
	"math"
	"testing"
)

func TestNamedSharedSumDistribution(t *testing.T) {
	const factor = int64(123456789)
	const offset = int64(1)

	root := logosNamedIntType("SharedSumRoot", testTypes.Int64)
	factorType := logosNamedIntType("SharedSumFactor", testTypes.Int64)

	build := func(t *testing.T, arch string, shared bool) fun {
		t.Helper()
		cfg := testConfigArch(t, arch)
		entries := []any{
			Valu("mem", OpInitMem, types.TypeMem, 0, nil),
			Valu("addrResult", OpArg, root.PtrTo(), 0, nil),
			Valu("addrSum", OpArg, root.PtrTo(), 0, nil),
			Valu("x", OpArg, root, 0, nil),
			Valu("factor", OpConst64, factorType, factor, nil),
			Valu("offset", OpConst64, root, offset, nil),
			Valu("sum", OpAdd64, root, 0, nil, "offset", "x"),
			Valu("result", OpMul64, root, 0, nil, "factor", "sum"),
			Valu("storeResult", OpStore, types.TypeMem, 0, root, "addrResult", "result", "mem"),
		}
		exit := "storeResult"
		if shared {
			entries = append(entries,
				Valu("storeSum", OpStore, types.TypeMem, 0, root, "addrSum", "sum", "storeResult"))
			exit = "storeSum"
		}
		entries = append(entries, Exit(exit))
		fn := cfg.Fun("entry", Bloc("entry", entries...))
		fn.f.pass = &pass{name: "opt"}
		checkFunc(fn.f)
		return fn
	}

	liveValues := func(f *Func) []*Value {
		seen := make(map[*Value]bool)
		var values []*Value
		var visit func(v *Value)
		visit = func(v *Value) {
			if v == nil || seen[v] {
				return
			}
			seen[v] = true
			values = append(values, v)
			for _, a := range v.Args {
				visit(a)
			}
		}
		for _, b := range f.Blocks {
			for _, v := range b.ControlValues() {
				visit(v)
			}
		}
		return values
	}

	countRefs := func(f *Func, target *Value) int {
		n := 0
		for _, v := range liveValues(f) {
			for _, a := range v.Args {
				if a == target {
					n++
				}
			}
		}
		return n
	}

	countOp := func(f *Func, op Op) []*Value {
		var found []*Value
		for _, v := range liveValues(f) {
			if v.Op == op {
				found = append(found, v)
			}
		}
		return found
	}

	findStored := func(t *testing.T, fn fun, addrName string) *Value {
		t.Helper()
		addr := fn.values[addrName]
		for _, v := range liveValues(fn.f) {
			if v.Op == OpStore && len(v.Args) == 3 && v.Args[0] == addr {
				return v.Args[1]
			}
		}
		t.Fatalf("no live store to %s", addrName)
		return nil
	}

	var eval func(fn fun, v *Value, x int64) int64
	eval = func(fn fun, v *Value, x int64) int64 {
		switch v.Op {
		case OpConst64:
			return v.AuxInt
		case OpAdd64:
			return eval(fn, v.Args[0], x) + eval(fn, v.Args[1], x)
		case OpMul64:
			return eval(fn, v.Args[0], x) * eval(fn, v.Args[1], x)
		case OpArg:
			if v == fn.values["x"] {
				return x
			}
		}
		t.Fatalf("unexpected live operand %v", v.LongString())
		return 0
	}

	samples := []int64{0, 1, -1, 2, 1234567, math.MaxInt64, math.MinInt64}

	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch+"/shared", func(t *testing.T) {
			fn := build(t, arch, true)
			if n := countRefs(fn.f, fn.values["sum"]); n != 2 {
				t.Fatalf("precondition: shared sum has %d references before opt, want 2 (multiply and store)", n)
			}
			opt(fn.f)
			checkFunc(fn.f)

			if adds := countOp(fn.f, OpAdd64); len(adds) != 1 {
				desc := ""
				for i, v := range adds {
					if i > 0 {
						desc += "; "
					}
					desc += v.LongString()
				}
				t.Fatalf("shared sum: %d live OpAdd64 values after opt, want 1 (the shared sum itself); "+
					"distribution left the stored sum live and introduced a second addition: %s", len(adds), desc)
			}

			result := findStored(t, fn, "addrResult")
			if result.Op != OpMul64 {
				t.Fatalf("shared sum: expected undistributed multiply, got %v; "+
					"distributing %d*(%d+x) introduces a second live addition while the stored sum remains live",
					result.LongString(), factor, offset)
			}
			parts := logosOperandsByOp(t, result, OpConst64, OpAdd64)
			konst, sum := parts[0], parts[1]
			if konst.Type != factorType || konst.AuxInt != factor {
				t.Fatalf("shared sum: factor constant %v has type %v aux %d, want %v aux %d",
					konst.LongString(), konst.Type, konst.AuxInt, factorType, factor)
			}
			if sum.Type != root {
				t.Fatalf("shared sum: add %v has type %v, want root %v", sum.LongString(), sum.Type, root)
			}
			sumParts := logosOperandsByOp(t, sum, OpConst64, OpArg)
			if sumParts[0].Type != root || sumParts[0].AuxInt != offset {
				t.Fatalf("shared sum: expected root-typed offset constant %d in %v, got %v",
					offset, sum.LongString(), sumParts[0].LongString())
			}
			if sumParts[1] != fn.values["x"] {
				t.Fatalf("shared sum: expected x operand in %v, got %v", sum.LongString(), sumParts[1].LongString())
			}

			storedSum := findStored(t, fn, "addrSum")
			if storedSum != sum {
				t.Fatalf("shared sum: stored value %v is not the multiply operand sum %v; "+
					"the original sum must remain the single live addition", storedSum.LongString(), sum.LongString())
			}
			if n := countRefs(fn.f, sum); n != 2 {
				t.Fatalf("shared sum: sum has %d references after opt, want 2 (multiply and store)", n)
			}
			for _, x := range samples {
				if got, want := eval(fn, result, x), factor*(x+offset); got != want {
					t.Fatalf("shared sum: x=%d result got %d, want %d", x, got, want)
				}
				if got, want := eval(fn, storedSum, x), x+offset; got != want {
					t.Fatalf("shared sum: x=%d stored sum got %d, want %d", x, got, want)
				}
			}
		})

		t.Run(arch+"/single-use", func(t *testing.T) {
			fn := build(t, arch, false)
			if n := countRefs(fn.f, fn.values["sum"]); n != 1 {
				t.Fatalf("precondition: single-use sum has %d references before opt, want 1 (multiply only)", n)
			}
			opt(fn.f)
			checkFunc(fn.f)

			result := findStored(t, fn, "addrResult")
			if result.Op != OpAdd64 {
				t.Fatalf("single-use control: expected distributed add, got %v; "+
					"the identical single-use shape must still distribute", result.LongString())
			}
			parts := logosOperandsByOp(t, result, OpConst64, OpMul64)
			konst, mul := parts[0], parts[1]
			if konst.Type != root || konst.AuxInt != factor*offset {
				t.Fatalf("single-use control: distributed constant %v has type %v aux %d, want %v aux %d",
					konst.LongString(), konst.Type, konst.AuxInt, root, factor*offset)
			}
			if mul.Type != root {
				t.Fatalf("single-use control: product %v has type %v, want root %v", mul.LongString(), mul.Type, root)
			}
			mulParts := logosOperandsByOp(t, mul, OpConst64, OpArg)
			if mulParts[0].Type != root || mulParts[0].AuxInt != factor {
				t.Fatalf("single-use control: factor constant %v has type %v aux %d, want %v aux %d",
					mulParts[0].LongString(), mulParts[0].Type, mulParts[0].AuxInt, root, factor)
			}
			if mulParts[1] != fn.values["x"] {
				t.Fatalf("single-use control: expected x operand in %v, got %v", mul.LongString(), mulParts[1].LongString())
			}
			if adds := countOp(fn.f, OpAdd64); len(adds) != 1 {
				t.Fatalf("single-use control: %d live OpAdd64 values after opt, want 1 (the distributed addition)", len(adds))
			}
			for _, x := range samples {
				if got, want := eval(fn, result, x), factor*(x+offset); got != want {
					t.Fatalf("single-use control: x=%d result got %d, want %d", x, got, want)
				}
			}
		})
	}
}
