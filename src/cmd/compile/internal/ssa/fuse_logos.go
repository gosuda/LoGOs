// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import "cmd/internal/src"

func logosWidthMask(bytes int64) (mask uint64, minS, maxS int64, subOp, lessUOp, lessSOp, leqUOp, leqSOp Op, ok bool) {
	switch bytes {
	case 1:
		return 0xff, -0x80, 0x7f, OpSub8, OpLess8U, OpLess8, OpLeq8U, OpLeq8, true
	case 2:
		return 0xffff, -0x8000, 0x7fff, OpSub16, OpLess16U, OpLess16, OpLeq16U, OpLeq16, true
	case 4:
		return 0xffffffff, -0x80000000, 0x7fffffff, OpSub32, OpLess32U, OpLess32, OpLeq32U, OpLeq32, true
	case 8:
		return ^uint64(0), -1 << 63, 1<<63 - 1, OpSub64, OpLess64U, OpLess64, OpLeq64U, OpLeq64, true
	default:
		return 0, 0, 0, OpInvalid, OpInvalid, OpInvalid, OpInvalid, OpInvalid, false
	}
}

func logosEqOpForSize(bytes int64) Op {
	switch bytes {
	case 1:
		return OpEq8
	case 2:
		return OpEq16
	case 4:
		return OpEq32
	case 8:
		return OpEq64
	default:
		return OpInvalid
	}
}

func logosSignExtendWidth(val int64, bytes int64) int64 {
	switch bytes {
	case 1:
		return int64(int8(val))
	case 2:
		return int64(int16(val))
	case 4:
		return int64(int32(val))
	default:
		return val
	}
}

func logosMatchShortCircuitPair(b *Block) (p *Block, branchIdx int, combOp Op, ok bool) {
	if len(b.Preds) != 1 {
		return nil, 0, OpInvalid, false
	}
	p = b.Preds[0].Block()
	if b.Kind != BlockIf || p.Kind != BlockIf {
		return nil, 0, OpInvalid, false
	}
	if p.Likely == BranchLikely && p.Succs[0].Block() != b {
		return nil, 0, OpInvalid, false
	}
	if p.Likely == BranchUnlikely && p.Succs[1].Block() != b {
		return nil, 0, OpInvalid, false
	}
	for i, op := range [2]Op{OpOrB, OpAndB} {
		if p.Succs[i].Block() == b.Succs[i].Block() {
			if !canSpeculativelyExecute(b) {
				return nil, 0, OpInvalid, false
			}
			return p, i, op, true
		}
	}
	return nil, 0, OpInvalid, false
}

