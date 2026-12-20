// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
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

	cases := []struct {
		name  string
		slots []slotSpec
	}{
		{
			name: "absent_then_matching",
			slots: []slotSpec{
				{name: "absent", init: VarLoc{}, want: VarLoc{}, chg: false},
				{name: "match", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name: "other_reg_and_matching",
			slots: []slotSpec{
				{name: "other", init: VarLoc{Registers: otherBit}, want: VarLoc{Registers: otherBit}, chg: false},
				{name: "other_with_stack", init: VarLoc{Registers: otherBit, StackOffset: oldStack}, want: VarLoc{Registers: otherBit, StackOffset: oldStack}, chg: false},
				{name: "match", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name: "stack_only_and_matching",
			slots: []slotSpec{
				{name: "stack_only", init: VarLoc{StackOffset: oldStack}, want: VarLoc{StackOffset: oldStack}, chg: false},
				{name: "match", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
		{
			name: "mixed_multiple_matching_and_multi_reg",
			slots: []slotSpec{
				{name: "absent", init: VarLoc{}, want: VarLoc{}, chg: false},
				{name: "match_1", init: VarLoc{Registers: srcBit}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
				{name: "other_reg", init: VarLoc{Registers: otherBit}, want: VarLoc{Registers: otherBit}, chg: false},
				{name: "stack_only", init: VarLoc{StackOffset: oldStack}, want: VarLoc{StackOffset: oldStack}, chg: false},
				{name: "match_both_regs", init: VarLoc{Registers: srcBit | otherBit}, want: VarLoc{Registers: srcBit | otherBit, StackOffset: spillStack}, chg: true},
				{name: "match_2_old_stack", init: VarLoc{Registers: srcBit, StackOffset: oldStack}, want: VarLoc{Registers: srcBit, StackOffset: spillStack}, chg: true},
			},
		},
	}

	run := func(t *testing.T, specs []slotSpec) {
		t.Helper()
		c := testConfig(t)
		f := c.config.NewFunc(c.Frontend(), new(Cache))
		b := f.NewBlock(BlockPlain)
		f.Entry = b

		srcVal := b.NewValue0(src.NoXPos, OpArgIntReg, c.config.Types.Int64)
		storeVal := b.NewValue1(src.NoXPos, OpStoreReg, c.config.Types.Int64, srcVal)

		regs := []Register{
			{num: 0, name: "R0"},
			{num: 1, name: "R1"},
		}
		spillHome := LocalSlot{Type: c.config.Types.Int64, Off: int64(spillOff)}
		f.setHome(srcVal, &regs[0])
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
		for _, sp := range specs {
			if sp.chg {
				wantChanged = true
				break
			}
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
	}

	for _, tc := range cases {
		t.Run(tc.name+"/forward", func(t *testing.T) {
			run(t, tc.slots)
		})
		t.Run(tc.name+"/reverse", func(t *testing.T) {
			rev := slices.Clone(tc.slots)
			slices.Reverse(rev)
			run(t, rev)
		})
	}
}

func TestBuildDwarfLocSharePlan(t *testing.T) {
	c := testConfig(t)
	f := c.config.NewFunc(c.Frontend(), new(Cache))
	b := f.NewBlock(BlockPlain)
	f.Entry = b

	v1 := b.NewValue0(src.NoXPos, OpArgIntReg, c.config.Types.Int64)
	v2 := b.NewValue0(src.NoXPos, OpArgIntReg, c.config.Types.Int64)

	nRep := &ir.Name{}
	nAlias := &ir.Name{}
	nDiffOrder := &ir.Name{}
	nDiffSize := &ir.Name{}
	nVarDef := &ir.Name{}

	slotRep := LocalSlot{N: nRep, Type: c.config.Types.Int64, Off: 0}
	slotAlias := LocalSlot{N: nAlias, Type: c.config.Types.Int64, Off: 0}
	slotDiffOrder := LocalSlot{N: nDiffOrder, Type: c.config.Types.Int64, Off: 0}
	slotDiffSize := LocalSlot{N: nDiffSize, Type: c.config.Types.Int32, Off: 0}
	slotVarDef := LocalSlot{N: nVarDef, Type: c.config.Types.Int64, Off: 0}

	f.NamedValues[slotRep] = []*Value{v1, v2}
	f.NamedValues[slotAlias] = []*Value{v1, v2}
	f.NamedValues[slotDiffOrder] = []*Value{v2, v1}
	f.NamedValues[slotDiffSize] = []*Value{v1, v2}
	f.NamedValues[slotVarDef] = []*Value{v1, v2}

	state := &debugState{
		vars: []*ir.Name{nRep, nAlias, nDiffOrder, nDiffSize, nVarDef},
		slots: []LocalSlot{
			slotRep,
			slotAlias,
			slotDiffOrder,
			slotDiffSize,
			slotVarDef,
		},
		varSlots: [][]SlotID{
			{0},
			{1},
			{2},
			{3},
			{4},
		},
		lists: [][]LocListEntry{
			{{StartBlock: 1, StartValue: 1, EndBlock: 2, EndValue: 2, Expr: []byte{0x50}}},
			nil,
			{{StartBlock: 1, StartValue: 1, EndBlock: 2, EndValue: 2, Expr: []byte{0x51}}},
			{{StartBlock: 1, StartValue: 1, EndBlock: 2, EndValue: 2, Expr: []byte{0x52}}},
			{{StartBlock: 1, StartValue: 1, EndBlock: 2, EndValue: 2, Expr: []byte{0x53}}},
		},
	}

	varDefNames := map[*ir.Name]bool{nVarDef: true}
	plan := buildDwarfLocSharePlan(f, state, varDefNames)

	if got := plan.aliases[VarID(1)]; got != VarID(0) {
		t.Fatalf("alias var 1 rep = %d, want 0", got)
	}
	if _, ok := plan.aliases[VarID(2)]; ok {
		t.Fatalf("diff-order var 2 should not share with var 0")
	}
	if _, ok := plan.aliases[VarID(3)]; ok {
		t.Fatalf("diff-size var 3 should not share with var 0")
	}
	if _, ok := plan.aliases[VarID(4)]; ok {
		t.Fatalf("OpVarDef var 4 should not share with var 0")
	}

	applyDwarfLocSharePlan(state, plan)
	if len(state.lists[1]) != 1 || state.lists[1][0].Expr[0] != 0x50 {
		t.Fatalf("lists[1] = %+v, want cloned lists[0]", state.lists[1])
	}
	// Mutating representative Expr must not mutate alias Expr.
	state.lists[0][0].Expr[0] = 0x99
	if state.lists[1][0].Expr[0] != 0x50 {
		t.Fatalf("alias Expr aliased representative slice: got 0x%x, want 0x50", state.lists[1][0].Expr[0])
	}
}
