// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package arena_test

import (
	"logos/arena"
	"testing"
)

func BenchmarkFixedAppendAliased4K(b *testing.B) {
	const n = 4 << 10
	buf := make([]byte, n+1)
	prefix := []byte{1}
	var got []byte
	b.SetBytes(n)
	b.ReportAllocs()
	for b.Loop() {
		buf[0], buf[n-1] = 7, 8
		r := arena.OpenFixed(buf)
		got = arena.Append(r, prefix, buf[:n]...)
	}
	if len(got) != n+1 || &got[0] != &buf[0] || got[0] != 1 || got[1] != 7 || got[n] != 8 {
		b.Fatal("aliased append did not preserve the prefix and overlapping source in the fixed buffer")
	}
}
