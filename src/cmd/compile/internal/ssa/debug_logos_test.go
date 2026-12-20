// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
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
