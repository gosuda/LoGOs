// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"bytes"
	"cmd/compile/internal/ir"
	"cmd/internal/src"
	"slices"
	"testing"
)

func TestProcessValueStoreReg(t *testing.T) {
	type slotSpec struct {
		name string
		init VarLoc
		want VarLoc
		chg  bool
	}

	const (
		oldOff   int32 = 8
		spillOff int32 = 24
	)
	oldStack := StackOffset(oldOff<<1 | 1)
	spillStack := StackOffset(spillOff<<1 | 1)
	srcBit := RegisterSet(1 << 0)
	otherBit := RegisterSet(1 << 1)

	regs := []Register{{num: 0, name: "R0"}, {num: 1, name: "R1"}}
	cases := []struct {
		name    string
		slots   []slotSpec
		srcHome Location
	}{
		{
			name:    "absent_then_matching",
			srcHome: &regs[0],
			slots: []slotSpec{
				{name: "absent", init: VarLoc{}, want: VarLoc{}, chg: false},
				{name: "match", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name:    "other_reg_and_matching",
			srcHome: &regs[0],
			slots: []slotSpec{
				{name: "other", init: VarLoc{Registers: otherBit}, want: VarLoc{Registers: otherBit}, chg: false},
				{name: "other_with_stack", init: VarLoc{Registers: otherBit, StackOffset: oldStack}, want: VarLoc{Registers: otherBit, StackOffset: oldStack}, chg: false},
				{name: "match", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name:    "stack_only_and_matching",
			srcHome: &regs[0],
			slots: []slotSpec{
				{name: "stack_only", init: VarLoc{StackOffset: oldStack}, want: VarLoc{StackOffset: oldStack}, chg: false},
				{name: "match", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name:    "mixed_multiple_matching_and_multi_reg",
			srcHome: &regs[0],
			slots: []slotSpec{
				{name: "absent", init: VarLoc{}, want: VarLoc{}, chg: false},
				{name: "match_1", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
				{name: "other_reg", init: VarLoc{Registers: otherBit}, want: VarLoc{Registers: otherBit}, chg: false},
				{name: "stack_only", init: VarLoc{StackOffset: oldStack}, want: VarLoc{StackOffset: oldStack}, chg: false},
				{name: "match_both_regs", init: VarLoc{Registers: srcBit | otherBit}, want: VarLoc{Registers: srcBit | otherBit, StackOffset: spillStack}, chg: true},
				{name: "match_2_old_stack", init: VarLoc{Registers: srcBit, StackOffset: oldStack}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name:    "non_register_source_local_slot",
			srcHome: LocalSlot{},
			slots: []slotSpec{
				{name: "match", init: VarLoc{Registers: srcBit, StackOffset: oldStack}, want: VarLoc{Registers: srcBit, StackOffset: oldStack}, chg: false},
				{name: "match_other", init: VarLoc{Registers: srcBit | otherBit, StackOffset: oldStack}, want: VarLoc{Registers: srcBit | otherBit, StackOffset: oldStack}, chg: false},
			},
		},
		{
			name:    "non_register_source_nil",
			srcHome: nil,
			slots: []slotSpec{
				{name: "match", init: VarLoc{Registers: srcBit, StackOffset: oldStack}, want: VarLoc{Registers: srcBit, StackOffset: oldStack}, chg: false},
			},
		},
	}

	run := func(t *testing.T, specs []slotSpec, srcHome Location) {
		t.Helper()
		c := testConfig(t)
		f := c.config.NewFunc(c.Frontend(), new(Cache))
		b := f.NewBlock(BlockPlain)
		f.Entry = b

		srcVal := b.NewValue0(src.NoXPos, OpArgIntReg, c.config.Types.Int64)
		storeVal := b.NewValue1(src.NoXPos, OpStoreReg, c.config.Types.Int64, srcVal)

		spillHome := LocalSlot{Type: c.config.Types.Int64, Off: int64(spillOff)}
		f.setHome(srcVal, srcHome)
		f.setHome(storeVal, spillHome)

		numSlots := len(specs)
		localSlots := make([]LocalSlot, numSlots)
		slotVars := make([]VarID, numSlots)
		vSlots := make([]SlotID, numSlots)
		curSlots := make([]VarLoc, numSlots)
		curRegs := make([][]SlotID, len(regs))

		for i, sp := range specs {
			sid := SlotID(i)
			localSlots[i] = LocalSlot{Type: c.config.Types.Int64, Off: int64(i * 8)}
			slotVars[i] = VarID(i)
			vSlots[i] = sid
			curSlots[i] = sp.init
			for r := range regs {
				if sp.init.Registers&(RegisterSet(1)<<uint8(r)) != 0 {
					curRegs[r] = append(curRegs[r], sid)
				}
			}
		}

		state := &debugState{
			f:            f,
			loggingLevel: 2,
			registers:    regs,
			slots:        localSlots,
			slotVars:     slotVars,
			stackOffset:  func(s LocalSlot) int32 { return int32(s.Off) },
			currentState: stateAtPC{
				slots:     curSlots,
				registers: curRegs,
			},
			changedVars:  newSparseSet(numSlots),
			changedSlots: newSparseSet(numSlots),
		}

		wantChanged := false
		wantChangedCount := 0
		for _, sp := range specs {
			if sp.chg {
				wantChanged = true
				wantChangedCount++
			}
		}

		wantRegs := make([][]SlotID, len(state.currentState.registers))
		for i := range wantRegs {
			wantRegs[i] = slices.Clone(state.currentState.registers[i])
		}

		gotChanged := state.processValue(storeVal, vSlots, nil)
		if gotChanged != wantChanged {
			t.Errorf("processValue changed = %v, want %v", gotChanged, wantChanged)
		}
		for i, sp := range specs {
			sid := SlotID(i)
			if got := state.currentState.slots[sid]; got != sp.want {
				t.Errorf("slot %s (%d): got %v, want %v", sp.name, i, got, sp.want)
			}
			if got := state.changedSlots.contains(ID(sid)); got != sp.chg {
				t.Errorf("slot %s (%d): changedSlots.contains = %v, want %v", sp.name, i, got, sp.chg)
			}
			if got := state.changedVars.contains(ID(i)); got != sp.chg {
				t.Errorf("slot %s (%d): changedVars.contains = %v, want %v", sp.name, i, got, sp.chg)
			}
		}
		if got := state.changedSlots.size(); got != wantChangedCount {
			t.Errorf("changedSlots.size() = %d, want %d", got, wantChangedCount)
		}
		if got := state.changedVars.size(); got != wantChangedCount {
			t.Errorf("changedVars.size() = %d, want %d", got, wantChangedCount)
		}
		for i := range wantRegs {
			if !slices.Equal(state.currentState.registers[i], wantRegs[i]) {
				t.Errorf("registers[%d] = %v, want %v", i, state.currentState.registers[i], wantRegs[i])
			}
		}
	}

	for _, tc := range cases {
		t.Run(tc.name+"/forward", func(t *testing.T) {
			run(t, tc.slots, tc.srcHome)
		})
		t.Run(tc.name+"/reverse", func(t *testing.T) {
			rev := slices.Clone(tc.slots)
			slices.Reverse(rev)
			run(t, rev, tc.srcHome)
		})
	}
}

func TestBuildDwarfLocSharePlan(t *testing.T) {
	c := testConfig(t)
	f := c.config.NewFunc(c.Frontend(), new(Cache))
	b := f.NewBlock(BlockPlain)
	b.Kind = BlockRet
	f.Entry = b

	v1 := b.NewValue0(src.NoXPos, OpArgIntReg, c.config.Types.Int64)
	v2 := b.NewValue0(src.NoXPos, OpArgIntReg, c.config.Types.Int64)
	spill := b.NewValue1(src.NoXPos, OpStoreReg, c.config.Types.Int64, v1)
	vRet := b.NewValue0(src.NoXPos, OpInitMem, c.config.Types.Int64)
	b.SetControl(vRet)

	reg0 := &c.config.registers[0]
	reg1 := &c.config.registers[1]
	f.setHome(v1, reg0)
	f.setHome(v2, reg1)
	f.setHome(spill, LocalSlot{Type: c.config.Types.Int64, Off: 32})

	nRep := &ir.Name{}
	nAlias := &ir.Name{}
	nDiffOrder := &ir.Name{}
	nDiffSize := &ir.Name{}
	nVarDef := &ir.Name{}
	nMultiRep := &ir.Name{}
	nMultiAlias := &ir.Name{}
	nMultiDiffSize := &ir.Name{}

	slotRep := LocalSlot{N: nRep, Type: c.config.Types.Int64, Off: 0}
	slotAlias := LocalSlot{N: nAlias, Type: c.config.Types.Int64, Off: 0}
	slotDiffOrder := LocalSlot{N: nDiffOrder, Type: c.config.Types.Int64, Off: 0}
	slotDiffSize := LocalSlot{N: nDiffSize, Type: c.config.Types.Int32, Off: 0}
	slotVarDef := LocalSlot{N: nVarDef, Type: c.config.Types.Int64, Off: 0}
	slotMultiRep0 := LocalSlot{N: nMultiRep, Type: c.config.Types.Int64, Off: 0}
	slotMultiRep1 := LocalSlot{N: nMultiRep, Type: c.config.Types.Int32, Off: 8}
	slotMultiAlias0 := LocalSlot{N: nMultiAlias, Type: c.config.Types.Int64, Off: 0}
	slotMultiAlias1 := LocalSlot{N: nMultiAlias, Type: c.config.Types.Int32, Off: 8}
	slotMultiDiff0 := LocalSlot{N: nMultiDiffSize, Type: c.config.Types.Int32, Off: 0}
	slotMultiDiff1 := LocalSlot{N: nMultiDiffSize, Type: c.config.Types.Int64, Off: 8}

	f.Names = []*LocalSlot{
		&slotRep,
		&slotAlias,
		&slotDiffOrder,
		&slotDiffSize,
		&slotVarDef,
		&slotMultiRep0,
		&slotMultiRep1,
		&slotMultiAlias0,
		&slotMultiAlias1,
		&slotMultiDiff0,
		&slotMultiDiff1,
	}

	f.NamedValues[slotRep] = []*Value{v1, v2}
	f.NamedValues[slotAlias] = []*Value{v1, v2}
	f.NamedValues[slotDiffOrder] = []*Value{v2, v1}
	f.NamedValues[slotDiffSize] = []*Value{v1, v2}
	f.NamedValues[slotVarDef] = []*Value{v1, v2}
	f.NamedValues[slotMultiRep0] = []*Value{v1}
	f.NamedValues[slotMultiRep1] = []*Value{v2}
	f.NamedValues[slotMultiAlias0] = []*Value{v1}
	f.NamedValues[slotMultiAlias1] = []*Value{v2}
	f.NamedValues[slotMultiDiff0] = []*Value{v1}
	f.NamedValues[slotMultiDiff1] = []*Value{v2}

	varDefNames := map[*ir.Name]bool{nVarDef: true}

	newState := func() *debugState {
		vars := []*ir.Name{nRep, nAlias, nDiffOrder, nDiffSize, nVarDef, nMultiRep, nMultiAlias, nMultiDiffSize}
		slots := make([]LocalSlot, len(f.Names))
		for i, s := range f.Names {
			slots[i] = *s
		}
		varSlots := [][]SlotID{
			{0},
			{1},
			{2},
			{3},
			{4},
			{5, 6},
			{7, 8},
			{9, 10},
		}
		slotVars := make([]VarID, len(slots))
		for varID, parts := range varSlots {
			for _, sid := range parts {
				slotVars[sid] = VarID(varID)
			}
		}
		state := &debugState{
			f:           f,
			ctxt:        c.config.ctxt,
			registers:   c.config.registers,
			vars:        vars,
			slots:       slots,
			varSlots:    varSlots,
			slotVars:    slotVars,
			stackOffset: func(s LocalSlot) int32 { return int32(s.Off) },
		}
		state.initializeCache(f, len(vars), len(slots))
		return state
	}

	// Run with sharing enabled (skips alias valueNames before liveness/list gen).
	shared := newState()
	plan := buildDwarfLocSharePlanAndValueNames(f, shared, varDefNames)

	if !plan.isAlias(1) {
		t.Fatalf("expected var 1 (alias) to be aliased to var 0")
	}
	if !plan.isAlias(6) {
		t.Fatalf("expected var 6 (multi-piece alias) to be aliased to var 5")
	}
	for _, vid := range []VarID{0, 2, 3, 4, 5, 7} {
		if plan.isAlias(vid) {
			t.Fatalf("var %d should not be aliased", vid)
		}
	}

	// Confirm alias SlotIDs (1, 7, 8) were never inserted into state.valueNames.
	for _, v := range []*Value{v1, v2} {
		for _, sid := range shared.valueNames[v.ID] {
			if sid == 1 || sid == 7 || sid == 8 {
				t.Fatalf("alias slot %d present in valueNames[%v]", sid, v)
			}
		}
	}

	blockLocs := shared.liveness()
	shared.buildLocationLists(blockLocs)
	if len(shared.lists[1]) != 0 || len(shared.lists[6]) != 0 {
		t.Fatalf("alias lists should be empty before applyDwarfLocSharePlan: len(1)=%d len(6)=%d", len(shared.lists[1]), len(shared.lists[6]))
	}
	applyDwarfLocSharePlan(shared, plan)

	// Confirm zero-copy slice sharing between representative and alias.
	if len(shared.lists[0]) == 0 || &shared.lists[1][0] != &shared.lists[0][0] {
		t.Fatalf("expected var 1 to share backing slice with var 0")
	}
	if len(shared.lists[5]) == 0 || &shared.lists[6][0] != &shared.lists[5][0] {
		t.Fatalf("expected var 6 to share backing slice with var 5")
	}

	// Run unshared baseline and require identical location lists for every variable.
	base := newState()
	for varID := range base.vars {
		addValueNamesForVar(f, base, VarID(varID), nil)
	}
	baseBlockLocs := base.liveness()
	base.buildLocationLists(baseBlockLocs)

	for varID := range base.vars {
		want := base.lists[varID]
		got := shared.lists[varID]
		if len(got) != len(want) {
			t.Fatalf("var %d: len(lists) = %d, want %d", varID, len(got), len(want))
		}
		for i := range want {
			if got[i].StartBlock != want[i].StartBlock ||
				got[i].StartValue != want[i].StartValue ||
				got[i].EndBlock != want[i].EndBlock ||
				got[i].EndValue != want[i].EndValue ||
				!bytes.Equal(got[i].Expr, want[i].Expr) {
				t.Fatalf("var %d entry %d: got %+v, want %+v", varID, i, got[i], want[i])
			}
		}
	}
}
