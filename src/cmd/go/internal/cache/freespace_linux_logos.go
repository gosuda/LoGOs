// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package cache

import (
	"math"
	"syscall"
)

// diskAvailableBytes reports the number of bytes available to an unprivileged
// caller on the filesystem containing dir. It returns (0, false) if the free
// space cannot be queried; callers must treat ok == false as unknown rather
// than zero.
func diskAvailableBytes(dir string) (uint64, bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, false
	}
	if int64(stat.Bsize) <= 0 {
		return 0, false
	}
	bsize := uint64(stat.Bsize)
	bavail := stat.Bavail
	if bavail > math.MaxUint64/bsize {
		return math.MaxUint64, true
	}
	return bavail * bsize, true
}

func diskCapacityBytes(dir string) (uint64, bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, false
	}
	if int64(stat.Bsize) <= 0 {
		return 0, false
	}
	bsize := uint64(stat.Bsize)
	if stat.Blocks > math.MaxUint64/bsize {
		return math.MaxUint64, true
	}
	return stat.Blocks * bsize, true
}
