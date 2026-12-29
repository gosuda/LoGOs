// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/types"
	"math/bits"
)

func logosUnwrapCopy(v *Value) *Value {
	for hops := 0; hops < 8 && v.Op == OpCopy; hops++ {
		v = v.Args[0]
	}
	return v
}

func logosIsNotOf(a, b *Value) bool {
	a = logosUnwrapCopy(a)
	b = logosUnwrapCopy(b)
	return (a.Op == OpNot && logosUnwrapCopy(a.Args[0]) == b) ||
		(b.Op == OpNot && logosUnwrapCopy(b.Args[0]) == a)
}

func logosIsCommutativeIntOrBoolOp(op Op) bool {
	switch op {
	case OpAdd8, OpAdd16, OpAdd32, OpAdd64,
		OpMul8, OpMul16, OpMul32, OpMul64,
		OpAnd8, OpAnd16, OpAnd32, OpAnd64, OpAndB,
		OpOr8, OpOr16, OpOr32, OpOr64, OpOrB,
		OpXor8, OpXor16, OpXor32, OpXor64,
		OpEq8, OpEq16, OpEq32, OpEq64, OpEqB,
		OpNeq8, OpNeq16, OpNeq32, OpNeq64, OpNeqB:
		return true
	default:
		return false
	}
}

func logosBoolToIntWidth(b *Block, posValue *Value, cond *Value, dstType *types.Type) *Value {
	u8Type := b.Func.Config.Types.UInt8
	b8 := b.NewValue1(posValue.Pos, OpCvtBoolToUint8, u8Type, cond)
	switch dstType.Size() {
	case 1:
		if dstType != u8Type {
			cp := b.NewValue1(posValue.Pos, OpCopy, dstType, b8)
			return cp
		}
		return b8
	case 2:
		return b.NewValue1(posValue.Pos, OpZeroExt8to16, dstType, b8)
	case 4:
		return b.NewValue1(posValue.Pos, OpZeroExt8to32, dstType, b8)
	case 8:
		return b.NewValue1(posValue.Pos, OpZeroExt8to64, dstType, b8)
	default:
		return nil
	}
}

func logosNegOpForSize(bytes int64) Op {
	switch bytes {
	case 1:
		return OpNeg8
	case 2:
		return OpNeg16
	case 4:
		return OpNeg32
	case 8:
		return OpNeg64
	default:
		return OpInvalid
	}
}

func logosLshByUint8OpForSize(bytes int64) Op {
	switch bytes {
	case 1:
		return OpLsh8x8
	case 2:
		return OpLsh16x8
	case 4:
		return OpLsh32x8
	case 8:
		return OpLsh64x8
	default:
		return OpInvalid
	}
}

