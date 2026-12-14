// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !logosejected

package rt

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

func TestTraceReadWrappedPrefix(t *testing.T) {
	err := errors.New("wrapped")
	var sites [25]Site
	for i := range sites {
		TraceErr(err, &sites[i])
		want := sites[max(0, i-7) : i+1]
		for limit := 0; limit <= 8; limit++ {
			var buf [8]unsafe.Pointer
			if n := logosTraceRead(buf[:limit]); n != len(want) {
				t.Fatalf("depth %d, limit %d: count %d, want %d", i+1, limit, n, len(want))
			}
			for j := range min(limit, len(want)) {
				if buf[j] != unsafe.Pointer(&want[j]) {
					t.Fatalf("depth %d, limit %d: wrong site at index %d", i+1, limit, j)
				}
			}
		}
	}
}

func BenchmarkTraceErrDepth(b *testing.B) {
	for _, depth := range []int{1, 8, 32} {
		sites := make([]Site, depth)
		for i := range sites {
			sites[i] = Site{File: "load.lgo", Line: i + 1}
		}
		for _, mode := range []string{"Record", "Readback"} {
			b.Run(mode+"/"+strconv.Itoa(depth), func(b *testing.B) {
				errs := [2]error{errors.New("first"), errors.New("second")}
				next := 0
				readback := mode == "Readback"
				b.ReportAllocs()
				for b.Loop() {
					err := errs[next]
					next ^= 1
					for i := range sites {
						TraceErr(err, &sites[i])
					}
					if readback {
						ErrorTrace()
					}
				}
				if !slices.Equal(ErrorTrace(), sites[max(0, depth-8):]) {
					b.Fatal("wrong trace order")
				}
			})
		}
	}
}

func BenchmarkFormatTrace(b *testing.B) {
	for _, path := range []struct{ name, file string }{
		{"Short", "load.lgo"},
		{"Long", strings.Repeat("path/to/package/", 10) + "load.lgo"},
	} {
		var sites [8]Site
		for i := range sites {
			sites[i] = Site{File: path.file, Line: 123 + i}
		}
		for _, depth := range []int{1, 8} {
			b.Run(path.name+"/"+strconv.Itoa(depth), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					FormatTrace(sites[:depth])
				}
			})
		}
	}
}
