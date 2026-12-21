// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.simd && linux && amd64

package archsimd_test

import (
	"simd/archsimd"
	"testing"
)

func checkSlicePart[T ~uint8 | ~uint16 | ~int8 | ~int16, V interface {
	GetElem(uint8) T
}](t *testing.T, lanes int, load func([]T) (V, int)) {
	t.Helper()
	for n := 0; n <= lanes; n++ {
		s, release := pageEndSlice[T](t, n)
		for i := range s {
			s[i] = T(i + 1)
		}
		v, got := load(s)
		if got != n {
			t.Fatalf("n=%d: count %d, want %d", n, got, n)
		}
		for i := range lanes {
			want := T(0)
			if i < n {
				want = T(i + 1)
			}
			if v.GetElem(uint8(i)) != want {
				t.Errorf("n=%d: lane %d is %v, want %v", n, i, v.GetElem(uint8(i)), want)
			}
		}
		release()
	}
}

func TestLoadIntPartPageEnd(t *testing.T) {
	t.Run("Uint8x16", func(t *testing.T) {
		checkSlicePart(t, 16, archsimd.LoadUint8x16Part)
	})
	t.Run("Uint16x8", func(t *testing.T) {
		checkSlicePart(t, 8, archsimd.LoadUint16x8Part)
	})
	t.Run("Int8x16", func(t *testing.T) {
		checkSlicePart(t, 16, archsimd.LoadInt8x16Part)
	})
	t.Run("Int16x8", func(t *testing.T) {
		checkSlicePart(t, 8, archsimd.LoadInt16x8Part)
	})
}
