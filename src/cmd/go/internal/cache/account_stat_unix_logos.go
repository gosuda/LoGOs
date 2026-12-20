// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix

package cache

import (
	"io/fs"
	"syscall"
)

func fileStatMeta(info fs.FileInfo) (fileIdentity, int64, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return fileIdentity{}, info.Size(), false
	}
	id := fileIdentity{
		dev:   uint64(st.Dev),
		ino:   uint64(st.Ino),
		valid: true,
	}
	// st.Blocks is always in 512-byte units on Unix systems.
	return id, int64(st.Blocks) * 512, true
}
