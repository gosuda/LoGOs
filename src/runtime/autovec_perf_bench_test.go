// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime_test

import (
	"strconv"
	"testing"
)

//go:noinline
func benchFixedPoint(dst, src []int16) {
	if len(dst) > len(src) {
		return
	}
	for i := range dst {
		v := src[i]
		dst[i] = ((v*3 + 7) >> 4) + ^v - v
	}
}

//go:noinline
func benchStartVariable(dst, src []uint32, start int) {
	if start < 0 || start > len(dst) || len(dst) > len(src) {
		return
	}
	for i := start; i < len(dst); i++ {
		dst[i] = src[i] + 37
	}
}

func BenchmarkAutovecShort(b *testing.B) {
	const start = 14
	for n := range 18 {
		name := "/n=" + strconv.Itoa(n)
		b.Run("FixedPoint"+name, func(b *testing.B) {
			var src, dst, want [18]int16
			for i := range src {
				src[i] = int16(i*40503 + 12345)
				if i < n {
					v := src[i]
					want[i] = ((v*3 + 7) >> 4) + ^v - v
				}
			}
			out, in := dst[:n], src[:n]
			b.ReportAllocs()
			for b.Loop() {
				benchFixedPoint(out, in)
			}
			if dst != want {
				b.Fatalf("got %v, want %v", dst, want)
			}
		})
		b.Run("StartVariable"+name, func(b *testing.B) {
			var src, dst, want [start + 18]uint32
			for i := range src {
				src[i] = uint32(i)*0x9e3779b9 + 0x80000001
				if start <= i && i < start+n {
					want[i] = src[i] + 37
				}
			}
			out, in := dst[:start+n], src[:start+n]
			b.ReportAllocs()
			for b.Loop() {
				benchStartVariable(out, in, start)
			}
			if dst != want {
				b.Fatalf("got %v, want %v", dst, want)
			}
		})
	}
}
