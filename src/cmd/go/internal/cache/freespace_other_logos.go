// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !linux

package cache

// diskAvailableBytes reports (0, false) on non-Linux platforms because the
// free-space guard is currently implemented for local Linux disk caches.
// Callers must treat ok == false as unknown rather than zero.
func diskAvailableBytes(dir string) (uint64, bool) {
	return 0, false
}

func diskCapacityBytes(dir string) (uint64, bool) {
	return 0, false
}
