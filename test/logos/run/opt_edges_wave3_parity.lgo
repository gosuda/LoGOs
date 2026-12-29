// run -O=1
// run -O=2
// run -O=3

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"math"
	"math/bits"
)

var wave3Global uint64

//go:noinline
func proveIntervalsAndBooleans(s []int, i int, x, y uint64) (int, bool, bool) {
	inBounds := i >= 0 && i < len(s)
	val := -1
	if inBounds {
		val = s[i]
	}
	lt := ((x & 7) + 4) < ((y & 3) + 12)
	tzOk := bits.TrailingZeros8(uint8(x)|1) < 8
	return val, lt, tzOk
}

//go:noinline
func fusedContiguousAndBoundary(x uint64, s int64) (int, int, int, int) {
	r1 := 0
	if x == 3 || x == 4 {
		r1 = 1
	}
	r2 := 0
	if s != -1 && s != 0 {
		r2 = 1
	}
	r3 := 0
	if x == 0 || x < 8 {
		r3 = 1
	}
	r4 := 0
	if x != 0 && x < 10 {
		r4 = 1
	}
	return r1, r2, r3, r4
}

//go:noinline
func crossBlockOverwrite(p *[2]uint64, flag bool, a, b uint64) uint64 {
	var local uint64 = a + 11
	wave3Global = a + 22
	p[0] = a
	if flag {
		local = a + 33
		p[1] = 10
	} else {
		local = a + 44
		p[1] = 20
	}
	local = b + 55
	wave3Global = b + 66
	p[0] = b
	return local + p[0] + p[1] + wave3Global
}

//go:noinline
func writeBeforeNilTrap(p, q *uint64, flag bool, a uint64) {
	*p = a
	if flag {
		*q = 1
	} else {
		*q = 2
	}
	*p = a + 99
}

//go:noinline
func condSelectIntAlgebra(a, b int64, flag bool) (int64, uint64, uint64, uint64) {
	x, y := a, b
	if flag {
		x, y = b, a
	}
	var mask, oneBit uint64
	c := uint64(3)
	if flag {
		mask = ^uint64(0)
		oneBit = 1 << 5
		c = 7
	}
	return (x + y) ^ (x ^ y), mask, oneBit, (c*5 + 1)
}

//go:noinline
func condSelectFloatNaNOrder(a, b float64, flag bool) uint64 {
	x, y := a, b
	if flag {
		x, y = b, a
	}
	return math.Float64bits(x + y)
}

//go:noinline
func crossBlockNilDeref(p *[2]uint64, flag bool) uint64 {
	if flag {
		return p[0] + 1
	}
	return p[1] + 2
}

func verifyProveAndFusion() {
	arr := []int{10, 20, 30, 40}
	for k := -2; k <= 6; k++ {
		u := uint64(k + 2)
		v, lt, tz := proveIntervalsAndBooleans(arr, k, u*13, u*7)
		wantV := -1
		if k >= 0 && k < len(arr) {
			wantV = arr[k]
		}
		if v != wantV || !lt || !tz {
			panic("proveIntervalsAndBooleans mismatch")
		}
	}
	for n := -4; n <= 12; n++ {
		u := uint64(n)
		r1, r2, r3, r4 := fusedContiguousAndBoundary(u, int64(n))
		w1 := 0
		if u == 3 || u == 4 {
			w1 = 1
		}
		w2 := 0
		if n != -1 && n != 0 {
			w2 = 1
		}
		w3 := 0
		if u < 8 {
			w3 = 1
		}
		w4 := 0
		if u >= 1 && u < 10 {
			w4 = 1
		}
		if r1 != w1 || r2 != w2 || r3 != w3 || r4 != w4 {
			panic("fusedContiguousAndBoundary mismatch")
		}
	}
}

func recoverPanic(fn func()) (panicked bool) {
	defer func() {
		if recover() != nil {
			panicked = true
		}
	}()
	fn()
	return false
}

func verifyCrossBlockDSEAndPanicOrder() {
	var pair [2]uint64
	gotT := crossBlockOverwrite(&pair, true, 100, 200)
	if pair[0] != 200 || pair[1] != 10 || wave3Global != 266 || gotT != (255+200+10+266) {
		panic("crossBlockOverwrite true mismatch")
	}
	gotF := crossBlockOverwrite(&pair, false, 300, 400)
	if pair[0] != 400 || pair[1] != 20 || wave3Global != 466 || gotF != (455+400+20+466) {
		panic("crossBlockOverwrite false mismatch")
	}

	var observed uint64
	panicked := recoverPanic(func() {
		writeBeforeNilTrap(&observed, nil, true, 777)
	})
	if !panicked || observed != 777 {
		panic("writeBeforeNilTrap lost pre-panic store")
	}
	if !recoverPanic(func() { _ = crossBlockNilDeref(nil, true) }) {
		panic("crossBlockNilDeref(nil, true) must panic")
	}
	if !recoverPanic(func() { _ = crossBlockNilDeref(nil, false) }) {
		panic("crossBlockNilDeref(nil, false) must panic")
	}
}

func verifyCondSelectAlgebra() {
	for i := int64(-16); i <= 16; i++ {
		a, b := i*7-3, i*11+5
		sT, mT, oT, lT := condSelectIntAlgebra(a, b, true)
		sF, mF, oF, lF := condSelectIntAlgebra(a, b, false)
		wantS := (a + b) ^ (a ^ b)
		if sT != wantS || sF != wantS {
			panic("condSelectIntAlgebra swap mismatch")
		}
		if mT != ^uint64(0) || oT != 32 || lT != 36 {
			panic("condSelectIntAlgebra true constants mismatch")
		}
		if mF != 0 || oF != 0 || lF != 16 {
			panic("condSelectIntAlgebra false constants mismatch")
		}
	}
	nan1 := math.Float64frombits(0x7ff8000000000001)
	nan2 := math.Float64frombits(0x7ff8000000000002)
	bF := condSelectFloatNaNOrder(nan1, nan2, false)
	bT := condSelectFloatNaNOrder(nan1, nan2, true)
	if bF != math.Float64bits(nan1+nan2) || bT != math.Float64bits(nan2+nan1) {
		panic("condSelectFloatNaNOrder NaN payload order mismatch")
	}
}

func main() {
	verifyProveAndFusion()
	verifyCrossBlockDSEAndPanicOrder()
	verifyCondSelectAlgebra()
}
