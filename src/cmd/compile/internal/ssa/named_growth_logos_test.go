// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/types"
	"fmt"
	"math"
	"reflect"
	"testing"
)

type logosGrowthStats struct {
	rounds, visits, rewrites, distributions int
	initial, peakSlots, final               int
}

func logosMeasureMulAdd(t *testing.T, f *Func) logosGrowthStats {
	t.Helper()
	stats := logosGrowthStats{initial: len(f.Entry.Values)}
	block := func(b *Block) bool {
		stats.rounds++
		stats.peakSlots = max(stats.peakSlots, len(b.Values))
		return rewriteBlockgeneric(b)
	}
	value := func(v *Value) bool {
		stats.visits++
		before := v.Op
		if !rewriteValuegeneric(v) {
			return false
		}
		stats.rewrites++
		if before == OpMul64 && v.Op == OpAdd64 {
			stats.distributions++
		}
		return true
	}
	applyRewrite(f, block, value, removeDeadValues)
	stats.final = len(f.Entry.Values)
	t.Logf("iterations=%d visits=%d rewrites=%d distributions=%d initial=%d created=%d peakSlots=%d final=%d",
		stats.rounds, stats.visits, stats.rewrites, stats.distributions, stats.initial, stats.peakSlots-stats.initial, stats.peakSlots, stats.final)
	return stats
}

func logosLoweredMulAdd(t *testing.T, f *Func) (map[Op]int, *types.Type) {
	t.Helper()
	f.pass = &pass{name: "lower"}
	lower(f)
	f.pass = &pass{name: "late lower"}
	lateLower(f)
	checkFunc(f)
	checkLower(f)
	ops := make(map[Op]int)
	for _, v := range f.Entry.Values {
		switch v.Op {
		case OpConst64, OpAdd64, OpMul64:
			t.Fatalf("generic %v survived lowering: %v", v.Op, v.LongString())
		}
		ops[v.Op]++
	}
	ctrl := f.Entry.Controls[0]
	if len(ctrl.Args) != 3 {
		t.Fatalf("expected lowered store with 3 args, got %v", ctrl.LongString())
	}
	return ops, ctrl.Args[1].Type
}

func logosGrowthCase(t *testing.T, arch string, tc logosMulAddCase) (logosGrowthStats, map[Op]int, *types.Type) {
	t.Helper()
	fn := logosMulAddFunc(t, arch, tc)
	stats := logosMeasureMulAdd(t, fn.f)
	if stats.distributions < tc.depth {
		t.Fatalf("distributions=%d, want at least %d (one per level)", stats.distributions, tc.depth)
	}
	result := logosCheckMulAdd(t, fn, tc, int64(math.MaxInt64))
	logosCheckMulAddShape(t, tc, result)
	ops, storedType := logosLoweredMulAdd(t, fn.f)
	if storedType != tc.typ {
		t.Fatalf("lowered result has type %v, want root %v", storedType, tc.typ)
	}
	return stats, ops, storedType
}

func logosAssertGrowth(t *testing.T, prev, cur logosGrowthStats) {
	t.Helper()
	if cur.distributions <= prev.distributions || cur.visits <= prev.visits || cur.rewrites <= prev.rewrites || cur.rounds > prev.rounds {
		t.Fatalf("growth contract violated on doubling: prev %+v cur %+v", prev, cur)
	}
}

func TestLogosNamedMulAddGrowth(t *testing.T) {
	typ := logosNamedIntType("GrowthRoot", testTypes.Int64)
	other := logosNamedIntType("GrowthFactor", testTypes.Int64)
	ops := logosMulAddOps{OpConst64, OpAdd64, OpMul64}
	prevByArch := make(map[string]logosGrowthStats)
	prevMixedByArch := make(map[string]logosGrowthStats)
	firstByDepth := make(map[int]logosGrowthStats)
	for _, depth := range []int{4, 8, 16, 32} {
		for _, arch := range []string{"amd64", "arm64"} {
			t.Run(fmt.Sprintf("%s/depth%d", arch, depth), func(t *testing.T) {
				sameStats, sameOps, sameType := logosGrowthCase(t, arch, logosMulAddCase{ops, typ, typ, 3, 5, depth})
				mixedStats, mixedOps, mixedType := logosGrowthCase(t, arch, logosMulAddCase{ops, typ, other, 3, 5, depth})
				if sameType != typ || mixedType != typ {
					t.Fatalf("lowered result types same=%v mixed=%v, want root %v", sameType, mixedType, typ)
				}
				if mixedStats.rounds > sameStats.rounds || mixedStats.visits > sameStats.visits || mixedStats.rewrites > sameStats.rewrites || mixedStats.distributions > sameStats.distributions {
					t.Fatalf("mixed counts worse than identical type at depth %d %s: same %+v mixed %+v", depth, arch, sameStats, mixedStats)
				}
				if !reflect.DeepEqual(sameOps, mixedOps) {
					t.Fatalf("lowered ops diverged at depth %d %s: same %v mixed %v", depth, arch, sameOps, mixedOps)
				}
				if ref, ok := firstByDepth[depth]; ok {
					if sameStats != ref {
						t.Fatalf("generic counts diverged across architectures at depth %d: %s %+v vs %+v", depth, arch, sameStats, ref)
					}
				} else {
					firstByDepth[depth] = sameStats
				}
				if prev, ok := prevByArch[arch]; ok {
					logosAssertGrowth(t, prev, sameStats)
				}
				if prevMixed, ok := prevMixedByArch[arch]; ok {
					logosAssertGrowth(t, prevMixed, mixedStats)
				}
				prevByArch[arch] = sameStats
				prevMixedByArch[arch] = mixedStats
			})
		}
	}
}
