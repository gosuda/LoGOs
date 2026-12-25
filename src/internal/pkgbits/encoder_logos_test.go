// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkgbits

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func makeBenchPkgEncoder() PkgEncoder {
	pw := NewPkgEncoder(V2, -1)
	for i := range 200 {
		s := strings.Repeat("symbol_name_payload_", 4) + string(rune('a'+(i%26)))
		pw.StringIdx(s)
	}
	for k := SectionKind(1); k < numRelocs; k++ {
		for range 120 {
			e := pw.NewEncoderRaw(k)
			e.Data.WriteString(strings.Repeat("0123456789abcdef", 16))
			e.Flush()
		}
	}
	return pw
}

func TestComputeFingerprintMatchesDumpTo(t *testing.T) {
	pw := makeBenchPkgEncoder()
	var dumpBuf bytes.Buffer
	want := pw.DumpTo(&dumpBuf)

	got := pw.ComputeFingerprint()
	if got != want {
		t.Fatalf("ComputeFingerprint() = %x, want %x", got, want)
	}

	var withFPBuf bytes.Buffer
	gotFP := pw.DumpToWithFingerprint(&withFPBuf, got)
	if gotFP != want {
		t.Fatalf("DumpToWithFingerprint() fp = %x, want %x", gotFP, want)
	}
	if !bytes.Equal(withFPBuf.Bytes(), dumpBuf.Bytes()) {
		t.Fatalf("DumpToWithFingerprint() output mismatch: got %d bytes, want %d bytes", withFPBuf.Len(), dumpBuf.Len())
	}
}

func BenchmarkComputeFingerprint(b *testing.B) {
	pw := makeBenchPkgEncoder()
	b.ReportAllocs()
	b.ResetTimer()
	var sink [8]byte
	for b.Loop() {
		sink = pw.ComputeFingerprint()
	}
	_ = sink
}

func BenchmarkDumpToWithFingerprint(b *testing.B) {
	pw := makeBenchPkgEncoder()
	fp := pw.ComputeFingerprint()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = pw.DumpToWithFingerprint(io.Discard, fp)
	}
}
