// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/types"
	"math"
	"testing"
)

func logosHighBitFunc(t *testing.T, a, b *types.Type, factorType *types.Type, c int64) fun {
	t.Helper()
	cfg := testConfigArch(t, "amd64")
	entries := []any{
		Valu("mem", OpInitMem, types.TypeMem, 0, nil),
		Valu("address", OpArg, a.PtrTo(), 0, nil),
		Valu("x", OpArg, b, 0, nil),
		Valu("one", OpConst64, a, 1, nil),
		Valu("factor", OpConst64, factorType, c, nil),
		Valu("add", OpAdd64, a, 0, nil, "one", "x"),
		Valu("mul", OpMul64, a, 0, nil, "add", "factor"),
		Valu("store", OpStore, types.TypeMem, 0, a, "address", "mul", "mem"),
		Exit("store"),
	}
	fn := cfg.Fun("entry", Bloc("entry", entries...))
	fn.f.pass = &pass{name: "middle opt"}
	checkFunc(fn.f)
	return fn
}

func logosEvalHighBit(t *testing.T, v *Value, x uint64) uint64 {
	t.Helper()
	switch v.Op {
	case OpConst64:
		return uint64(v.AuxInt)
	case OpAdd64:
		return logosEvalHighBit(t, v.Args[0], x) + logosEvalHighBit(t, v.Args[1], x)
	case OpMul64:
		return logosEvalHighBit(t, v.Args[0], x) * logosEvalHighBit(t, v.Args[1], x)
	case OpLsh64x64:
		if v.Args[1].Op != OpConst64 {
			t.Fatalf("shift count is not constant: %v", v.LongString())
		}
		return logosEvalHighBit(t, v.Args[0], x) << uint64(v.Args[1].AuxInt)
	case OpArg:
		return x
	}
	t.Fatalf("unexpected value %v", v.LongString())
	return 0
}

func logosCheckHighBitAdd(t *testing.T, fn fun, add *Value, a, b *types.Type) {
	t.Helper()
	if add.Type != a {
		t.Fatalf("add %v has type %v, want %v", add.LongString(), add.Type, a)
	}
	parts := logosOperandsByOp(t, add, OpConst64, OpArg)
	if parts[0].Type != a || parts[0].AuxInt != 1 {
		t.Fatalf("increment %v has type %v aux %d, want %v aux 1", parts[0].LongString(), parts[0].Type, parts[0].AuxInt, a)
	}
	if parts[1] != fn.values["x"] || parts[1].Type != b {
		t.Fatalf("add operand %v has type %v, want x of type %v", parts[1].LongString(), parts[1].Type, b)
	}
}

func TestNamedHighBitPower(t *testing.T) {
	a := logosNamedIntType("HighBitA", testTypes.UInt64)
	b := logosNamedIntType("HighBitB", testTypes.UInt64)
	factor := logosNamedIntType("HighBitFactor", testTypes.UInt64)

	t.Run("high-bit-shifts-increment", func(t *testing.T) {
		fn := logosHighBitFunc(t, a, b, factor, math.MinInt64)
		logosMeasureMulAdd(t, fn.f)
		result := logosStoredResult(t, fn)
		if result.Type != a || result.Op != OpLsh64x64 {
			t.Fatalf("result %v has type %v op %v, want %v shift", result.LongString(), result.Type, result.Op, a)
		}
		if len(result.Args) != 2 {
			t.Fatalf("shift %v has %d args, want 2", result.LongString(), len(result.Args))
		}
		shifted, count := result.Args[0], result.Args[1]
		if count.Op != OpConst64 || count.AuxInt != 63 {
			t.Fatalf("shift count %v has op %v aux %d, want constant 63", count.LongString(), count.Op, count.AuxInt)
		}
		if shifted.Op != OpAdd64 {
			t.Fatalf("shifted value %v has op %v, want the increment add kept before the shift", shifted.LongString(), shifted.Op)
		}
		logosCheckHighBitAdd(t, fn, shifted, a, b)
		for _, x := range []uint64{0, 1, 2, 1 << 63, math.MaxUint64} {
			if got, want := logosEvalHighBit(t, result, x), (x+1)<<63; got != want {
				t.Fatalf("x=%d: got %d, want %d", x, got, want)
			}
		}
	})

	t.Run("control-nonpower-distributes", func(t *testing.T) {
		fn := logosHighBitFunc(t, a, b, a, 3)
		logosMeasureMulAdd(t, fn.f)
		result := logosStoredResult(t, fn)
		if result.Type != a || result.Op != OpAdd64 {
			t.Fatalf("result %v has type %v op %v, want %v distributed add", result.LongString(), result.Type, result.Op, a)
		}
		parts := logosOperandsByOp(t, result, OpConst64, OpMul64)
		if parts[0].Type != a || parts[0].AuxInt != 3 {
			t.Fatalf("distributed constant %v has type %v aux %d, want %v aux 3", parts[0].LongString(), parts[0].Type, parts[0].AuxInt, a)
		}
		if parts[1].Type != a || parts[1].Op != OpMul64 {
			t.Fatalf("distributed term %v has type %v op %v, want %v multiply", parts[1].LongString(), parts[1].Type, parts[1].Op, a)
		}
		mulParts := logosOperandsByOp(t, parts[1], OpConst64, OpArg)
		if mulParts[0].Type != a || mulParts[0].AuxInt != 3 {
			t.Fatalf("mul constant %v has type %v aux %d, want %v aux 3", mulParts[0].LongString(), mulParts[0].Type, mulParts[0].AuxInt, a)
		}
		if mulParts[1] != fn.values["x"] || mulParts[1].Type != b {
			t.Fatalf("mul operand %v has type %v, want x of type %v", mulParts[1].LongString(), mulParts[1].Type, b)
		}
		for _, x := range []uint64{0, 1, 2, 1 << 63, math.MaxUint64} {
			if got, want := logosEvalHighBit(t, result, x), (x+1)*3; got != want {
				t.Fatalf("x=%d: got %d, want %d", x, got, want)
			}
		}
	})

	t.Run("control-mismatched-sign-stays-multiply", func(t *testing.T) {
		fn := logosHighBitFunc(t, a, b, testTypes.Int64, 3)
		logosMeasureMulAdd(t, fn.f)
		result := logosStoredResult(t, fn)
		if result.Type != a || result.Op != OpMul64 {
			t.Fatalf("result %v has type %v op %v, want %v multiply", result.LongString(), result.Type, result.Op, a)
		}
		parts := logosOperandsByOp(t, result, OpAdd64, OpConst64)
		if parts[1].Type != testTypes.Int64 || parts[1].AuxInt != 3 {
			t.Fatalf("factor %v has type %v aux %d, want %v aux 3", parts[1].LongString(), parts[1].Type, parts[1].AuxInt, testTypes.Int64)
		}
		logosCheckHighBitAdd(t, fn, parts[0], a, b)
	})
}
