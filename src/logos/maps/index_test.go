// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package maps

import (
	"math"
	"testing"
)

func TestDeleteBoundsIndexWithNaNKeys(t *testing.T) {
	type key struct{ x float64 }
	var m Ordered[key, int]
	for i := range 8 {
		m.Set(key{float64(i)}, i)
	}
	for i := range 8 {
		m.Set(key{math.NaN()}, i)
	}
	last := key{42}
	m.Set(last, 42)
	for i := range 8 {
		m.Delete(key{float64(i)})
		if len(m.index) > m.Len() {
			t.Fatalf("%d index entries for %d live entries", len(m.index), m.Len())
		}
		if pos, ok := m.Index(last); !ok || pos != 15-i {
			t.Fatalf("last position = %d, %t; want %d, true", pos, ok, 15-i)
		}
	}
}
