// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/ir"
	"cmd/compile/internal/types"
	"cmd/internal/src"
	"fmt"
	"math"
	"testing"
)

func logosNamedIntType(name string, underlying *types.Type) *types.Type {
	pkg := types.NewPkg("logos/named", "named")
	n := ir.NewDeclNameAt(src.NoXPos, ir.OTYPE, pkg.Lookup(name))
	typ := types.NewNamed(n)
	n.SetType(typ)
	n.SetTypecheck(1)
	typ.SetUnderlying(underlying)
	return typ
}

type logosMulAddOps struct {
	constOp, addOp, mulOp Op
}

type logosMulAddCase struct {
	logosMulAddOps
	typ, multiplier *types.Type
	c, d            int64
	depth           int
}

func logosMulAddFunc(t *testing.T, arch string, tc logosMulAddCase) fun {
	t.Helper()
	cfg := testConfigArch(t, arch)
	entries := []any{
		Valu("mem", OpInitMem, types.TypeMem, 0, nil),
		Valu("address", OpArg, tc.typ.PtrTo(), 0, nil),
		Valu("x", OpArg, tc.typ, 0, nil),
		Valu("even", tc.constOp, tc.multiplier, tc.c, nil),
		Valu("d", tc.constOp, tc.typ, tc.d, nil),
	}
	prev := "x"
	for i := range tc.depth {
		add := fmt.Sprintf("add%d", i)
		mul := fmt.Sprintf("mul%d", i)
		entries = append(entries,
			Valu(add, tc.addOp, tc.typ, 0, nil, "d", prev),
			Valu(mul, tc.mulOp, tc.typ, 0, nil, "even", add))
		prev = mul
	}
	entries = append(entries,
		Valu("store", OpStore, types.TypeMem, 0, tc.typ, "address", prev, "mem"),
		Exit("store"))
	fn := cfg.Fun("entry", Bloc("entry", entries...))
	fn.f.pass = &pass{name: "opt"}
	checkFunc(fn.f)
	return fn
}

func logosStoredResult(t *testing.T, fn fun) *Value {
	t.Helper()
	checkFunc(fn.f)
	b := fn.f.Entry
	if b.Kind != BlockExit || b.NumControls() != 1 || b.Controls[0].Op != OpStore {
		t.Fatalf("expected one live exit store, got %v", b.LongString())
	}
	return b.Controls[0].Args[1]
}

type logosMulAddInt interface {
	int8 | uint8 | int16 | uint16 | int32 | uint32 | int64 | uint64
}

func logosSignExtendAux(bits int, u uint64) int64 {
	shift := uint(64 - bits)
	return int64(u<<shift) >> shift
}

func logosAuxBits(t *types.Type) int {
	return int(t.Underlying().Size() * 8)
}

func logosExpectedDistribute(tc logosMulAddCase) bool {
	root := tc.typ.Underlying()
	factor := tc.multiplier.Underlying()
	if !root.IsInteger() || !factor.IsInteger() {
		return false
	}
	if root.Size() != factor.Size() || root.IsSigned() != factor.IsSigned() {
		return false
	}
	return !isPowerOfTwo(tc.c)
}

func logosCheckMulAdd[T logosMulAddInt](t *testing.T, fn fun, tc logosMulAddCase, max T) *Value {
	t.Helper()
	result := logosStoredResult(t, fn)
	var eval func(*Value, T) T
	eval = func(v *Value, x T) T {
		wantType := tc.typ
		if v == fn.values["even"] {
			wantType = tc.multiplier
		}
		if v.Type != wantType {
			t.Fatalf("%v has type %v, want %v", v.LongString(), v.Type, wantType)
		}
		switch v.Op {
		case tc.constOp:
			return T(v.AuxInt)
		case tc.addOp:
			return eval(v.Args[0], x) + eval(v.Args[1], x)
		case tc.mulOp:
			return eval(v.Args[0], x) * eval(v.Args[1], x)
		case OpArg:
			if v == fn.values["x"] {
				return x
			}
		}
		t.Fatalf("unexpected live operand %v", v.LongString())
		return 0
	}
	for _, x := range []T{0, 1, ^T(0), ^max, max, max - 1, max/2 + 1} {
		want := x
		for range tc.depth {
			want = T(tc.c) * (T(tc.d) + want)
		}
		if got := eval(result, x); got != want {
			t.Fatalf("x=%d depth=%d: got %d, want %d", x, tc.depth, got, want)
		}
	}
	return result
}

