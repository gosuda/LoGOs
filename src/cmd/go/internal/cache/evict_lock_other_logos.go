// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows)

package cache

import (
	"errors"
	"os"
)

func tryLockFileExclusive(*os.File) (bool, error) {
	return false, errors.ErrUnsupported
}
func lockFileShared(*os.File) error {
	return errors.ErrUnsupported
}

func unlockFile(*os.File) error {
	return errors.ErrUnsupported
}
