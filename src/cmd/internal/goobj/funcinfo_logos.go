// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goobj

import "encoding/binary"

const (
	logosFuncInfoNumFileOff      = 16
	logosFuncInfoInlTreeNodeSize = 6 * 4
)

// Bytes returns a new symbol payload with the file and inline tables.
func (a *FuncInfo) Bytes() []byte {
	// Each table starts with a uint32 count.
	b := make([]byte, 0, logosFuncInfoNumFileOff+8+4*len(a.File)+logosFuncInfoInlTreeNodeSize*len(a.InlTree))
	put := func(x uint32) {
		b = binary.LittleEndian.AppendUint32(b, x)
	}
	put(a.Args)
	put(a.Locals)
	b = append(b, byte(a.FuncID), byte(a.FuncFlag), 0, 0) // pad to uint32 boundary
	put(uint32(a.StartLine))

	put(uint32(len(a.File)))
	for _, f := range a.File {
		put(uint32(f))
	}
	put(uint32(len(a.InlTree)))
	for i := range a.InlTree {
		inl := &a.InlTree[i]
		put(uint32(inl.Parent))
		put(uint32(inl.File))
		put(uint32(inl.Line))
		put(inl.Func.PkgIdx)
		put(inl.Func.SymIdx)
		put(uint32(inl.ParentPC))
	}
	return b
}
