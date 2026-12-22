// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !linux && !android && !darwin && !ios && !freebsd && !netbsd && !openbsd && !dragonfly && !solaris && !illumos && !aix

package eject

func isEjectMountPoint(path string) bool {
	return false
}