// fuseLogosContiguousEq fuses short-circuit adjacent equality checks
//
//	(x == c) || (x == d)  =>  LessWU(SubW(x, lo), 2)
//	(x != c) && (x != d)  =>  LessWU(1, SubW(x, lo))
//
// whenever ((du - cu) & mask) == 1 or ((cu - du) & mask) == 1 at width W,
// handling multi-bit-XOR adjacent pairs (e.g. {3, 4}, {'9', ':'}, {-1, 0})
// skipped by fuseSingleBitDifference.
func fuseLogosContiguousEq(b *Block) bool {
	if !logosO2Enabled() {
		return false
	}
	p, branchIdx, combOp, ok := logosMatchShortCircuitPair(b)
	if !ok {
		return false
	}
	pc, bc := p.Controls[0], b.Controls[0]
	if pc.Op != bc.Op {
		return false
	}
	switch pc.Op {
	case OpEq64, OpEq32, OpEq16, OpEq8:
		if combOp != OpOrB {
			return false
		}
	case OpNeq64, OpNeq32, OpNeq16, OpNeq8:
		if combOp != OpAndB {
			return false
		}
	default:
		return false
	}

	pi := getConstIntArgIndex(pc)
	bi := getConstIntArgIndex(bc)
	if pi < 0 || bi < 0 {
		return false
	}
	x := pc.Args[pi^1]
	if x != bc.Args[bi^1] || x.Type.Size() > b.Func.Config.RegSize {
		return false
	}

	cVal, dVal := pc.Args[pi], bc.Args[bi]
	if oneBit(cVal.AuxInt ^ dVal.AuxInt) {
		return false
	}
	mask, _, _, subOp, lessUOp, _, _, _, ok := logosWidthMask(x.Type.Size())
	if !ok {
		return false
	}
	cu := uint64(cVal.AuxInt) & mask
	du := uint64(dVal.AuxInt) & mask

	var loConst *Value
	var loU uint64
	if ((du - cu) & mask) == 1 {
		loConst, loU = cVal, cu
	} else if ((cu - du) & mask) == 1 {
		loConst, loU = dVal, du
	} else {
		return false
	}

	shifted := x
	if loU != 0 {
		shifted = b.NewValue2(bc.Pos, subOp, x.Type, x, loConst)
	}
	var cmp *Value
	if combOp == OpOrB {
		two := logosConstInt(b.Func, x.Type, 2)
		cmp = b.NewValue2(bc.Pos, lessUOp, bc.Type, shifted, two)
	} else {
		one := logosConstInt(b.Func, x.Type, 1)
		cmp = b.NewValue2(bc.Pos, lessUOp, bc.Type, one, shifted)
	}

	b.SetControl(cmp)
	p.removeEdge(branchIdx)
	p.Kind = BlockPlain
	p.Likely = BranchUnknown
	p.ResetControls()
	return true
}

func logosUnsignedIneqRange(ineq *Value, constIdx int, mask uint64) (lo, hi uint64, nonEmpty, ok bool) {
	ku := uint64(ineq.Args[constIdx].AuxInt) & mask
	switch ineq.Op {
	case OpLess64U, OpLess32U, OpLess16U, OpLess8U:
		if constIdx == 1 {
			// x <_u k
			if ku == 0 {
				return 0, 0, false, true
			}
			return 0, ku - 1, true, true
		}
		// k <_u x
		if ku == mask {
			return 0, 0, false, true
		}
		return ku + 1, mask, true, true
	case OpLeq64U, OpLeq32U, OpLeq16U, OpLeq8U:
		if constIdx == 1 {
			// x <=_u k
			return 0, ku, true, true
		}
		// k <=_u x
		return ku, mask, true, true
	default:
		return 0, 0, false, false
	}
}

func logosSignedIneqRange(ineq *Value, constIdx int, bytes, minS, maxS int64) (lo, hi int64, nonEmpty, ok bool) {
	ks := logosSignExtendWidth(ineq.Args[constIdx].AuxInt, bytes)
	switch ineq.Op {
	case OpLess64, OpLess32, OpLess16, OpLess8:
		if constIdx == 1 {
			// x <_s k
			if ks == minS {
				return 0, 0, false, true
			}
			return minS, ks - 1, true, true
		}
		// k <_s x
		if ks == maxS {
			return 0, 0, false, true
		}
		return ks + 1, maxS, true, true
	case OpLeq64, OpLeq32, OpLeq16, OpLeq8:
		if constIdx == 1 {
			// x <=_s k
			return minS, ks, true, true
		}
		// k <=_s x
		return ks, maxS, true, true
	default:
		return 0, 0, false, false
	}
}

func logosEmitUnsignedInterval(b *Block, pos src.XPos, x *Value, lo, hi, mask uint64, eqOp, subOp, lessUOp Op) *Value {
	boolType := b.Func.Config.Types.Bool
	if lo == 0 && hi == mask {
		return b.Func.ConstBool(boolType, true)
	}
	if lo == hi {
		c := logosConstInt(b.Func, x.Type, int64(lo))
		return b.NewValue2(pos, eqOp, boolType, x, c)
	}
	if lo == 0 {
		// hi < mask, so hi+1 <= mask
		hiPlus1 := logosConstInt(b.Func, x.Type, int64(hi+1))
		return b.NewValue2(pos, lessUOp, boolType, x, hiPlus1)
	}
	if hi == mask {
		// lo > 0
		loMinus1 := logosConstInt(b.Func, x.Type, int64(lo-1))
		return b.NewValue2(pos, lessUOp, boolType, loMinus1, x)
	}
	// 0 < lo < hi < mask: Sub(x, lo) <_u (hi - lo + 1)
	loConst := logosConstInt(b.Func, x.Type, int64(lo))
	spanConst := logosConstInt(b.Func, x.Type, int64(hi-lo+1))
	shifted := b.NewValue2(pos, subOp, x.Type, x, loConst)
	return b.NewValue2(pos, lessUOp, boolType, shifted, spanConst)
}

