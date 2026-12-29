// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/ir"
	"cmd/compile/internal/types"
	"cmd/internal/obj"
	"cmd/internal/src"
	"testing"
)

func TestLogosProveCompoundBooleanAndCondSelect(t *testing.T) {
	c := testConfig(t)
	i64 := c.config.Types.Int64
	u64 := c.config.Types.UInt64
	u8 := c.config.Types.UInt8
	bType := c.config.Types.Bool

	t.Run("compound_and_or_not_bounds_elim", func(t *testing.T) {
		build := func() fun {
			return c.Fun("entry",
				Bloc("entry",
					Valu("mem", OpInitMem, types.TypeMem, 0, nil),
					Valu("i", OpArg, i64, 0, nil),
					Valu("n", OpArg, i64, 8, nil),
					Valu("zero", OpConst64, i64, 0, nil),
					Valu("neg", OpLess64, bType, 0, nil, "i", "zero"),
					Valu("nonNeg", OpNot, bType, 0, nil, "neg"),
					Valu("inLen", OpLess64, bType, 0, nil, "i", "n"),
					Valu("both", OpAndB, bType, 0, nil, "nonNeg", "inLen"),
					Valu("bothCopy", OpCopy, bType, 0, nil, "both"),
					If("bothCopy", "inbounds", "exit")),
				Bloc("inbounds",
					Valu("chk", OpIsInBounds, bType, 0, nil, "i", "n"),
					If("chk", "ok", "fail")),
				Bloc("ok",
					Goto("exit")),
				Bloc("fail",
					Exit("mem")),
				Bloc("exit",
					Exit("mem")))
		}

		// At -O=1, prove does not unpack compound OpAndB/OpNot controls.
		setLogosTierFlags(t, 0, 0)
		fnO1 := build()
		prove(fnO1.f)
		if fnO1.blocks["inbounds"].Kind != BlockIf {
			t.Fatalf("expected -O=1 inbounds block to stay BlockIf, got %v", fnO1.blocks["inbounds"].Kind)
		}

		// At -O=2, prove unpacks Copy(AndB(Not(i < 0), i < n)) and folds OpIsInBounds.
		setLogosTierFlags(t, 1, 0)
		fnO2 := build()
		prove(fnO2.f)
		if fnO2.blocks["inbounds"].Kind != BlockFirst {
			t.Fatalf("expected -O=2 prove to fold OpIsInBounds to BlockFirst, got %v", fnO2.blocks["inbounds"].Kind)
		}
	})

	t.Run("condselect_and_dynamic_and_ctz_intervals", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("c", OpArg, bType, 0, nil),
				Valu("x", OpArg, u64, 8, nil),
				Valu("m", OpArg, u64, 16, nil),
				Valu("nz", OpArg, u8, 24, nil),
				Valu("three", OpConst64, u64, 3, nil),
				Valu("seven", OpConst64, u64, 7, nil),
				Valu("eight", OpConst64, u64, 8, nil),
				Valu("sel", OpCondSelect, u64, 0, nil, "three", "seven", "c"),
				Valu("selLt8", OpLess64U, bType, 0, nil, "sel", "eight"),
				Valu("mLt8", OpLess64U, bType, 0, nil, "m", "eight"),
				If("mLt8", "bounded", "exit")),
			Bloc("bounded",
				Valu("masked", OpAnd64, u64, 0, nil, "x", "m"),
				Valu("maskLt8", OpLess64U, bType, 0, nil, "masked", "eight"),
				Valu("tz", OpCtz8NonZero, u64, 0, nil, "nz"),
				Valu("tzLt8", OpLess64U, bType, 0, nil, "tz", "eight"),
				Valu("all1", OpAndB, bType, 0, nil, "selLt8", "maskLt8"),
				Valu("all2", OpAndB, bType, 0, nil, "all1", "tzLt8"),
				If("all2", "ok", "fail")),
			Bloc("ok",
				Goto("exit")),
			Bloc("fail",
				Exit("mem")),
			Bloc("exit",
				Exit("mem")))

		prove(fn.f)
		if fn.blocks["bounded"].Kind != BlockFirst {
			t.Fatalf("expected prove to prove CondSelect/And64/Ctz8NonZero < 8 and fold branch, got %v", fn.blocks["bounded"].Kind)
		}
	})
}

