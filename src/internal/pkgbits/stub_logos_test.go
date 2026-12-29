// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkgbits

import (
	"internal/testenv"
	"strings"
	"testing"
)

func TestDumpString(t *testing.T) {
	for v := Version(0); v < numVersions; v++ {
		for _, frames := range []int{-1, 0, 2} {
			pw := NewPkgEncoder(v, frames)
			pw.StringIdx("")
			pw.StringIdx(strings.Repeat("x", 257))
			w := pw.NewEncoderRaw(SectionBody)
			w.String("body")
			w.Flush()
			var want strings.Builder
			pw.DumpTo(&want)
			got := pw.DumpString()
			if got != want.String() {
				t.Errorf("version %d, frames %d: DumpString differs from DumpTo", v, frames)
			}
		}
	}
}

func TestDumpStringAllocs(t *testing.T) {
	testenv.SkipIfOptimizationOff(t)
	pw := makeBenchPkgEncoder()
	// The hash implementation can vary across toolchains.
	hashAllocs := testing.AllocsPerRun(10, func() { pw.ComputeFingerprint() })
	var data string
	n := testing.AllocsPerRun(10, func() { data = pw.DumpString() })
	// Allow the builder, its backing array, the offset buffer and the trailer.
	if n-hashAllocs > 4 {
		t.Errorf("encoding %d bytes allocated %v times beyond hashing, want at most 4", len(data), n-hashAllocs)
	}
}

func BenchmarkDumpString(b *testing.B) {
	pw := makeBenchPkgEncoder()
	b.ReportAllocs()
	for b.Loop() {
		pw.DumpString()
	}
}
