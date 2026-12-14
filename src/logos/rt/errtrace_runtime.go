// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !logosejected

package rt

import (
	"strconv"
	"strings"
	"unsafe"
)

//go:linkname logosTraceRecord runtime.logosTraceRecord
func logosTraceRecord(site unsafe.Pointer, errTyp unsafe.Pointer, errData uintptr)

//go:linkname logosTraceRead runtime.logosTraceRead
//go:noescape
func logosTraceRead(buf []unsafe.Pointer) int

type errorWords struct {
	typ  unsafe.Pointer
	data uintptr
}

// TraceErr records s in the calling goroutine's error trace for err. A
// different error value resets the trace; the trace keeps the last 8
// sites in propagation order. It allocates nothing.
func TraceErr(err error, s *Site) {
	w := (*errorWords)(unsafe.Pointer(&err))
	logosTraceRecord(unsafe.Pointer(s), w.typ, w.data)
}

// ErrorTrace returns the calling goroutine's recorded sites in
// propagation order, at most the last 8.
func ErrorTrace() []Site {
	var buf [8]unsafe.Pointer
	n := logosTraceRead(buf[:])
	out := make([]Site, n)
	for i := range out {
		out[i] = *(*Site)(buf[i])
	}
	return out
}

// FormatTrace renders trace as one File:Line per site in propagation
// order, joined by newline. An empty trace renders as empty string.
func FormatTrace(trace []Site) string {
	if len(trace) == 0 {
		return ""
	}
	const shortFile = 32
	if len(trace) == 1 && len(trace[0].File) <= shortFile {
		var buf [shortFile + 1 + 20]byte
		n := copy(buf[:], trace[0].File)
		buf[n] = ':'
		return string(strconv.AppendInt(buf[:n+1], int64(trace[0].Line), 10))
	}
	if capacity := len(trace) * 32; capacity < 0 {
		_ = make([]byte, 0, capacity)
	}
	size := len(trace)*6 - 1
	for i := range trace {
		size += len(trace[i].File)
	}
	var buf strings.Builder
	buf.Grow(size)
	scratch := [22]byte{':'}
	for i, s := range trace {
		buf.WriteString(s.File)
		line := strconv.AppendInt(scratch[:1], int64(s.Line), 10)
		if i+1 < len(trace) {
			line = append(line, '\n')
		}
		buf.Write(line)
	}
	return buf.String()
}
