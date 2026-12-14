// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime

import "unsafe"

//go:linkname logosTraceRecord
func logosTraceRecord(site unsafe.Pointer, errTyp unsafe.Pointer, errData uintptr) {
	gp := getg()
	const slots = uint8(len(gp.logosErrSite))
	n := gp.logosErrLen
	if errTyp != gp.logosErrLastTyp || errData != gp.logosErrLast {
		if n > 1 {
			clear(gp.logosErrSite[1:])
		}
		n = 0
		gp.logosErrLastTyp = errTyp
		gp.logosErrLast = errData
	}
	gp.logosErrSite[n&(slots-1)] = site
	n++
	if n == 2*slots {
		n = slots
	}
	gp.logosErrLen = n
}

//go:linkname logosTraceRead
func logosTraceRead(buf []unsafe.Pointer) int {
	gp := getg()
	n := int(gp.logosErrLen)
	if n <= len(gp.logosErrSite) {
		copy(buf, gp.logosErrSite[:n])
		return n
	}
	oldest := n - len(gp.logosErrSite)
	copied := copy(buf, gp.logosErrSite[oldest:])
	copy(buf[copied:], gp.logosErrSite[:oldest])
	return len(gp.logosErrSite)
}

func logosClearErrTrace(gp *g) {
	if gp.logosErrLen == 0 {
		return
	}
	gp.logosErrSite = [8]unsafe.Pointer{}
	gp.logosErrLen = 0
	gp.logosErrLastTyp = nil
	gp.logosErrLast = 0
}
