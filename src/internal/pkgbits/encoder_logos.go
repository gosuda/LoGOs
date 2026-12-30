// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkgbits

import (
	"crypto/sha256"
	"encoding/binary"
	"io"
	"strings"
	"unsafe"
)

// ComputeFingerprint returns the canonical package fingerprint for the
// elements currently encoded in pw without writing to an output stream
// or allocating temporary byte buffers.
func (pw *PkgEncoder) ComputeFingerprint() [8]byte {
	h := sha256.New()
	var u32 [4]byte
	writeUint32 := func(x uint32) {
		binary.LittleEndian.PutUint32(u32[:], x)
		_, err := h.Write(u32[:])
		assert(err == nil)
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
			if len(elem) == 0 {
				continue
			}
			// hash.Hash.Write must not retain or modify the slice.
			_, err := h.Write(unsafe.Slice(unsafe.StringData(elem), len(elem)))
			assert(err == nil)
		}
	}

	var digest [sha256.Size]byte
	h.Sum(digest[:0])
	var fingerprint [8]byte
	copy(fingerprint[:], digest[:])
	return fingerprint
}

// DumpString returns the same bytes as DumpTo for an in-memory package stub.
func (pw *PkgEncoder) DumpString() string {
	// Reserve the version, section ends, optional flags and fingerprint.
	size := 4*(1+numRelocs) + 8
	if pw.version.Has(Flags) {
		size += 4
	}
	for _, elems := range &pw.elems {
		for _, elem := range elems {
			size += 4 + len(elem) // end offset and payload
		}
	}

	var b strings.Builder
	b.Grow(size)
	pw.DumpToWithFingerprint(&b, pw.ComputeFingerprint())
	return b.String()
}

// DumpToWithFingerprint writes the package's encoded data to out0 using
// the provided 8-byte fingerprint trailer rather than hashing trailing
// compiler hint sections added after ComputeFingerprint.
func (pw *PkgEncoder) DumpToWithFingerprint(out0 io.Writer, fingerprint [8]byte) [8]byte {
	var u32 [4]byte
	writeUint32 := func(x uint32) {
		binary.LittleEndian.PutUint32(u32[:], x)
		_, err := out0.Write(u32[:])
		assert(err == nil)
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