func TestLogosFuseContiguousBoundaryAndWrappedRedirect(t *testing.T) {
	c := testConfig(t)
	u64 := c.config.Types.UInt64
	i64 := c.config.Types.Int64
	bType := c.config.Types.Bool

	t.Run("contiguous_eq_multi_bit_and_wraparound", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		// (x == 3) || (x == 4) => Less64U(Sub64(x, 3), 2)
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("x", OpArg, u64, 0, nil),
				Valu("c3", OpConst64, u64, 3, nil),
				Valu("c4", OpConst64, u64, 4, nil),
				Valu("eq3", OpEq64, bType, 0, nil, "x", "c3"),
				If("eq3", "hit", "second")),
			Bloc("second",
				Valu("eq4", OpEq64, bType, 0, nil, "x", "c4"),
				If("eq4", "hit", "miss")),
			Bloc("hit",
				Exit("mem")),
			Bloc("miss",
				Exit("mem")))

		fuseEarly(fn.f)
		ctl := fn.f.Entry.Controls[0]
		if fn.f.Entry.Kind != BlockIf || ctl.Op != OpLess64U {
			t.Fatalf("expected fused Less64U control in entry, got kind=%v ctl=%v", fn.f.Entry.Kind, ctl)
		}
		if ctl.Args[0].Op != OpSub64 || ctl.Args[1].AuxInt != 2 {
			t.Fatalf("expected Less64U(Sub64(x, 3), 2), got %s", ctl.LongString())
		}

		// Wraparound pair: (y != -1) && (y != 0) => Less64U(1, Sub64(y, -1))
		fnWrap := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("y", OpArg, i64, 0, nil),
				Valu("neg1", OpConst64, i64, -1, nil),
				Valu("zero", OpConst64, i64, 0, nil),
				Valu("neqNeg1", OpNeq64, bType, 0, nil, "y", "neg1"),
				If("neqNeg1", "second", "miss")),
			Bloc("second",
				Valu("neq0", OpNeq64, bType, 0, nil, "y", "zero"),
				If("neq0", "hit", "miss")),
			Bloc("hit",
				Exit("mem")),
			Bloc("miss",
				Exit("mem")))

		fuseEarly(fnWrap.f)
		ctlW := fnWrap.f.Entry.Controls[0]
		if ctlW.Op != OpLess64U || ctlW.Args[0].AuxInt != 1 || ctlW.Args[1].Op != OpSub64 {
			t.Fatalf("expected Less64U(1, Sub64(y, -1)), got %s", ctlW.LongString())
		}
	})

	t.Run("boundary_neq_zero_range_collapse", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		// u != 0 && u < 10 => fused in early fuse, then collapsed by opt to Less64U(Add64(u, -1), 9)
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("u", OpArg, u64, 0, nil),
				Valu("c0", OpConst64, u64, 0, nil),
				Valu("c10", OpConst64, u64, 10, nil),
				Valu("nz", OpNeq64, bType, 0, nil, "u", "c0"),
				If("nz", "second", "out")),
			Bloc("second",
				Valu("lt10", OpLess64U, bType, 0, nil, "u", "c10"),
				If("lt10", "in", "out")),
			Bloc("in",
				Exit("mem")),
			Bloc("out",
				Exit("mem")))

		fuseEarly(fn.f)
		opt(fn.f)
		ctl := fn.f.Entry.Controls[0]
		if ctl.Op != OpLess64U || ctl.Args[1].AuxInt != 9 {
			t.Fatalf("expected Less64U(..., 9), got %s", ctl.LongString())
		}
		shifted := ctl.Args[0]
		hasMinusOne := shifted.Op == OpAdd64 && (shifted.Args[0].AuxInt == -1 || shifted.Args[1].AuxInt == -1)
		if !hasMinusOne {
			t.Fatalf("expected Add64 with -1 on range shift, got %s", shifted.LongString())
		}
	})

	t.Run("wrapped_copy_not_branch_redirect", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("x", OpArg, i64, 0, nil),
				Valu("c5", OpConst64, i64, 5, nil),
				Valu("c10", OpConst64, i64, 10, nil),
				Valu("lt5", OpLess64, bType, 0, nil, "x", "c5"),
				If("lt5", "mid", "other")),
			Bloc("other",
				Goto("mid")),
			Bloc("mid",
				Valu("lt10", OpLess64, bType, 0, nil, "x", "c10"),
				Valu("ge10", OpNot, bType, 0, nil, "lt10"),
				Valu("ctl", OpCopy, bType, 0, nil, "ge10"),
				If("ctl", "bad", "good")),
			Bloc("bad",
				Exit("mem")),
			Bloc("good",
				Exit("mem")))

		if !fuseBranchRedirect(fn.f) {
			t.Fatalf("expected fuseBranchRedirect to redirect around Copy(Not(Less64)) block")
		}
		if fn.blocks["entry"].Succs[0].b != fn.blocks["good"] {
			t.Fatalf("expected entry true edge to redirect directly to good, got %v", fn.blocks["entry"].Succs[0].b)
		}
	})
}

