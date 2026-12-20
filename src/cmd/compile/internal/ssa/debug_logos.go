// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import "cmd/compile/internal/ir"

const (
	dwarfShareFNVOffset64 uint64 = 14695981039346656037
	dwarfShareFNVPrime64  uint64 = 1099511628211
)

func mixDwarfShareHash(h, x uint64) uint64 {
	return (h ^ x) * dwarfShareFNVPrime64
}

type dwarfLocAlias struct {
	alias VarID
	rep   VarID
}

type dwarfLocSharePlan struct {
	aliases    []dwarfLocAlias
	isAliasVar []bool // indexed by VarID; nil when no aliases exist
}

func (p dwarfLocSharePlan) isAlias(varID VarID) bool {
	return len(p.isAliasVar) != 0 && p.isAliasVar[varID]
}

func addValueNamesForVar(f *Func, state *debugState, varID VarID, singleVals []*Value) {
	slots := state.varSlots[varID]
	for _, slotID := range slots {
		if int(slotID) >= len(f.Names) {
			continue
		}
		vals := singleVals
		if vals == nil {
			vals = f.NamedValues[state.slots[slotID]]
		}
		for _, v := range vals {
			state.valueNames[v.ID] = append(state.valueNames[v.ID], slotID)
		}
	}
}

func dwarfLocSignatureHash(f *Func, state *debugState, varID VarID) (hash uint64, hasNames bool, ok bool) {
	slots := state.varSlots[varID]
	if len(slots) == 0 {
		return 0, false, false
	}
	h := mixDwarfShareHash(dwarfShareFNVOffset64, uint64(len(slots)))
	for _, slotID := range slots {
		slot := state.slots[slotID]
		if slot.Type == nil {
			return 0, false, false
		}
		h = mixDwarfShareHash(h, uint64(slot.Type.Size()))
		var vals []*Value
		if int(slotID) < len(f.Names) {
			vals = f.NamedValues[slot]
		}
		if len(vals) > 0 {
			hasNames = true
		}
		h = mixDwarfShareHash(h, uint64(len(vals)))
		for _, v := range vals {
			h = mixDwarfShareHash(h, uint64(uint32(v.ID)))
		}
	}
	return h, hasNames, true
}

func sameDwarfLocSignature(f *Func, state *debugState, a, b VarID) bool {
	sa := state.varSlots[a]
	sb := state.varSlots[b]
	if len(sa) != len(sb) {
		return false
	}
	for i := range sa {
		slotA := state.slots[sa[i]]
		slotB := state.slots[sb[i]]
		if slotA.Type == nil || slotB.Type == nil || slotA.Type.Size() != slotB.Type.Size() {
			return false
		}
		var va, vb []*Value
		if int(sa[i]) < len(f.Names) {
			va = f.NamedValues[slotA]
		}
		if int(sb[i]) < len(f.Names) {
			vb = f.NamedValues[slotB]
		}
		if len(va) != len(vb) {
			return false
		}
		for j := range va {
			if va[j].ID != vb[j].ID {
				return false
			}
		}
	}
	return true
}

// buildDwarfLocSharePlanAndValueNames groups non-OpVarDef variables backed by
// the same ordered SSA NamedValues IDs and piece sizes, populates
// state.valueNames only for representative and non-aliased variables so
// liveness and buildLocationLists skip duplicate alias work, and returns the
// alias pairs used to assign completed location lists afterward.
func buildDwarfLocSharePlanAndValueNames(f *Func, state *debugState, varDefNames map[*ir.Name]bool) dwarfLocSharePlan {
	numVars := len(state.vars)
	if numVars <= 1 {
		for varID := 0; varID < numVars; varID++ {
			addValueNamesForVar(f, state, VarID(varID), nil)
		}
		return dwarfLocSharePlan{}
	}

	var plan dwarfLocSharePlan
	repByHash := make(map[uint64]VarID, numVars)

	for varID := 0; varID < numVars; varID++ {
		vid := VarID(varID)
		slots := state.varSlots[varID]
		if len(slots) == 0 {
			continue
		}
		if varDefNames[state.vars[varID]] {
			addValueNamesForVar(f, state, vid, nil)
			continue
		}

		// Fast path for single-piece variables avoids a second NamedValues lookup.
		if len(slots) == 1 {
			slotID := slots[0]
			if int(slotID) >= len(f.Names) {
				continue
			}
			slot := state.slots[slotID]
			if slot.Type == nil {
				addValueNamesForVar(f, state, vid, nil)
				continue
			}
			vals := f.NamedValues[slot]
			if len(vals) == 0 {
				continue
			}
			h := mixDwarfShareHash(dwarfShareFNVOffset64, 1)
			h = mixDwarfShareHash(h, uint64(slot.Type.Size()))
			h = mixDwarfShareHash(h, uint64(len(vals)))
			for _, v := range vals {
				h = mixDwarfShareHash(h, uint64(uint32(v.ID)))
			}
			if rep, ok := repByHash[h]; ok {
				if sameDwarfLocSignature(f, state, rep, vid) {
					if plan.isAliasVar == nil {
						plan.isAliasVar = make([]bool, numVars)
					}
					plan.isAliasVar[varID] = true
					plan.aliases = append(plan.aliases, dwarfLocAlias{alias: vid, rep: rep})
					continue
				}
			} else {
				repByHash[h] = vid
			}
			addValueNamesForVar(f, state, vid, vals)
			continue
		}

		h, hasNames, ok := dwarfLocSignatureHash(f, state, vid)
		if !hasNames {
			continue
		}
		if ok {
			if rep, exists := repByHash[h]; exists {
				if sameDwarfLocSignature(f, state, rep, vid) {
					if plan.isAliasVar == nil {
						plan.isAliasVar = make([]bool, numVars)
					}
					plan.isAliasVar[varID] = true
					plan.aliases = append(plan.aliases, dwarfLocAlias{alias: vid, rep: rep})
					continue
				}
			} else {
				repByHash[h] = vid
			}
		}
		addValueNamesForVar(f, state, vid, nil)
	}

	return plan
}

// applyDwarfLocSharePlan assigns each representative's completed read-only
// location list slice directly to its alias variables without cloning.
func applyDwarfLocSharePlan(state *debugState, plan dwarfLocSharePlan) {
	for _, pair := range plan.aliases {
		state.lists[pair.alias] = state.lists[pair.rep]
	}
}
