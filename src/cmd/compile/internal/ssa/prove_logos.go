// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

func logosProveKnownBool(lim limit) (val bool, ok bool) {
	if lim.min == 1 && lim.max == 1 {
		return true, true
	}
	if lim.min == 0 && lim.max == 0 {
		return false, true
	}
	return false, false
}

func (ft *factsTable) proveLogosSetBool(v *Value, val bool) {
	if val {
		ft.booleanTrue(v)
	} else {
		ft.booleanFalse(v)
	}
}

// proveLogosBooleanFact propagates a newly learned Boolean truth value on v
// downward into compound Boolean combinators (OpCopy, OpNot, OpAndB, OpOrB,
// and Boolean OpCondSelect). Every deduction enters through ft.booleanTrue /
// ft.booleanFalse so ft.limitStack unwinds facts cleanly across checkpoints.
func (ft *factsTable) proveLogosBooleanFact(v *Value, isTrue bool) {
	if !logosO2Enabled() || ft.unsat {
		return
	}
	switch v.Op {
	case OpCopy:
		ft.proveLogosSetBool(v.Args[0], isTrue)
	case OpNot:
		ft.proveLogosSetBool(v.Args[0], !isTrue)
	case OpAndB:
		a0, a1 := v.Args[0], v.Args[1]
		if isTrue {
			ft.booleanTrue(a0)
			if !ft.unsat {
				ft.booleanTrue(a1)
			}
			return
		}
		if b0, ok := logosProveKnownBool(ft.limits[a0.ID]); ok && b0 {
			ft.booleanFalse(a1)
		} else if b1, ok := logosProveKnownBool(ft.limits[a1.ID]); ok && b1 {
			ft.booleanFalse(a0)
		}
	case OpOrB:
		a0, a1 := v.Args[0], v.Args[1]
		if !isTrue {
			ft.booleanFalse(a0)
			if !ft.unsat {
				ft.booleanFalse(a1)
			}
			return
		}
		if b0, ok := logosProveKnownBool(ft.limits[a0.ID]); ok && !b0 {
			ft.booleanTrue(a1)
		} else if b1, ok := logosProveKnownBool(ft.limits[a1.ID]); ok && !b1 {
			ft.booleanTrue(a0)
		}
	case OpCondSelect:
		tArg, fArg, cond := v.Args[0], v.Args[1], v.Args[2]
		if cVal, ok := logosProveKnownBool(ft.limits[cond.ID]); ok {
			if cVal {
				ft.proveLogosSetBool(tArg, isTrue)
			} else {
				ft.proveLogosSetBool(fArg, isTrue)
			}
			return
		}
		if fVal, ok := logosProveKnownBool(ft.limits[fArg.ID]); ok && fVal != isTrue {
			ft.booleanTrue(cond)
			if !ft.unsat {
				ft.proveLogosSetBool(tArg, isTrue)
			}
		}
		if !ft.unsat {
			if tVal, ok := logosProveKnownBool(ft.limits[tArg.ID]); ok && tVal != isTrue {
				ft.booleanFalse(cond)
				if !ft.unsat {
					ft.proveLogosSetBool(fArg, isTrue)
				}
			}
		}
	}
}

func (ft *factsTable) proveLogosEvalBoolComparison(v *Value) {
	switch v.Op {
	case OpLess64U, OpLess32U, OpLess16U, OpLess8U:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if la.umax < lb.umin {
			ft.booleanTrue(v)
		} else if la.umin >= lb.umax {
			ft.booleanFalse(v)
		}
	case OpLeq64U, OpLeq32U, OpLeq16U, OpLeq8U:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if la.umax <= lb.umin {
			ft.booleanTrue(v)
		} else if la.umin > lb.umax {
			ft.booleanFalse(v)
		}
	case OpLess64, OpLess32, OpLess16, OpLess8:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if la.max < lb.min {
			ft.booleanTrue(v)
		} else if la.min >= lb.max {
			ft.booleanFalse(v)
		}
	case OpLeq64, OpLeq32, OpLeq16, OpLeq8:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if la.max <= lb.min {
			ft.booleanTrue(v)
		} else if la.min > lb.max {
			ft.booleanFalse(v)
		}
	case OpEq64, OpEq32, OpEq16, OpEq8:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if (la.min == la.max && lb.min == lb.max && la.min == lb.min) ||
			(la.umin == la.umax && lb.umin == lb.umax && la.umin == lb.umin) {
			ft.booleanTrue(v)
		} else if la.max < lb.min || lb.max < la.min || la.umax < lb.umin || lb.umax < la.umin {
			ft.booleanFalse(v)
		}
	case OpNeq64, OpNeq32, OpNeq16, OpNeq8:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if la.max < lb.min || lb.max < la.min || la.umax < lb.umin || lb.umax < la.umin {
			ft.booleanTrue(v)
		} else if (la.min == la.max && lb.min == lb.max && la.min == lb.min) ||
			(la.umin == la.umax && lb.umin == lb.umax && la.umin == lb.umin) {
			ft.booleanFalse(v)
		}
	case OpIsInBounds:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if (la.min >= 0 && la.max < lb.min) || (lb.min >= 0 && la.umax < lb.umin) {
			ft.booleanTrue(v)
		} else if la.max < 0 || (lb.max >= 0 && la.min >= lb.max) || la.umin >= lb.umax {
			ft.booleanFalse(v)
		}
	case OpIsSliceInBounds:
		la, lb := ft.limits[v.Args[0].ID], ft.limits[v.Args[1].ID]
		if (la.min >= 0 && la.max <= lb.min) || (lb.min >= 0 && la.umax <= lb.umin) {
			ft.booleanTrue(v)
		} else if la.max < 0 || (lb.max >= 0 && la.min > lb.max) || la.umin > lb.umax {
			ft.booleanFalse(v)
		}
	case OpIsNonNil:
		la := ft.limits[v.Args[0].ID]
		if la.umin > 0 {
			ft.booleanTrue(v)
		} else if la.umax == 0 {
			ft.booleanFalse(v)
		}
	}
}

