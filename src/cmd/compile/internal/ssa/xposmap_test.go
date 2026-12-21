// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"cmd/compile/internal/types"
	"cmd/internal/src"
	"fmt"
	"maps"
	"testing"
)

func TestXposmapClear(t *testing.T) {
	var tab src.PosTable
	a := src.NewFileBase("a.go", "/generated/a.go")
	b := src.NewFileBase("b.go", "/generated/b.go")
	first := tab.XPos(src.MakePos(a, 10001, 9))
	alias := first.AtColumn1().WithIsStmt()
	last := tab.XPos(src.MakePos(a, 10031, 3))
	other := tab.XPos(src.MakePos(b, 10001, 9))
	m := newXposmap(map[int]lineRange{
		int(first.FileIndex()): {10001, 10031},
		int(other.FileIndex()): {10001, 10001},
	})

	type key struct {
		file int32
		line uint
	}
	ref := make(map[key]int32)
	written := make(map[int32]bool)
	for step, op := range []struct {
		name string
		p    src.XPos
		v    int32
	}{
		{name: "clear"},
		{name: "clear"},
		{"set", first, 1},
		{"set", alias, 2},
		{"set", other, 3},
		{"set", last, 4},
		{"remove", alias, 0},
		{"remove", last, 0},
		{"set", first, -1},
		{name: "clear"},
		{"add", other, 0},
		{"add", first, 0},
		{"remove", other, 0},
		{"add", other, 0},
		{name: "clear"},
		{"set", last, 5},
		{name: "clear"},
	} {
		k := key{op.p.FileIndex(), op.p.Line()}
		switch op.name {
		case "clear":
			m.clear()
			clear(ref)
			clear(written)
			if m.lastIndex != -1 || m.lastMap != nil {
				t.Fatalf("step %d: clear retained cached file %d, map %p", step, m.lastIndex, m.lastMap)
			}
		case "set":
			m.set(op.p, op.v)
			ref[k] = op.v
			written[k.file] = true
		case "add":
			m.add(op.p)
			ref[k] = 0
			written[k.file] = true
		case "remove":
			m.remove(op.p)
			delete(ref, k)
		}
		if len(m.dirty) != len(written) {
			t.Fatalf("step %d (%s): scheduled %d resets for %d written files", step, op.name, len(m.dirty), len(written))
		}
		got := make(map[key]int32)
		m.foreachEntry(func(file int32, line uint, v int32) {
			got[key{file, line}] = v
		})
		if !maps.Equal(got, ref) {
			t.Fatalf("step %d (%s): entries %v, want %v", step, op.name, got, ref)
		}
		for _, p := range []src.XPos{first, alias, last, other} {
			k := key{p.FileIndex(), p.Line()}
			want, present := ref[k]
			v, ok := m.get(p)
			contains := m.contains(p)
			if v != want || ok != present || contains != present {
				t.Fatalf("step %d (%s): get(%v) = (%d, %t), contains = %t, want (%d, %t)", step, op.name, k, v, ok, contains, want, present)
			}
		}
	}
}

func xposmapPositions(n int) []src.XPos {
	var tab src.PosTable
	positions := make([]src.XPos, n)
	for i := range positions {
		name := fmt.Sprintf("file%d.go", i)
		base := src.NewFileBase(name, "/generated/"+name)
		positions[i] = tab.XPos(src.MakePos(base, 42, 7))
	}
	return positions
}

func TestXposmapSparseNilcheckBlocks(t *testing.T) {
	const n = 256
	c := testConfig(t)
	blocks := []bloc{Bloc("entry",
		Valu("mem", OpInitMem, types.TypeMem, 0, nil),
		Valu("sb", OpSB, c.config.Types.Uintptr, 0, nil),
		Goto(blockn(0)))}
	positions := xposmapPositions(n)
	for i := range positions {
		blocks = append(blocks, Bloc(blockn(i),
			Valu(ptrn(i), OpAddr, c.config.Types.BytePtr, 0, nil, "sb"),
			Valu(booln(i), OpIsNonNil, c.config.Types.Bool, 0, nil, ptrn(i)),
			If(booln(i), blockn(i+1), "exit")))
	}
	blocks = append(blocks, Bloc(blockn(n), Goto("exit")), Bloc("exit", Exit("mem")))
	fn := c.Fun("entry", blocks...)
	for i, p := range positions {
		fn.blocks[blockn(i)].Pos = p
		fn.values[ptrn(i)].Pos = p
		fn.values[booln(i)].Pos = p
	}
	numberLines(fn.f)
	m := fn.f.cachedLineStarts
	resets := 0
	for i, p := range positions {
		m.add(p)
		m.add(p.AtColumn1())
		m.remove(p)
		m.add(p.WithIsStmt())
		resets += len(m.dirty)
		m.clear()
		m.add(p)
		resets += len(m.dirty)
		m.clear()
		if m.contains(p) {
			t.Fatalf("block %d: line survived clear", i)
		}
	}
	if resets != 2*n {
		t.Fatalf("scheduled %d submap resets for %d blocks, want one per nonempty clear (two per block)", resets, n)
	}

	nilcheckelim(fn.f)
	for i, p := range positions {
		v := fn.values[booln(i)]
		if v.Op != OpConstBool || v.AuxInt != 1 || v.Pos != p.WithNotStmt() || fn.blocks[blockn(i)].Pos != p.WithIsStmt() {
			t.Fatalf("block %d: got %s [%d] at %v, block at %v; want true with statement moved to %v", i, v.Op, v.AuxInt, v.Pos, fn.blocks[blockn(i)].Pos, p)
		}
	}
}

func BenchmarkXposmapClear(b *testing.B) {
	for _, files := range []int{1, 1024} {
		b.Run(fmt.Sprintf("files=%d", files), func(b *testing.B) {
			positions := xposmapPositions(files)
			ranges := make(map[int]lineRange, files)
			for _, p := range positions {
				ranges[int(p.FileIndex())] = lineRange{42, 42}
			}
			m := newXposmap(ranges)
			touched := positions[:min(files, 4)]
			b.ReportAllocs()
			for b.Loop() {
				for _, p := range touched {
					m.add(p)
					m.remove(p)
					m.add(p)
				}
				m.clear()
			}
		})
	}
}
