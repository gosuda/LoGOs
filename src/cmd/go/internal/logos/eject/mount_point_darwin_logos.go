// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || ios || freebsd || netbsd || openbsd || dragonfly || solaris || illumos || aix

package eject

import "path/filepath"

func isEjectMountPoint(path string) bool {
	if filepath.Dir(path) == path {
		return true
	}
	return deviceMountPoint(path)
}