func TestLogosCrossBlockPostDomDSE(t *testing.T) {
	c := testConfig(t)
	i64 := c.config.Types.Int64
	p64 := i64.PtrTo()
	bType := c.config.Types.Bool
	localSym := ir.NewNameAt(src.NoXPos, &types.Sym{Name: "slot"}, i64)
	globalSym := &obj.LSym{Name: "pkg.globSlot"}

	t.Run("eliminates_overwritten_branch_stores_and_zero_and_global", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem0", OpInitMem, types.TypeMem, 0, nil),
				Valu("sb", OpSB, c.config.Types.Uintptr, 0, nil),
				Valu("cond", OpArg, bType, 0, nil),
				Valu("c1", OpConst64, i64, 1, nil),
				Valu("c2", OpConst64, i64, 2, nil),
				Valu("c3", OpConst64, i64, 3, nil),
				Valu("la0", OpLocalAddr, p64, 0, localSym, "sb", "mem0"),
				Valu("z0", OpZero, types.TypeMem, 8, i64, "la0", "mem0"),
				Valu("ga0", OpAddr, p64, 0, globalSym, "sb"),
				Valu("gs0", OpStore, types.TypeMem, 0, i64, "ga0", "c1", "z0"),
				If("cond", "bThen", "bElse")),
			Bloc("bThen",
				Valu("la1", OpLocalAddr, p64, 0, localSym, "sb", "gs0"),
				Valu("st1", OpStore, types.TypeMem, 0, i64, "la1", "c1", "gs0"),
				Goto("bJoin")),
			Bloc("bElse",
				Valu("la2", OpLocalAddr, p64, 0, localSym, "sb", "gs0"),
				Valu("st2", OpStore, types.TypeMem, 0, i64, "la2", "c2", "gs0"),
				Goto("bJoin")),
			Bloc("bJoin",
				Valu("mphi", OpPhi, types.TypeMem, 0, nil, "st1", "st2"),
				Valu("la3", OpLocalAddr, p64, 0, localSym, "sb", "mphi"),
				Valu("st3", OpStore, types.TypeMem, 0, i64, "la3", "c3", "mphi"),
				Valu("ga3", OpAddr, p64, 0, globalSym, "sb"),
				Valu("gs3", OpStore, types.TypeMem, 0, i64, "ga3", "c3", "st3"),
				Ret("gs3")))

		dse(fn.f)
		for _, deadName := range []string{"z0", "gs0", "st1", "st2"} {
			if fn.values[deadName].Op != OpCopy {
				t.Fatalf("expected %s to be eliminated to OpCopy, got %v", deadName, fn.values[deadName].Op)
			}
		}
		for _, liveName := range []string{"st3", "gs3"} {
			if fn.values[liveName].Op != OpStore {
				t.Fatalf("expected final store %s to remain OpStore, got %v", liveName, fn.values[liveName].Op)
			}
		}
	})

	t.Run("preserves_stores_when_join_reads_entry_mem_or_loops", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		// Join block loads from mphi BEFORE st3 overwrites localSym: st1 and st2 must stay live!
		fnRead := c.Fun("entry",
			Bloc("entry",
				Valu("mem0", OpInitMem, types.TypeMem, 0, nil),
				Valu("sb", OpSB, c.config.Types.Uintptr, 0, nil),
				Valu("cond", OpArg, bType, 0, nil),
				Valu("c1", OpConst64, i64, 1, nil),
				Valu("c2", OpConst64, i64, 2, nil),
				Valu("c3", OpConst64, i64, 3, nil),
				If("cond", "bThen", "bElse")),
			Bloc("bThen",
				Valu("la1", OpLocalAddr, p64, 0, localSym, "sb", "mem0"),
				Valu("st1", OpStore, types.TypeMem, 0, i64, "la1", "c1", "mem0"),
				Goto("bJoin")),
			Bloc("bElse",
				Valu("la2", OpLocalAddr, p64, 0, localSym, "sb", "mem0"),
				Valu("st2", OpStore, types.TypeMem, 0, i64, "la2", "c2", "mem0"),
				Goto("bJoin")),
			Bloc("bJoin",
				Valu("mphi", OpPhi, types.TypeMem, 0, nil, "st1", "st2"),
				Valu("laLoad", OpLocalAddr, p64, 0, localSym, "sb", "mphi"),
				Valu("obs", OpLoad, i64, 0, nil, "laLoad", "mphi"),
				Valu("st3", OpStore, types.TypeMem, 0, i64, "laLoad", "c3", "mphi"),
				Valu("keepObs", OpAdd64, i64, 0, nil, "obs", "c1"),
				Ret("st3")))
		_ = fnRead.values["keepObs"]
		dse(fnRead.f)
		if fnRead.values["st1"].Op != OpStore || fnRead.values["st2"].Op != OpStore {
			t.Fatalf("must preserve branch stores read by join load: st1=%v st2=%v",
				fnRead.values["st1"].Op, fnRead.values["st2"].Op)
		}

		// Infinite self/back-edge loop writing globalSym must NOT mutually delete its own store!
		fnLoop := c.Fun("entry",
			Bloc("entry",
				Valu("mem0", OpInitMem, types.TypeMem, 0, nil),
				Valu("sb", OpSB, c.config.Types.Uintptr, 0, nil),
				Valu("c1", OpConst64, i64, 1, nil),
				Goto("loop")),
			Bloc("loop",
				Valu("mphi", OpPhi, types.TypeMem, 0, nil, "mem0", "gst"),
				Valu("ga", OpAddr, p64, 0, globalSym, "sb"),
				Valu("gst", OpStore, types.TypeMem, 0, i64, "ga", "c1", "mphi"),
				Goto("loop")))
		dse(fnLoop.f)
		if fnLoop.values["gst"].Op != OpStore {
			t.Fatalf("must preserve store across cyclic loop back-edge, got %v", fnLoop.values["gst"].Op)
		}
	})
}