// logosSimplifyCondSelect simplifies post-branchelim OpCondSelect expressions
// right before late opt:
//  1. Canonicalizes Not(c) conditions, collapses nested same/negated-condition
//     selects, and reduces Boolean constant selects.
//  2. Cancels symmetric branchless swap pairs under commutative integer and
//     Boolean ops (excluding IEEE-754 floats), and folds/lifts pure scalar ops
//     over constant-armed selects (folding equal results at O2/O3, lifting
//     distinct constant pairs into a single OpCondSelect at O3).
//  3. Strength-reduces integer constant selects {0, 1}, {0, ^0}, and {0, 1<<k}
//     into CvtBoolToUint8 + zero-extend (+ Neg or bounded Lsh*x8).
func logosSimplifyCondSelect(f *Func) {
	if !logosO2Enabled() {
		return
	}

	// Pass 1: Canonicalize conditions, collapse nested selects, and simplify Boolean selects.
	for round := 0; round < 4; round++ {
		changed := false
		for _, b := range f.Blocks {
			for _, v := range b.Values {
				if v.Op != OpCondSelect {
					continue
				}
				x := logosUnwrapCopy(v.Args[0])
				y := logosUnwrapCopy(v.Args[1])
				c := logosUnwrapCopy(v.Args[2])
				if x != v.Args[0] || y != v.Args[1] || c != v.Args[2] {
					v.SetArgs3(x, y, c)
					changed = true
				}
				if c.Op == OpConstBool {
					if c.AuxInt != 0 {
						v.copyOf(x)
					} else {
						v.copyOf(y)
					}
					changed = true
					continue
				}
				if c.Op == OpNot {
					c = logosUnwrapCopy(c.Args[0])
					x, y = y, x
					v.SetArgs3(x, y, c)
					changed = true
				}
				if x == y {
					v.copyOf(x)
					changed = true
					continue
				}
				if x.Op == OpCondSelect {
					xc := logosUnwrapCopy(x.Args[2])
					if xc == c {
						x = x.Args[0]
						v.SetArg(0, x)
						changed = true
					} else if logosIsNotOf(xc, c) {
						x = x.Args[1]
						v.SetArg(0, x)
						changed = true
					}
				}
				if y.Op == OpCondSelect {
					yc := logosUnwrapCopy(y.Args[2])
					if yc == c {
						y = y.Args[1]
						v.SetArg(1, y)
						changed = true
					} else if logosIsNotOf(yc, c) {
						y = y.Args[0]
						v.SetArg(1, y)
						changed = true
					}
				}
				if x == y {
					v.copyOf(x)
					changed = true
					continue
				}
				if v.Type.IsBoolean() {
					if x.Op == OpConstBool && y.Op == OpConstBool {
						if x.AuxInt == y.AuxInt {
							v.copyOf(x)
						} else if x.AuxInt != 0 {
							v.copyOf(c)
						} else {
							v.reset(OpNot)
							v.SetArgs1(c)
						}
						changed = true
						continue
					}
					if x.Op == OpConstBool && x.AuxInt != 0 {
						v.reset(OpOrB)
						v.SetArgs2(c, y)
						changed = true
						continue
					}
					if y.Op == OpConstBool && y.AuxInt == 0 {
						v.reset(OpAndB)
						v.SetArgs2(c, x)
						changed = true
						continue
					}
				}
			}
		}
		if !changed {
			break
		}
	}

	// Pass 2: Symmetric swap cancellation and constant-arm evaluation / O3 lifting.
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if logosIsCommutativeIntOrBoolOp(v.Op) && len(v.Args) == 2 {
				a0 := logosUnwrapCopy(v.Args[0])
				a1 := logosUnwrapCopy(v.Args[1])
				if a0.Op == OpCondSelect && a1.Op == OpCondSelect &&
					logosUnwrapCopy(a0.Args[2]) == logosUnwrapCopy(a1.Args[2]) &&
					logosUnwrapCopy(a0.Args[0]) == logosUnwrapCopy(a1.Args[1]) &&
					logosUnwrapCopy(a0.Args[1]) == logosUnwrapCopy(a1.Args[0]) {
					v.SetArgs2(a0.Args[0], a0.Args[1])
					continue
				}
			}

			if (!v.Type.IsInteger() && !v.Type.IsBoolean()) || v.Type.Size() > f.Config.RegSize {
				continue
			}

			if logosCorrelatedUnaryOp(v.Op) {
				s := logosUnwrapCopy(v.Args[0])
				if s.Op != OpCondSelect || s.Type.Size() > f.Config.RegSize {
					continue
				}
				cT := logosCorrelatedConstLeaf(s.Args[0])
				cF := logosCorrelatedConstLeaf(s.Args[1])
				if cT == nil || cF == nil {
					continue
				}
				rT := logosEvalConstOp(f, v, cT)
				rF := logosEvalConstOp(f, v, cF)
				if rT.tag != constant || rF.tag != constant {
					continue
				}
				if equals(rT, rF) {
					v.copyOf(rT.val)
				} else if logosO3Enabled() {
					v.reset(OpCondSelect)
					v.SetArgs3(rT.val, rF.val, s.Args[2])
				}
				continue
			}

			if logosCorrelatedOp(v.Op) {
				a0 := logosUnwrapCopy(v.Args[0])
				a1 := logosUnwrapCopy(v.Args[1])
				var rT, rF lattice
				var cond *Value
				if a0.Op == OpCondSelect && a0.Type.Size() <= f.Config.RegSize {
					cT0 := logosCorrelatedConstLeaf(a0.Args[0])
					cF0 := logosCorrelatedConstLeaf(a0.Args[1])
					if cT0 != nil && cF0 != nil {
						if c1 := logosCorrelatedConstLeaf(a1); c1 != nil {
							rT = logosEvalConstOp(f, v, cT0, c1)
							rF = logosEvalConstOp(f, v, cF0, c1)
							cond = a0.Args[2]
						} else if a1.Op == OpCondSelect && a1.Type.Size() <= f.Config.RegSize &&
							logosUnwrapCopy(a0.Args[2]) == logosUnwrapCopy(a1.Args[2]) {
							cT1 := logosCorrelatedConstLeaf(a1.Args[0])
							cF1 := logosCorrelatedConstLeaf(a1.Args[1])
							if cT1 != nil && cF1 != nil {
								rT = logosEvalConstOp(f, v, cT0, cT1)
								rF = logosEvalConstOp(f, v, cF0, cF1)
								cond = a0.Args[2]
							}
						}
					}
				} else if a1.Op == OpCondSelect && a1.Type.Size() <= f.Config.RegSize {
					if c0 := logosCorrelatedConstLeaf(a0); c0 != nil {
						cT1 := logosCorrelatedConstLeaf(a1.Args[0])
						cF1 := logosCorrelatedConstLeaf(a1.Args[1])
						if cT1 != nil && cF1 != nil {
							rT = logosEvalConstOp(f, v, c0, cT1)
							rF = logosEvalConstOp(f, v, c0, cF1)
							cond = a1.Args[2]
						}
					}
				}
				if cond == nil || rT.tag != constant || rF.tag != constant {
					continue
				}
				if equals(rT, rF) {
					v.copyOf(rT.val)
				} else if logosO3Enabled() {
					v.reset(OpCondSelect)
					v.SetArgs3(rT.val, rF.val, cond)
				}
			}
		}
	}

	// Pass 3: Strength-reduce constant-armed integer selects {0, 1}, {0, ^0}, and {0, 1<<k}.
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op != OpCondSelect || !v.Type.IsInteger() || v.Type.Size() > f.Config.RegSize {
				continue
			}
			cT := logosCorrelatedConstLeaf(v.Args[0])
			cF := logosCorrelatedConstLeaf(v.Args[1])
			if cT == nil || cF == nil {
				continue
			}
			mask, _, _, _, _, _, _, _, ok := logosWidthMask(v.Type.Size())
			if !ok {
				continue
			}
			uT := uint64(cT.AuxInt) & mask
			uF := uint64(cF.AuxInt) & mask
			if uT == uF {
				v.copyOf(cT)
				continue
			}
			if uT != 0 && uF != 0 {
				continue
			}
			cond := v.Args[2]
			nonZero := uT
			if uT == 0 {
				nonZero = uF
				cond = b.NewValue1(v.Pos, OpNot, cond.Type, cond)
			}
			switch {
			case nonZero == 1:
				ext := logosBoolToIntWidth(b, v, cond, v.Type)
				if ext != nil {
					v.copyOf(ext)
				}
			case nonZero == mask:
				ext := logosBoolToIntWidth(b, v, cond, v.Type)
				negOp := logosNegOpForSize(v.Type.Size())
				if ext != nil && negOp != OpInvalid {
					v.reset(negOp)
					v.SetArgs1(ext)
				}
			case bits.OnesCount64(nonZero) == 1:
				shift := bits.TrailingZeros64(nonZero)
				ext := logosBoolToIntWidth(b, v, cond, v.Type)
				lshOp := logosLshByUint8OpForSize(v.Type.Size())
				if ext != nil && lshOp != OpInvalid {
					shAmt := f.ConstInt8(f.Config.Types.UInt8, int8(shift))
					v.reset(lshOp)
					v.AuxInt = 1 // shiftIsBounded: 0 <= shift < width
					v.SetArgs2(ext, shAmt)
				}
			}
		}
	}
}