func logosOperandsByOp(t *testing.T, v *Value, ops ...Op) []*Value {
	t.Helper()
	found := make([]*Value, len(ops))
	for _, a := range v.Args {
		slot := -1
		for i, op := range ops {
			if a.Op == op {
				slot = i
			}
		}
		if slot < 0 || found[slot] != nil {
			t.Fatalf("unexpected operand %v in %v", a.LongString(), v.LongString())
		}
		found[slot] = a
	}
	for i, a := range found {
		if a == nil {
			t.Fatalf("missing %v operand in %v", ops[i], v.LongString())
		}
	}
	return found
}

func logosCheckMulAddShape(t *testing.T, tc logosMulAddCase, result *Value) {
	t.Helper()
	if result.Type != tc.typ {
		t.Fatalf("result %v has type %v, want root %v", result.LongString(), result.Type, tc.typ)
	}
	if logosExpectedDistribute(tc) {
		logosCheckDistributedShape(t, tc, result)
	} else {
		logosCheckUndistributedShape(t, tc, result)
	}
}

func logosCheckUndistributedShape(t *testing.T, tc logosMulAddCase, result *Value) {
	t.Helper()
	if result.Op != tc.mulOp {
		t.Fatalf("expected undistributed multiply, got %v", result.LongString())
	}
	parts := logosOperandsByOp(t, result, tc.constOp, tc.addOp)
	konst, add := parts[0], parts[1]
	if konst.Type != tc.multiplier || konst.AuxInt != tc.c {
		t.Fatalf("factor constant %v has type %v aux %d, want %v aux %d",
			konst.LongString(), konst.Type, konst.AuxInt, tc.multiplier, tc.c)
	}
	if add.Type != tc.typ {
		t.Fatalf("add %v has type %v, want root %v", add.LongString(), add.Type, tc.typ)
	}
	if tc.depth == 1 {
		parts := logosOperandsByOp(t, add, tc.constOp, OpArg)
		if parts[0].Type != tc.typ || parts[0].AuxInt != tc.d {
			t.Fatalf("expected root-typed d constant %d in %v, got %v", tc.d, add.LongString(), parts[0].LongString())
		}
	}
}

func logosCheckDistributedShape(t *testing.T, tc logosMulAddCase, result *Value) {
	t.Helper()
	if result.Op != tc.addOp {
		t.Fatalf("expected distributed add, got %v", result.LongString())
	}
	parts := logosOperandsByOp(t, result, tc.constOp, tc.mulOp)
	konst, mul := parts[0], parts[1]
	if konst.Type != tc.typ {
		t.Fatalf("distributed constant %v has type %v, want root %v", konst.LongString(), konst.Type, tc.typ)
	}
	if mul.Type != tc.typ {
		t.Fatalf("distributed product %v has type %v, want root %v", mul.LongString(), mul.Type, tc.typ)
	}
	if tc.depth == 1 {
		logosCheckDistributedSingle(t, tc, konst, mul)
	}
}

func logosCheckDistributedSingle(t *testing.T, tc logosMulAddCase, konst, mul *Value) {
	t.Helper()
	var mulConst, inner *Value
	for _, a := range mul.Args {
		if a.Op == tc.constOp {
			mulConst = a
		} else {
			inner = a
		}
	}
	if mulConst == nil || inner == nil {
		t.Fatalf("expected constant factor in product %v", mul.LongString())
	}
	if mulConst.Type != tc.typ {
		t.Fatalf("distributed factor constant %v has type %v, want root %v", mulConst.LongString(), mulConst.Type, tc.typ)
	}
	if inner.Type != tc.typ || inner.Op != OpArg {
		t.Fatalf("expected product of root-typed x in %v, got %v", mul.LongString(), inner.LongString())
	}
	wantProd := logosSignExtendAux(logosAuxBits(tc.typ), uint64(tc.c)*uint64(tc.d))
	if konst.AuxInt != wantProd {
		t.Fatalf("distributed constant aux %d, want %d (c*d truncated to width)", konst.AuxInt, wantProd)
	}
	if mulConst.AuxInt != tc.c {
		t.Fatalf("distributed factor constant aux %d, want %d", mulConst.AuxInt, tc.c)
	}
}