// proveLogosFlowLimit forward-propagates Boolean truth facts (including
// non-overlapping interval comparisons), integer OpCondSelect interval convex
// hulls, dynamic OpAnd* upper bounds, and OpCtz*NonZero trailing-zero limits
// during prove's dominator walk.
func (ft *factsTable) proveLogosFlowLimit(v *Value) bool {
	if !logosO2Enabled() {
		return false
	}
	if v.Type.IsBoolean() {
		switch v.Op {
		case OpCopy:
			if b, ok := logosProveKnownBool(ft.limits[v.Args[0].ID]); ok {
				ft.proveLogosSetBool(v, b)
			}
		case OpNot:
			if b, ok := logosProveKnownBool(ft.limits[v.Args[0].ID]); ok {
				ft.proveLogosSetBool(v, !b)
			}
		case OpAndB:
			b0, ok0 := logosProveKnownBool(ft.limits[v.Args[0].ID])
			b1, ok1 := logosProveKnownBool(ft.limits[v.Args[1].ID])
			if (ok0 && !b0) || (ok1 && !b1) {
				ft.booleanFalse(v)
			} else if ok0 && ok1 && b0 && b1 {
				ft.booleanTrue(v)
			}
		case OpOrB:
			b0, ok0 := logosProveKnownBool(ft.limits[v.Args[0].ID])
			b1, ok1 := logosProveKnownBool(ft.limits[v.Args[1].ID])
			if (ok0 && b0) || (ok1 && b1) {
				ft.booleanTrue(v)
			} else if ok0 && ok1 && !b0 && !b1 {
				ft.booleanFalse(v)
			}
		case OpEqB:
			b0, ok0 := logosProveKnownBool(ft.limits[v.Args[0].ID])
			b1, ok1 := logosProveKnownBool(ft.limits[v.Args[1].ID])
			if ok0 && ok1 {
				ft.proveLogosSetBool(v, b0 == b1)
			}
		case OpNeqB:
			b0, ok0 := logosProveKnownBool(ft.limits[v.Args[0].ID])
			b1, ok1 := logosProveKnownBool(ft.limits[v.Args[1].ID])
			if ok0 && ok1 {
				ft.proveLogosSetBool(v, b0 != b1)
			}
		case OpCondSelect:
			if cVal, ok := logosProveKnownBool(ft.limits[v.Args[2].ID]); ok {
				chosen := v.Args[1]
				if cVal {
					chosen = v.Args[0]
				}
				if b, ok := logosProveKnownBool(ft.limits[chosen.ID]); ok {
					ft.proveLogosSetBool(v, b)
				}
				return true
			}
			bT, okT := logosProveKnownBool(ft.limits[v.Args[0].ID])
			bF, okF := logosProveKnownBool(ft.limits[v.Args[1].ID])
			if okT && okF && bT == bF {
				ft.proveLogosSetBool(v, bT)
			}
		default:
			ft.proveLogosEvalBoolComparison(v)
		}
		return true
	}
	if !v.Type.IsInteger() {
		return false
	}
	switch v.Op {
	case OpCondSelect:
		lt := ft.limits[v.Args[0].ID]
		lf := ft.limits[v.Args[1].ID]
		if cVal, ok := logosProveKnownBool(ft.limits[v.Args[2].ID]); ok {
			if cVal {
				ft.newLimit(v, lt)
			} else {
				ft.newLimit(v, lf)
			}
			return true
		}
		ft.newLimit(v, limit{
			min:  min(lt.min, lf.min),
			max:  max(lt.max, lf.max),
			umin: min(lt.umin, lf.umin),
			umax: max(lt.umax, lf.umax),
		})
		return true
	case OpAnd64, OpAnd32, OpAnd16, OpAnd8:
		a := ft.limits[v.Args[0].ID]
		b := ft.limits[v.Args[1].ID]
		ft.unsignedMax(v, min(a.umax, b.umax))
		return true
	case OpCtz64NonZero, OpCtz32NonZero, OpCtz16NonZero, OpCtz8NonZero:
		a := v.Args[0]
		al := ft.limits[a.ID]
		if al.umin == 0 {
			al.umin = 1
		}
		if al.umax >= al.umin {
			ft.newLimit(v, al.ctz(uint(a.Type.Size())*8))
		}
		return true
	default:
		return false
	}
}
