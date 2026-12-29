// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import "cmd/compile/internal/types"

const (
	logosDSEMaxSuccsO2 = 4
	logosDSEMaxSuccsO3 = 8
	logosDSEMaxKeysO2  = 16
	logosDSEMaxKeysO3  = 32
)

type logosDSEBaseKind uint8

const (
	logosDSEBaseUnknown logosDSEBaseKind = iota
	logosDSEBaseLocal
	logosDSEBaseGlobal
	logosDSEBaseSSA
)

type logosDSEKey struct {
	kind    logosDSEBaseKind
	aux     any
	id      ID
	blockID ID
}

func logosDSESuccBudget() (maxSuccs, maxKeys int) {
	if logosO3Enabled() {
		return logosDSEMaxSuccsO3, logosDSEMaxKeysO3
	}
	return logosDSEMaxSuccsO2, logosDSEMaxKeysO2
}

func logosDSEExtractBase(ptr *Value) (key logosDSEKey, off int64, ok bool) {
	base, relOff := logosBaseAndOffset(ptr)
	if base == nil {
		return logosDSEKey{}, 0, false
	}
	switch base.Op {
	case OpLocalAddr:
		if base.Aux == nil {
			return logosDSEKey{}, 0, false
		}
		return logosDSEKey{kind: logosDSEBaseLocal, aux: base.Aux}, relOff + base.AuxInt, true
	case OpAddr:
		if base.Aux == nil || len(base.Args) == 0 || base.Args[0].Op != OpSB || symIsRO(auxToSym(base.Aux)) {
			return logosDSEKey{}, 0, false
		}
		return logosDSEKey{kind: logosDSEBaseGlobal, aux: base.Aux}, relOff + base.AuxInt, true
	default:
		return logosDSEKey{kind: logosDSEBaseSSA, id: base.ID, blockID: base.Block.ID}, relOff, true
	}
}

func logosDSECloneRanges(sr *shadowRanges) *shadowRanges {
	if sr == nil || len(sr.ranges) == 0 {
		return nil
	}
	cp := make([]shadowRange, len(sr.ranges))
	copy(cp, sr.ranges)
	return &shadowRanges{ranges: cp}
}

