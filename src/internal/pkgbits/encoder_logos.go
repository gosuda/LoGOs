// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkgbits

import (
	"encoding/binary"
	"io"
)

// ComputeFingerprint returns the canonical package fingerprint for the
// elements currently encoded in pw without writing to an output stream.
func (pw *PkgEncoder) ComputeFingerprint() [8]byte {
	return pw.DumpTo(io.Discard)
}

// DumpToWithFingerprint writes the package's encoded data to out0 using
// the provided 8-byte fingerprint trailer rather than hashing trailing
// compiler hint sections added after ComputeFingerprint.
func (pw *PkgEncoder) DumpToWithFingerprint(out0 io.Writer, fingerprint [8]byte) [8]byte {
	writeUint32 := func(x uint32) {
		assert(binary.Write(out0, binary.LittleEndian, x) == nil)
	}

	writeUint32(uint32(pw.version))

	if pw.version.Has(Flags) {
		var flags uint32
		if pw.SyncMarkers() {
			flags |= flagSyncMarkers
		}
		writeUint32(flags)
	}

	var sum uint32
	for _, elems := range &pw.elems {
		sum += uint32(len(elems))
		writeUint32(sum)
	}

	sum = 0
	for _, elems := range &pw.elems {
		for _, elem := range elems {
			sum += uint32(len(elem))
			writeUint32(sum)
		}
	}

	for _, elems := range &pw.elems {
		for _, elem := range elems {
			_, err := io.WriteString(out0, elem)
			assert(err == nil)
		}
	}

	_, err := out0.Write(fingerprint[:])
	assert(err == nil)

	return fingerprint
}
