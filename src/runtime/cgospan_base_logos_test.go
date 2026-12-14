// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime_test

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestLogosCgoSpanPointerFreeBase(t *testing.T) {
	for _, size := range []int{64, 1024, 64 << 10} {
		buf := make([]byte, size)
		var pin runtime.Pinner
		pin.Pin(&buf[0])
		for _, offset := range []int{0, size - 1} {
			base, _ := runtime.CgoCheckUnknownPointer(unsafe.Pointer(&buf[offset]), 0)
			if want := uintptr(unsafe.Pointer(&buf[0])); base != want {
				t.Errorf("size %d offset %d: base %#x, want %#x", size, offset, base, want)
			}
		}
		pin.Unpin()
	}
}
