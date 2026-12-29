// asmcheck -O=2

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codegen

import "math/bits"

func forwardBoolIntervalFold(x, y uint64) bool {
	// amd64:"MOVL [$]1, AX" -"CMPQ" -"ANDL"
	// arm64:"MOVD [$]1, R0" -"CMP" -"AND"
	return ((x & 7) + 4) < ((y & 3) + 12)
}

func ctzNonZeroIntervalFold(x uint8) bool {
	// amd64:"MOVL [$]1, AX" -"BSFL" -"TZCNTL" -"CMPQ"
	// arm64:"MOVD [$]1, R0" -"RBIT" -"CLZ" -"CMP"
	return bits.TrailingZeros8(x|1) < 8
}

func contiguousEqIf(x uint64, a, b int) int {
	// amd64:"CMPQ .*, [$]2" -"CMPQ .*, [$]3" -"CMPQ .*, [$]4"
	// arm64:"CMP [$]2," -"CMP [$]3," -"CMP [$]4,"
	if x == 3 || x == 4 {
		return a
	}
	return b
}

func boundaryEqSubsumedRangeIf(x uint64, a, b int) int {
	// amd64:"CMPQ .*, [$]8" -"TESTQ" -"SETEQ"
	// arm64:"CMP [$]8," -"CBNZ" -"CSET"
	if x == 0 || x < 8 {
		return a
	}
	return b
}

func crossBlockPostDomDSE(p *[2]uint64, flag bool, a, b uint64) {
	// amd64:-`MOVQ CX, \(AX\)`
	// arm64:-`MOVD R2, \(R0\)`
	p[0] = a
	if flag {
		p[1] = 1
	} else {
		p[1] = 2
	}
	// amd64:`MOVQ DI, \(AX\)`
	// arm64:`MOVD R3, \(R0\)`
	p[0] = b
}

func condSelectSymmetricSwapSum(a, b int64, flag bool) int64 {
	x, y := a, b
	if flag {
		x, y = b, a
	}
	// amd64:"ADDQ" -"CMOV"
	// arm64:"ADD" -"CSEL"
	return x + y
}

func condSelectAllOnesMask(flag bool) uint64 {
	var m uint64
	if flag {
		m = ^uint64(0)
	}
	// amd64:"NEGQ" -"CMOV"
	// arm64:"NEG" -"CSEL"
	return m
}
