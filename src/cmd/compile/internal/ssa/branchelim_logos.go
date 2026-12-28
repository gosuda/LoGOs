// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

// logosBranchElimValueCount counts real speculative instructions in b,
// excluding zero-code inline markers and SSA copies at O2 and O3.
func logosBranchElimValueCount(b *Block) int {
	if !logosO2Enabled() {
		return len(b.Values)
	}
	n := 0
	for _, v := range b.Values {
		if v.Op == OpInlMark || v.Op == OpCopy {
			continue
		}
		n++
	}
	return n
}

func logosBranchElimMaxFuseInsts() int {
	if logosO3Enabled() {
		return 4
	}
	if logosO2Enabled() {
		return 3
	}
	return 2
}

func logosBranchElimMaxElseInsts() int {
	if logosO3Enabled() {
		return 2
	}
	return 1
}

func logosBranchElimAMD64MaxCost() int {
	if logosO3Enabled() {
		return 4
	}
	if logosO2Enabled() {
		return 3
	}
	return 2
}
