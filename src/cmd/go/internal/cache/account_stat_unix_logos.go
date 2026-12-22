// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix || js

package cache

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func measureFile(_ *os.Root, info fs.FileInfo) (fileID, fileMeasurement, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink == 0 {
		return fileID{}, fileMeasurement{}, errors.New("missing cache file identity")
	}
	id := fileID{uint64(st.Dev), uint64(st.Ino)}
	m := fileMeasurement{
		links:     uint64(st.Nlink),
		logical:   info.Size(),
		allocated: int64(st.Blocks) * 512,
		modified:  info.ModTime(),
	}
	if int64(st.Blocks) < 0 {
		m.allocated = m.logical
		m.estimated = true
	}
	return id, m, nil
}
