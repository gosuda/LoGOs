// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.logosarena

package runtime_test

import (
	"bytes"
	"runtime"
	"runtime/debug"
	"testing"
	"unsafe"
)

func BenchmarkLogosRegionGrowNoscan8K(b *testing.B) {
	const n = 8 << 10
	src := bytes.Repeat([]byte{0xa5}, n)
	h, gen := runtime.LogosRegionOpen()
	regionFillPattern(runtime.LogosRegionAllocNoscan(h, gen, 2*n, 8), 2*n, 0xff)
	var p unsafe.Pointer
	var capacity int
	b.SetBytes(n)
	b.ReportAllocs()
	for b.Loop() {
		runtime.LogosRegionClose(h, gen)
		h, gen = runtime.LogosRegionOpen()
		p, capacity = runtime.LogosRegionGrowSlice(h, gen, unsafe.Pointer(&src[0]), n+1, n, 1, byte(0))
	}
	defer runtime.LogosRegionClose(h, gen)
	if !runtime.LogosArenaInChunk(p) || capacity <= n+1 {
		b.Fatal("expected a region allocation with spare capacity")
	}
	got := unsafe.Slice((*byte)(p), capacity)
	if !bytes.Equal(got[:n], src) {
		b.Fatal("growth changed the prefix")
	}
	for i, v := range got[n+1:] {
		if v != 0 {
			b.Fatalf("spare byte %d = %d, want zero", i, v)
		}
	}
}

func BenchmarkLogosArenaScanPointerArray(b *testing.B) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	runtime.GC()
	mark := runtime.LogosArenaSave()
	defer runtime.LogosArenaRestore(mark)
	const words = 512
	const size = words * unsafe.Sizeof(unsafe.Pointer(nil))
	p := runtime.LogosArenaAllocScan(unsafe.Pointer(nil), size)
	external := runtime.LogosArenaAlloc(byte(0), 64)
	if !runtime.LogosArenaInChunk(p) || !runtime.LogosArenaInChunk(external) {
		b.Fatal("scan fixture fell back to the heap")
	}
	ptrs := unsafe.Slice((*unsafe.Pointer)(p), words)
	for i := 0; i < words; i += 4 {
		ptrs[i] = unsafe.Pointer(&ptrs[i])
		ptrs[i+1] = external
	}
	var extent int64
	b.SetBytes(int64(size))
	b.ReportAllocs()
	for b.Loop() {
		extent = runtime.LogosArenaScanTypedBlock(unsafe.Pointer(nil), p, size-1)
	}
	if extent != int64(size) {
		b.Fatalf("scan extent = %d, want %d", extent, size)
	}
}

func BenchmarkLogosArenaRestoreNoscan64(b *testing.B) {
	mark := runtime.LogosArenaSave()
	defer runtime.LogosArenaRestore(mark)
	if !runtime.LogosArenaInChunk(runtime.LogosArenaAlloc(byte(0), 64)) {
		b.Fatal("noscan allocation fell back to the heap")
	}
	before := runtime.LogosArenaStat()
	b.ReportAllocs()
	for b.Loop() {
		m := runtime.LogosArenaSave()
		runtime.LogosArenaAlloc(byte(0), 64)
		runtime.LogosArenaRestore(m)
	}
	if got := runtime.LogosArenaStat(); got != before {
		b.Fatalf("arena after restore = %+v, want %+v", got, before)
	}
}