func logosEmitSignedInterval(b *Block, pos src.XPos, x *Value, lo, hi, minS, maxS int64, eqOp, subOp, lessUOp, lessSOp Op) *Value {
	boolType := b.Func.Config.Types.Bool
	if lo == minS && hi == maxS {
		return b.Func.ConstBool(boolType, true)
	}
	if lo == hi {
		c := logosConstInt(b.Func, x.Type, lo)
		return b.NewValue2(pos, eqOp, boolType, x, c)
	}
	if lo == minS {
		// hi < maxS
		hiPlus1 := logosConstInt(b.Func, x.Type, hi+1)
		return b.NewValue2(pos, lessSOp, boolType, x, hiPlus1)
	}
	if hi == maxS {
		// lo > minS
		loMinus1 := logosConstInt(b.Func, x.Type, lo-1)
		return b.NewValue2(pos, lessSOp, boolType, loMinus1, x)
	}
	// minS < lo < hi < maxS: Sub(x, lo) <_u uint64(hi - lo) + 1
	loConst := logosConstInt(b.Func, x.Type, lo)
	span := uint64(hi-lo) + 1
	spanConst := logosConstInt(b.Func, x.Type, int64(span))
	shifted := b.NewValue2(pos, subOp, x.Type, x, loConst)
	return b.NewValue2(pos, lessUOp, boolType, shifted, spanConst)
}

