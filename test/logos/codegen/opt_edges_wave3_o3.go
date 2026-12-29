// asmcheck -O=3

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package codegen

func condSelectConstArmLift(flag bool) uint64 {
	x := uint64(3)
	if flag {
		x = 7
	}
	// amd64:"MOVL [$]16" "MOVL [$]36" "CMOV" -"LEAQ" -"IMULQ"
	// arm64:"MOVD [$]36" "MOVD [$]16" "CSEL" -"ADD" -"MUL"
	return (x * 5) + 1
}

func condSelectConstArmFoldEqual(flag bool) uint64 {
	x := uint64(0x1234)
	if flag {
		x = 0x9234
	}
	// amd64:"MOVL [$]35, AX" -"CMOV" -"SHRQ"
	// arm64:"MOVD [$]35, R0" -"CSEL" -"LSR"
	return (x >> 4) & 0xff
}
