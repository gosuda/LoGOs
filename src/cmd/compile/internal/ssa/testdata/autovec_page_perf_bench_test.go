// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package autovecbench

import (
	"fmt"
	"testing"
)

//go:noinline
func pageBoundThree(dst, a, b []byte) {
	if len(dst) > len(a) || len(dst) > len(b) {
		return
	}
	for i := range dst {
		dst[i] = a[i] + b[i]
	}
}

//go:noinline
func pageBoundSix(dst, a, b, c, d, e []byte) {
	if len(dst) > len(a) || len(dst) > len(b) || len(dst) > len(c) || len(dst) > len(d) || len(dst) > len(e) {
		return
	}
	for i := range dst {
		dst[i] = a[i] + b[i] + c[i] + d[i] + e[i]
	}
}

func BenchmarkPageBound(b *testing.B) {
	for _, streams := range []int{3, 6} {
		for _, n := range []int{64, 16 << 10} {
			b.Run(fmt.Sprintf("streams=%d/bytes=%d", streams, n), func(b *testing.B) {
				buf := make([]byte, streams*(n+4096))
				var x [6][]byte
				for i := range streams {
					start := i*(n+4096) + i*(4096/streams|1) + 1
					x[i] = buf[start : start+n]
					for j := range x[i] {
						x[i][j] = byte(19*i + j)
					}
				}
				b.SetBytes(int64(n * streams))
				b.ReportAllocs()
				if streams == 3 {
					for b.Loop() {
						pageBoundThree(x[0], x[1], x[2])
					}
				} else {
					for b.Loop() {
						pageBoundSix(x[0], x[1], x[2], x[3], x[4], x[5])
					}
				}
				for j, got := range x[0] {
					var want byte
					for _, src := range x[1:streams] {
						want += src[j]
					}
					if got != want {
						b.Fatalf("byte %d = %d, want %d", j, got, want)
					}
				}
			})
		}
	}
}
