// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import "cmd/compile/internal/types"

// A vector group must not touch a new protection page before the scalar loop
// would reach it. A 4 KiB boundary also covers targets with larger pages.
func (p *autovecLoop) pageLocalEnd(page *Block, index, end *Value, bases []*Value) *Value {
	const pageBytes = 4096
	const vectorBytes = 16
	pos, typ := p.store.Pos, &page.Func.Config.Types
	alignmentMask := page.NewValue0I(pos, OpConst64, typ.Uintptr, vectorBytes-1)
	groupMask := page.NewValue0I(pos, OpConst64, typ.Uintptr, pageBytes-vectorBytes)
	zero := page.NewValue0I(pos, OpConst64, typ.Uintptr, 0)
	shift := page.NewValue0I(pos, OpConst64, typ.UInt64, p.lane.shift)
	offset := index
	if p.lane.shift != 0 {
		offset = page.NewValue2I(pos, OpLsh64x64, index.Type, 1, index, shift)
	}
	for _, base := range bases {
		addr := page.NewValue2(pos, OpAdd64, typ.Uintptr, base, offset)
		low := page.NewValue2(pos, OpAnd64, typ.Uintptr, addr, alignmentMask)
		aligned := page.NewValue2(pos, OpEq64, typ.Bool, low, zero)
		// For an unaligned stream, ~addr & groupMask is the number of
		// bytes in whole vectors strictly before the next page boundary.
		complement := page.NewValue1(pos, OpCom64, typ.Uintptr, addr)
		room := page.NewValue2(pos, OpAnd64, typ.Uintptr, complement, groupMask)
		if p.lane.shift != 0 {
			room = page.NewValue2I(pos, OpRsh64Ux64, index.Type, 1, room, shift)
		}
		remaining := page.NewValue2(pos, OpSub64, index.Type, end, index)
		fits := page.NewValue2(pos, OpLeq64U, typ.Bool, remaining, room)
		keep := page.NewValue2(pos, OpOrB, typ.Bool, aligned, fits)
		capped := page.NewValue2(pos, OpAdd64, index.Type, index, room)
		end = page.NewValue3(pos, OpCondSelect, index.Type, end, capped, keep)
	}
	return end
}

func (p *autovecLoop) scalarPageGroup(group *Block, index, mem, end *Value, copies map[*Value]*Value) (next, stored *Value) {
	pos := p.store.Pos
	groupIndex := group.NewValue1(pos, OpPhi, index.Type, index)
	groupMem := group.NewValue1(pos, OpPhi, types.TypeMem, mem)
	clear(copies)
	copies[p.index], copies[p.mem] = groupIndex, groupMem
	var clone func(*Value) *Value
	clone = func(v *Value) *Value {
		if !p.inside(v.Block) {
			return v
		}
		if copy := copies[v]; copy != nil {
			return copy
		}
		copy := group.NewValue0IA(v.Pos, v.Op, v.Type, v.AuxInt, v.Aux)
		copies[v] = copy
		for _, arg := range v.Args {
			copy.AddArg(clone(arg))
		}
		return copy
	}
	next, stored = clone(p.index.Args[1-p.entryIndex]), clone(p.store)
	groupIndex.AddArg(next)
	groupMem.AddArg(stored)
	group.SetControl(group.NewValue2(pos, OpLess64, group.Func.Config.Types.Bool, next, end))
	return next, stored
}