// logosDSEIntersectRanges computes the exact byte-interval intersection of a
// and b (both maintaining disjoint [lo, hi) half-open ranges).
func logosDSEIntersectRanges(a, b *shadowRanges) *shadowRanges {
	if a == nil || b == nil || len(a.ranges) == 0 || len(b.ranges) == 0 {
		return nil
	}
	var out []shadowRange
	for _, ra := range a.ranges {
		for _, rb := range b.ranges {
			lo := max(ra.lo, rb.lo)
			hi := min(ra.hi, rb.hi)
			if lo < hi {
				out = append(out, shadowRange{lo: lo, hi: hi})
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return &shadowRanges{ranges: out}
}

func logosDSEBlockNoUnchainedTrap(b *Block) bool {
	if b.Kind == BlockExit {
		return false
	}
	for _, v := range b.Values {
		switch v.Op {
		case OpDiv64, OpDiv64u, OpDiv32, OpDiv32u, OpDiv16, OpDiv16u, OpDiv8, OpDiv8u,
			OpMod64, OpMod64u, OpMod32, OpMod32u, OpMod16, OpMod16u, OpMod8, OpMod8u:
			return false
		}
	}
	return true
}

func logosDSEBlockTrapFree(b *Block) bool {
	if !logosDSEBlockNoUnchainedTrap(b) {
		return false
	}
	for _, v := range b.Values {
		if opcodeTable[v.Op].nilCheck || v.Op.IsCall() || v.Op.HasSideEffects() {
			return false
		}
	}
	return true
}

func logosDSEBlockHasMemRead(b *Block) bool {
	for _, v := range b.Values {
		if v.Op == OpPhi {
			continue
		}
		if v.Type.IsMemory() {
			switch v.Op {
			case OpStore, OpZero, OpVarDef, OpCopy:
				continue
			case OpMove:
				if v.Args[1].Op == OpAddr && symIsRO(auxToSym(v.Args[1].Aux)) {
					continue
				}
				return true
			default:
				return true
			}
		}
		if v.Op == OpLocalAddr || v.Op == OpInlMark || v.Op == OpConvert {
			continue
		}
		for _, a := range v.Args {
			if a.Type.IsMemory() {
				return true
			}
		}
	}
	return false
}

func logosDSESeedFromSuccs(b *Block, postIdx []int, entryShadows []map[logosDSEKey]*shadowRanges, maxSuccs, maxKeys int) map[logosDSEKey]*shadowRanges {
	if len(b.Succs) == 0 || len(b.Succs) > maxSuccs {
		return nil
	}
	bi := postIdx[b.ID]
	s0 := b.Succs[0].b
	if postIdx[s0.ID] >= bi {
		return nil
	}
	first := entryShadows[s0.ID]
	if len(first) == 0 {
		return nil
	}
	seeded := make(map[logosDSEKey]*shadowRanges, min(len(first), maxKeys))
	for k, sr := range first {
		if len(seeded) >= maxKeys {
			break
		}
		if cloned := logosDSECloneRanges(sr); cloned != nil {
			seeded[k] = cloned
		}
	}
	for i := 1; i < len(b.Succs); i++ {
		si := b.Succs[i].b
		if postIdx[si.ID] >= bi {
			return nil
		}
		other := entryShadows[si.ID]
		if len(other) == 0 {
			return nil
		}
		for k, cur := range seeded {
			inter := logosDSEIntersectRanges(cur, other[k])
			if inter == nil {
				delete(seeded, k)
			} else {
				seeded[k] = inter
			}
		}
		if len(seeded) == 0 {
			return nil
		}
	}
	return seeded
}

// dseLogos performs intra-block and cross-block forward-DAG post-dominating
// dead store elimination across canonicalized OpLocalAddr, static OpAddr, and
// SSA pointer bases.
func dseLogos(f *Func) bool {
	if !logosO2Enabled() {
		return false
	}
	maxSuccs, maxKeys := logosDSESuccBudget()

	// Precompute function-wide memory states that may be read by loads, calls,
	// OpNilCheck, OpVarLive, or function exit/return controls.
	globalLoadUse := f.newSparseSet(f.NumValues())
	defer f.retSparseSet(globalLoadUse)

	for _, b := range f.Blocks {
		for _, c := range b.ControlValues() {
			if c.Type.IsMemory() {
				globalLoadUse.add(c.ID)
			}
		}
		for _, v := range b.Values {
			if v.Op == OpPhi {
				continue
			}
			if v.Type.IsMemory() {
				for _, a := range v.Args {
					if !a.Type.IsMemory() {
						continue
					}
					switch v.Op {
					case OpStore, OpZero, OpVarDef, OpCopy:
					case OpMove:
						if v.Args[1].Op == OpAddr && symIsRO(auxToSym(v.Args[1].Aux)) {
							break
						}
						fallthrough
					default:
						globalLoadUse.add(a.ID)
					}
				}
			} else {
				if v.Op == OpLocalAddr || v.Op == OpInlMark || v.Op == OpConvert {
					continue
				}
				for _, a := range v.Args {
					if a.Type.IsMemory() {
						globalLoadUse.add(a.ID)
					}
				}
			}
		}
	}

	po := f.postorder()
	postIdx := make([]int, f.NumBlocks())
	for i := range postIdx {
		postIdx[i] = -1
	}
	for idx, b := range po {
		postIdx[b.ID] = idx
	}

	entryShadows := make([]map[logosDSEKey]*shadowRanges, f.NumBlocks())
	storeUse := f.newSparseSet(f.NumValues())
	defer f.retSparseSet(storeUse)
	var stores []*Value

	for _, b := range po {
		storeUse.clear()
		stores = stores[:0]
		var memPhi *Value
		for _, v := range b.Values {
			if v.Op == OpPhi {
				if v.Type.IsMemory() {
					memPhi = v
				}
				continue
			}
			if v.Type.IsMemory() {
				stores = append(stores, v)
				for _, a := range v.Args {
					if a.Block == b && a.Type.IsMemory() {
						storeUse.add(a.ID)
					}
				}
			}
		}

		var seeded map[logosDSEKey]*shadowRanges
		if logosDSEBlockNoUnchainedTrap(b) {
			seeded = logosDSESeedFromSuccs(b, postIdx, entryShadows, maxSuccs, maxKeys)
		}
		if len(stores) == 0 {
			if len(seeded) > 0 && logosDSEBlockTrapFree(b) && !logosDSEBlockHasMemRead(b) &&
				(memPhi == nil || !globalLoadUse.contains(memPhi.ID)) {
				exported := make(map[logosDSEKey]*shadowRanges, len(seeded))
				for k, sr := range seeded {
					if k.kind == logosDSEBaseSSA && k.blockID == b.ID {
						continue
					}
					exported[k] = sr
				}
				if len(exported) > 0 {
					entryShadows[b.ID] = exported
				}
			}
			continue
		}

		var last *Value
		for _, v := range stores {
			if storeUse.contains(v.ID) {
				continue
			}
			if last != nil {
				b.Fatalf("two final stores - simultaneous live stores %s %s", last.LongString(), v.LongString())
			}
			last = v
		}
		if last == nil {
			b.Fatalf("no last store found - cycle?")
		}

		shadowed := seeded
		if shadowed == nil {
			shadowed = make(map[logosDSEKey]*shadowRanges)
		}

		v := last
		var entryMem *Value
	walkloop:
		if globalLoadUse.contains(v.ID) {
			clear(shadowed)
		}
		if v.Op == OpStore || v.Op == OpZero || v.Op == OpMove {
			var sz int64
			switch v.Op {
			case OpStore:
				sz = v.Aux.(*types.Type).Size()
			case OpZero, OpMove:
				sz = v.AuxInt
			}
			if key, off, ok := logosDSEExtractBase(v.Args[0]); ok && sz > 0 {
				si := shadowed[key]
				if si != nil && si.contains(off, off+sz) {
					if v.Op == OpStore || v.Op == OpMove {
						v.SetArgs1(v.Args[2])
					} else {
						v.SetArgs1(v.Args[1])
					}
					v.Aux = nil
					v.AuxInt = 0
					v.Op = OpCopy
				} else {
					if si == nil {
						si = &shadowRanges{}
						shadowed[key] = si
					}
					si.add(off, off+sz)
				}
			}
		}
		if v.Op != OpPhi {
			for _, a := range v.Args {
				if a.Type.IsMemory() {
					if a.Block == b {
						v = a
						goto walkloop
					}
					entryMem = a
					break
				}
			}
		} else {
			entryMem = v
		}

		if len(shadowed) > 0 && logosDSEBlockTrapFree(b) &&
			(entryMem == nil || !globalLoadUse.contains(entryMem.ID)) {
			exported := make(map[logosDSEKey]*shadowRanges, min(len(shadowed), maxKeys))
			for k, sr := range shadowed {
				if len(exported) >= maxKeys {
					break
				}
				if sr == nil || len(sr.ranges) == 0 {
					continue
				}
				if k.kind == logosDSEBaseSSA && k.blockID == b.ID {
					continue
				}
				exported[k] = sr
			}
			if len(exported) > 0 {
				entryShadows[b.ID] = exported
			}
		}
	}
	return true
}