func logosTestMulAdd[T logosMulAddInt](t *testing.T, underlying, opposite *types.Type, ops logosMulAddOps, max T) {
	t.Helper()
	name := fmt.Sprintf("%T", max)
	typ := logosNamedIntType("Root"+name, underlying)
	other := logosNamedIntType("Factor"+name, underlying)
	oppFactor := logosNamedIntType("OppositeFactor"+name, opposite)
	bits := int(underlying.Size() * 8)
	var maxBits uint64
	switch {
	case underlying.IsSigned():
		maxBits = uint64(1)<<(bits-1) - 1
	case bits == 64:
		maxBits = ^uint64(0)
	default:
		maxBits = uint64(1)<<bits - 1
	}
	d := logosSignExtendAux(bits, maxBits)
	for _, test := range []struct {
		name   string
		factor *types.Type
		c      int64
		depth  int
	}{
		{"single", typ, 3, 1},
		{"mixed-single", other, 3, 1},
		{"nested", typ, 3, 3},
		{"mixed-nested", other, 3, 3},
		{"mixed-pow2", other, 4, 1},
		{"pow2", typ, 4, 1},
		{"mixed-opposite-sign", oppFactor, 3, 1},
		{"mixed-opposite-sign-nested", oppFactor, 3, 3},
	} {
		t.Run(name+"/"+test.name, func(t *testing.T) {
			tc := logosMulAddCase{ops, typ, test.factor, test.c, d, test.depth}
			fn := logosMulAddFunc(t, "amd64", tc)
			opt(fn.f)
			result := logosCheckMulAdd(t, fn, tc, max)
			logosCheckMulAddShape(t, tc, result)
		})
	}
}

func TestLogosNamedMulAddDistribute(t *testing.T) {
	ops8 := logosMulAddOps{OpConst8, OpAdd8, OpMul8}
	ops16 := logosMulAddOps{OpConst16, OpAdd16, OpMul16}
	ops32 := logosMulAddOps{OpConst32, OpAdd32, OpMul32}
	ops64 := logosMulAddOps{OpConst64, OpAdd64, OpMul64}
	logosTestMulAdd(t, testTypes.Int8, testTypes.UInt8, ops8, int8(math.MaxInt8))
	logosTestMulAdd(t, testTypes.UInt8, testTypes.Int8, ops8, uint8(math.MaxUint8))
	logosTestMulAdd(t, testTypes.Int16, testTypes.UInt16, ops16, int16(math.MaxInt16))
	logosTestMulAdd(t, testTypes.UInt16, testTypes.Int16, ops16, uint16(math.MaxUint16))
	logosTestMulAdd(t, testTypes.Int32, testTypes.UInt32, ops32, int32(math.MaxInt32))
	logosTestMulAdd(t, testTypes.UInt32, testTypes.Int32, ops32, uint32(math.MaxUint32))
	logosTestMulAdd(t, testTypes.Int64, testTypes.UInt64, ops64, int64(math.MaxInt64))
	logosTestMulAdd(t, testTypes.UInt64, testTypes.Int64, ops64, uint64(math.MaxUint64))
}

func TestLogosNamedMulAddPointerNoDistribute(t *testing.T) {
	ops64 := logosMulAddOps{OpConst64, OpAdd64, OpMul64}
	root := logosNamedIntType("PointerRoot", testTypes.Int64.PtrTo())
	factor := logosNamedIntType("PointerFactor", testTypes.Int64.PtrTo())
	tc := logosMulAddCase{ops64, root, factor, 3, 5, 1}
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			fn := logosMulAddFunc(t, arch, tc)
			opt(fn.f)
			result := logosCheckMulAdd(t, fn, tc, int64(math.MaxInt64))
			logosCheckMulAddShape(t, tc, result)
		})
	}
}
