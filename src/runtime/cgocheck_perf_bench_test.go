// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime_test

import (
	"runtime"
	"testing"
	"unsafe"
)

func BenchmarkCgoOptSpanLookup(b *testing.B) {
	value := new([64]byte)
	p := unsafe.Pointer(value)
	b.ReportAllocs()
	for b.Loop() {
		runtime.CgoCheckPointer(p, nil)
	}
	runtime.KeepAlive(value)
}
