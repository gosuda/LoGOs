// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import "cmd/compile/internal/ir"

const (
	logosNilCheckScanBudgetO2 = 16
	logosNilCheckScanBudgetO3 = 32
)

func logosNilCheckScanBudget() int {
	if logosO3Enabled() {
		return logosNilCheckScanBudgetO3
	}
	return logosNilCheckScanBudgetO2
}

func nilcheckLogosInvalidatesCross(v *Value) bool {
	if opcodeTable[v.Op].nilCheck || v.Op.IsCall() || v.Op.HasSideEffects() {
		return true
	}
	return v.Type.IsTuple()
}

func nilcheckLogosSmallOffset(v *Value) bool {
	switch opcodeTable[v.Op].auxType {
	case auxSym:
		return v.Aux == nil
	case auxSymOff:
		return v.Aux == nil && v.AuxInt >= 0 && v.AuxInt < minZeroPage
	case auxSymValAndOff:
		off := ValAndOff(v.AuxInt).Off()
		return v.Aux == nil && off >= 0 && off < minZeroPage
	case auxInt32, auxInt64, auxNone, auxSizeAndAlign:
		return true
	default:
		return false
	}
}

// nilcheckLogosCollectEntryFaults scans the trap-free, store-free prefix of
// succ and records every pointer guaranteed to fault on a real non-nilCheck
// dereferencing instruction with offset in [0, minZeroPage). Excluding
// nilCheck ops prevents cyclic mutual deletion across basic-block loops.
func nilcheckLogosCollectEntryFaults(succ *Block, out *sparseSet, budget int) {
	out.clear()
	if succ.Kind == BlockExit {
		return
	}
	steps := 0
	for _, v := range succ.Values {
		if v.Op == OpPhi {
			continue
		}
		if v.Type.IsMemory() || (v.Type.IsTuple() && v.Type.FieldType(1).IsMemory()) {
			if v.Op == OpVarLive || (v.Op == OpVarDef && !v.Aux.(*ir.Name).Type().HasPointers()) {
				continue
			}
			// Record any fault triggered by this store itself before stopping.
			if !opcodeTable[v.Op].nilCheck && nilcheckLogosSmallOffset(v) {
				if opcodeTable[v.Op].faultOnNilArg0 {
					out.add(v.Args[0].ID)
				}
				if opcodeTable[v.Op].faultOnNilArg1 && (faultOnLoad || v.Op != OpPPC64LoweredMove) {
					out.add(v.Args[1].ID)
				}
			}
			return
		}
		if nilcheckLogosInvalidatesCross(v) {
			return
		}
		if !opcodeTable[v.Op].nilCheck && nilcheckLogosSmallOffset(v) {
			if opcodeTable[v.Op].faultOnNilArg0 && faultOnLoad {
				out.add(v.Args[0].ID)
			}
			if opcodeTable[v.Op].faultOnNilArg1 && faultOnLoad {
				out.add(v.Args[1].ID)
			}
		}
		steps++
		if steps >= budget {
			return
		}
	}
}

// nilcheckLogosSeedFromSuccs seeds crossUnnecessary at the tail of b from
// pointers guaranteed to fault on entry to every outgoing successor of b.
func nilcheckLogosSeedFromSuccs(b *Block, crossUnnecessary, scratch *sparseSet) {
	crossUnnecessary.clear()
	if !logosO2Enabled() {
		return
	}
	budget := logosNilCheckScanBudget()
	switch len(b.Succs) {
	case 1:
		s0 := b.Succs[0].b
		if s0 == b {
			return
		}
		nilcheckLogosCollectEntryFaults(s0, crossUnnecessary, budget)
	case 2:
		s0, s1 := b.Succs[0].b, b.Succs[1].b
		if s0 == b || s1 == b {
			return
		}
		if s0 == s1 {
			nilcheckLogosCollectEntryFaults(s0, crossUnnecessary, budget)
			return
		}
		nilcheckLogosCollectEntryFaults(s0, crossUnnecessary, budget)
		if crossUnnecessary.size() == 0 {
			return
		}
		nilcheckLogosCollectEntryFaults(s1, scratch, budget)
		if scratch.size() == 0 {
			crossUnnecessary.clear()
			return
		}
		// Retain only IDs present in both s0 and s1 entry fault sets.
		var keep []ID
		for _, id := range crossUnnecessary.contents() {
			if scratch.contains(id) {
				keep = append(keep, id)
			}
		}
		crossUnnecessary.clear()
		for _, id := range keep {
			crossUnnecessary.add(id)
		}
	}
}
