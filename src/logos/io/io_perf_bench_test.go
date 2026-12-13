// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package io

import "testing"

func BenchmarkTakeFixed8(b *testing.B) {
	r := NewFixedReader([]byte("12345678"))
	var got []byte
	var err error
	b.ReportAllocs()
	b.SetBytes(8)
	for b.Loop() {
		r.pos = 0
		got, err = Take(r, 8)
		if err != nil {
			b.Fatal(err)
		}
	}
	if string(got) != "12345678" || r.Buffered() != 0 {
		b.Fatalf("took %q with %d bytes left", got, r.Buffered())
	}
}
