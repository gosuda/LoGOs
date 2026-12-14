// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package maps

import "testing"

func BenchmarkKeys(b *testing.B) {
	var m Ordered[int, [1024]byte]
	for i := range 256 {
		m.Set(i, [1024]byte{byte(i)})
	}
	b.ReportAllocs()
	for b.Loop() {
		sum := 0
		for k := range m.Keys() {
			sum += k
		}
		if sum != 255*256/2 {
			b.Fatalf("sum of keys = %d", sum)
		}
	}
}