func logosCollapseEqAndIneq(b *Block, pos src.XPos, combOp Op, eqSide, ineqSide *Value) *Value {
	switch eqSide.Op {
	case OpEq64, OpEq32, OpEq16, OpEq8:
		if combOp != OpOrB {
			return nil
		}
	case OpNeq64, OpNeq32, OpNeq16, OpNeq8:
		if combOp != OpAndB {
			return nil
		}
	default:
		return nil
	}

	ci := getConstIntArgIndex(eqSide)
	ii := getConstIntArgIndex(ineqSide)
	if ci < 0 || ii < 0 {
		return nil
	}
	x := eqSide.Args[ci^1]
	if x != ineqSide.Args[ii^1] || x.Type.Size() > b.Func.Config.RegSize {
		return nil
	}
	bytes := x.Type.Size()
	mask, minS, maxS, subOp, lessUOp, lessSOp, _, _, ok := logosWidthMask(bytes)
	eqOp := logosEqOpForSize(bytes)
	if !ok {
		return nil
	}
	boolType := b.Func.Config.Types.Bool

	if isUnsignedInequality(ineqSide) {
		lo, hi, nonEmpty, ok := logosUnsignedIneqRange(ineqSide, ii, mask)
		if !ok {
			return nil
		}
		cu := uint64(eqSide.Args[ci].AuxInt) & mask
		if combOp == OpOrB {
			if !nonEmpty {
				return eqSide
			}
			if lo <= cu && cu <= hi {
				return ineqSide
			}
			if lo > 0 && cu == lo-1 {
				return logosEmitUnsignedInterval(b, pos, x, lo-1, hi, mask, eqOp, subOp, lessUOp)
			}
			if hi < mask && cu == hi+1 {
				return logosEmitUnsignedInterval(b, pos, x, lo, hi+1, mask, eqOp, subOp, lessUOp)
			}
			return nil
		}
		// OpAndB with x != cu
		if !nonEmpty {
			return b.Func.ConstBool(boolType, false)
		}
		if cu < lo || cu > hi {
			return ineqSide
		}
		if lo == hi {
			return b.Func.ConstBool(boolType, false)
		}
		if cu == lo {
			return logosEmitUnsignedInterval(b, pos, x, lo+1, hi, mask, eqOp, subOp, lessUOp)
		}
		if cu == hi {
			return logosEmitUnsignedInterval(b, pos, x, lo, hi-1, mask, eqOp, subOp, lessUOp)
		}
		return nil
	}

	if isSignedInequality(ineqSide) {
		lo, hi, nonEmpty, ok := logosSignedIneqRange(ineqSide, ii, bytes, minS, maxS)
		if !ok {
			return nil
		}
		cs := logosSignExtendWidth(eqSide.Args[ci].AuxInt, bytes)
		if combOp == OpOrB {
			if !nonEmpty {
				return eqSide
			}
			if lo <= cs && cs <= hi {
				return ineqSide
			}
			if lo > minS && cs == lo-1 {
				return logosEmitSignedInterval(b, pos, x, lo-1, hi, minS, maxS, eqOp, subOp, lessUOp, lessSOp)
			}
			if hi < maxS && cs == hi+1 {
				return logosEmitSignedInterval(b, pos, x, lo, hi+1, minS, maxS, eqOp, subOp, lessUOp, lessSOp)
			}
			return nil
		}
		// OpAndB with x != cs
		if !nonEmpty {
			return b.Func.ConstBool(boolType, false)
		}
		if cs < lo || cs > hi {
			return ineqSide
		}
		if lo == hi {
			return b.Func.ConstBool(boolType, false)
		}
		if cs == lo {
			return logosEmitSignedInterval(b, pos, x, lo+1, hi, minS, maxS, eqOp, subOp, lessUOp, lessSOp)
		}
		if cs == hi {
			return logosEmitSignedInterval(b, pos, x, lo, hi-1, minS, maxS, eqOp, subOp, lessUOp, lessSOp)
		}
		return nil
	}
	return nil
}

// fuseLogosBoundaryInRange collapses a short-circuit equality/inequality check
// paired with a constant inequality on the same variable x whenever the union
// ((x == c) || Ineq(x, k)) or set difference ((x != c) && Ineq(x, k)) forms a
// single contiguous signed or unsigned interval, replacing two branches with a
// single comparison without materializing multi-compare boolean ops.
func fuseLogosBoundaryInRange(b *Block) bool {
	if !logosO2Enabled() {
		return false
	}
	p, branchIdx, combOp, ok := logosMatchShortCircuitPair(b)
	if !ok {
		return false
	}
	pc, bc := p.Controls[0], b.Controls[0]
	collapsed := logosCollapseEqAndIneq(b, bc.Pos, combOp, pc, bc)
	if collapsed == nil {
		collapsed = logosCollapseEqAndIneq(b, bc.Pos, combOp, bc, pc)
	}
	if collapsed == nil {
		return false
	}
	b.SetControl(collapsed)
	p.removeEdge(branchIdx)
	p.Kind = BlockPlain
	p.Likely = BranchUnknown
	p.ResetControls()
	return true
}

// logosCanRedirectControlBlock extends fuseBranchRedirect's control-only block
// check to accept single-use OpCopy and OpNot chains inside b feeding
// b.Controls[0], provided b holds no other values.
func logosCanRedirectControlBlock(b *Block) bool {
	bCtl := b.Controls[0]
	if !logosO2Enabled() {
		return !(bCtl.Block != b && len(b.Values) != 0 || (len(b.Values) != 1 || bCtl.Uses != 1) && bCtl.Block == b)
	}
	inBlockCount := 0
	cur := bCtl
	for cur.Block == b {
		if cur.Uses != 1 {
			return false
		}
		inBlockCount++
		if cur.Op == OpCopy || cur.Op == OpNot {
			cur = cur.Args[0]
			continue
		}
		break
	}
	return len(b.Values) == inBlockCount
}
