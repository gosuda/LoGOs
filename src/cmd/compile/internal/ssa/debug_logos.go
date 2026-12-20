// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/ir"
	"slices"
	"strconv"
	"strings"
)

type dwarfLocSharePlan struct {
	aliases map[VarID]VarID // alias varID -> representative varID
}

// buildDwarfLocSharePlan identifies variables backed by the same ordered SSA
// values and piece sizes so their completed location lists can share a single
// representative calculation after buildLocationLists. Variables with OpVarDef
// or empty slot lists are excluded.
func buildDwarfLocSharePlan(f *Func, state *debugState, varDefNames map[*ir.Name]bool) dwarfLocSharePlan {
	numVars := len(state.vars)
	if numVars <= 1 {
		return dwarfLocSharePlan{}
	}

	var b strings.Builder
	repByKey := make(map[string]VarID, numVars)
	var aliases map[VarID]VarID

	for varID := 0; varID < numVars; varID++ {
		n := state.vars[varID]
		if varDefNames[n] {
			continue
		}
		slots := state.varSlots[varID]
		if len(slots) == 0 {
			continue
		}

		b.Reset()
		b.WriteString(strconv.Itoa(len(slots)))
		b.WriteByte(';')
		for _, slotID := range slots {
			slot := state.slots[slotID]
			b.WriteByte('p')
			b.WriteString(strconv.FormatInt(slot.Type.Size(), 10))
			b.WriteByte(':')
			vals := f.NamedValues[slot]
			b.WriteString(strconv.Itoa(len(vals)))
			for _, v := range vals {
				b.WriteByte(',')
				b.WriteString(strconv.FormatInt(int64(v.ID), 10))
			}
			b.WriteByte(';')
		}

		key := b.String()
		if rep, ok := repByKey[key]; ok {
			if aliases == nil {
				aliases = make(map[VarID]VarID)
			}
			aliases[VarID(varID)] = rep
		} else {
			repByKey[key] = VarID(varID)
		}
	}

	return dwarfLocSharePlan{aliases: aliases}
}

// applyDwarfLocSharePlan clones each representative's completed location list
// into its matching alias variables with independent Expr byte slices.
func applyDwarfLocSharePlan(state *debugState, plan dwarfLocSharePlan) {
	if len(plan.aliases) == 0 {
		return
	}
	for aliasID, repID := range plan.aliases {
		src := state.lists[repID]
		dst := make([]LocListEntry, len(src))
		for i, entry := range src {
			entry.Expr = slices.Clone(entry.Expr)
			dst[i] = entry
		}
		state.lists[aliasID] = dst
	}
}
