// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux || android || darwin || ios || freebsd || netbsd || openbsd || dragonfly || solaris || illumos || aix

package eject

import (
	"os"
	"path/filepath"
	"syscall"
)

func deviceMountPoint(path string) bool {
	parent := filepath.Dir(path)
	if parent == path {
		return true
	}
	st, err := os.Stat(path)
	if err != nil {
		return false
	}
	pst, err := os.Stat(parent)
	if err != nil {
		return false
	}
	sst, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	pstt, ok := pst.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return sst.Dev != pstt.Dev
}