func TestLogosCondSelectAlgebraAndCrossBlockNilCheck(t *testing.T) {
	c := testConfig(t)
	i64 := c.config.Types.Int64
	f64 := c.config.Types.Float64
	p64 := i64.PtrTo()
	bType := c.config.Types.Bool

	t.Run("condselect_swap_float_safety_const_lift_and_strength_reduce", func(t *testing.T) {
		setLogosTierFlags(t, 1, 1) // -O=3 enables distinct-constant lifting as well
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("c", OpArg, bType, 0, nil),
				Valu("u", OpArg, i64, 8, nil),
				Valu("w", OpArg, i64, 16, nil),
				Valu("fu", OpArg, f64, 24, nil),
				Valu("fw", OpArg, f64, 32, nil),
				Valu("nc", OpNot, bType, 0, nil, "c"),
				// Canonicalize Not(c) + nested collapse: CondSelect(CondSelect(u, w, c), w, Not(c)) -> w
				Valu("inner", OpCondSelect, i64, 0, nil, "u", "w", "c"),
				Valu("nested", OpCondSelect, i64, 0, nil, "inner", "w", "nc"),
				// Symmetric integer swap cancellation: Add64(CondSelect(u,w,c), CondSelect(w,u,c)) -> Add64(u,w)
				Valu("s1", OpCondSelect, i64, 0, nil, "u", "w", "c"),
				Valu("s2", OpCondSelect, i64, 0, nil, "w", "u", "c"),
				Valu("swapSum", OpAdd64, i64, 0, nil, "s1", "s2"),
				// IEEE-754 float swap MUST NOT cancel (NaN payload order):
				Valu("fs1", OpCondSelect, f64, 0, nil, "fu", "fw", "c"),
				Valu("fs2", OpCondSelect, f64, 0, nil, "fw", "fu", "c"),
				Valu("floatSum", OpAdd64F, f64, 0, nil, "fs1", "fs2"),
				// Constant-arm lift + strength-reduce: Add64(CondSelect(29, -3, c), 3) -> CondSelect(32, 0, c) -> Lsh64x8
				Valu("k29", OpConst64, i64, 29, nil),
				Valu("km3", OpConst64, i64, -3, nil),
				Valu("k3", OpConst64, i64, 3, nil),
				Valu("csConst", OpCondSelect, i64, 0, nil, "k29", "km3", "c"),
				Valu("liftedPow2", OpAdd64, i64, 0, nil, "csConst", "k3"),
				// Mask {-1, 0} strength-reduce -> Neg64(ZeroExt8to64(CvtBoolToUint8(c)))
				Valu("km1", OpConst64, i64, -1, nil),
				Valu("k0", OpConst64, i64, 0, nil),
				Valu("maskSel", OpCondSelect, i64, 0, nil, "km1", "k0", "c"),
				Exit("mem")))

		logosSimplifyCondSelect(fn.f)

		if fn.values["nested"].Op != OpCopy || fn.values["nested"].Args[0] != fn.values["w"] {
			t.Fatalf("expected nested CondSelect to collapse to Copy(w), got %s", fn.values["nested"].LongString())
		}
		swapSum := fn.values["swapSum"]
		if !((swapSum.Args[0] == fn.values["u"] && swapSum.Args[1] == fn.values["w"]) ||
			(swapSum.Args[0] == fn.values["w"] && swapSum.Args[1] == fn.values["u"])) {
			t.Fatalf("expected integer swapSum to cancel selects to Add64(u, w), got %s", swapSum.LongString())
		}
		floatSum := fn.values["floatSum"]
		if floatSum.Args[0] != fn.values["fs1"] || floatSum.Args[1] != fn.values["fs2"] {
			t.Fatalf("must preserve float Add64F select operands for IEEE-754 NaN order, got %s", floatSum.LongString())
		}
		if fn.values["liftedPow2"].Op != OpLsh64x8 || fn.values["liftedPow2"].AuxInt != 1 {
			t.Fatalf("expected lifted {32, 0} select to reduce to bounded OpLsh64x8, got %s", fn.values["liftedPow2"].LongString())
		}
		if fn.values["maskSel"].Op != OpNeg64 {
			t.Fatalf("expected {-1, 0} select to reduce to OpNeg64, got %s", fn.values["maskSel"].LongString())
		}
	})

	t.Run("cross_block_late_nilcheck_elim_and_store_hazard_guard", func(t *testing.T) {
		setLogosTierFlags(t, 1, 0)
		// BlockIf where BOTH successors immediately fault on ptr via MOVQload (offset < 4096):
		fn := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("ptr", OpArg, p64, 0, nil),
				Valu("cond", OpArg, bType, 8, nil),
				Valu("nc", OpAMD64LoweredNilCheck, types.TypeVoid, 0, nil, "ptr", "mem"),
				If("cond", "left", "right")),
			Bloc("left",
				Valu("ld1", OpAMD64MOVQload, i64, 0, nil, "ptr", "mem"),
				Ret("mem")),
			Bloc("right",
				Valu("ld2", OpAMD64MOVQload, i64, 8, nil, "ptr", "mem"),
				Ret("mem")))
		_ = fn.values["nc"]
		_ = fn.values["ld1"]
		_ = fn.values["ld2"]

		nilcheckelim2(fn.f)
		for _, v := range fn.blocks["entry"].Values {
			if v.Op == OpAMD64LoweredNilCheck {
				t.Fatalf("expected cross-block LoweredNilCheck to be eliminated when both successors fault on ptr")
			}
		}

		// Negative safety test: intervening memory write to q BEFORE ptr load in successor MUST preserve NilCheck(ptr)!
		fnHazard := c.Fun("entry",
			Bloc("entry",
				Valu("mem", OpInitMem, types.TypeMem, 0, nil),
				Valu("ptr", OpArg, p64, 0, nil),
				Valu("otherPtr", OpArg, p64, 8, nil),
				Valu("val", OpConst64, i64, 7, nil),
				Valu("nc", OpAMD64LoweredNilCheck, types.TypeVoid, 0, nil, "ptr", "mem"),
				Goto("next")),
			Bloc("next",
				Valu("stOther", OpAMD64MOVQstore, types.TypeMem, 0, nil, "otherPtr", "val", "mem"),
				Valu("ldPtr", OpAMD64MOVQload, i64, 0, nil, "ptr", "stOther"),
				Ret("stOther")))
		_ = fnHazard.values["nc"]
		_ = fnHazard.values["ldPtr"]

		nilcheckelim2(fnHazard.f)
		foundNilCheck := false
		for _, v := range fnHazard.blocks["entry"].Values {
			if v.Op == OpAMD64LoweredNilCheck {
				foundNilCheck = true
			}
		}
		if !foundNilCheck {
			t.Fatalf("must preserve LoweredNilCheck when successor writes memory before dereferencing ptr")
		}
	})
}
