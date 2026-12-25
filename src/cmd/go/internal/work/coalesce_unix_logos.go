// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package work

import (
	"errors"
	"os"
	"syscall"
)

func openArchiveClaim(name string) (*os.File, error) {
	return os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o666)
}

func statArchiveClaim(name string) (os.FileInfo, error) {
	return os.Stat(name)
}

func removeArchiveClaim(name string) error {
	return os.Remove(name)
}

func tryLockArchive(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
		return false, nil
	}
	return false, err
}

func unlockArchive(f *os.File) {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

func isArchiveClaimTransient(_ error) bool {
	return false
}

func isArchiveClaimGone(err error) bool {
	return errors.Is(err, os.ErrNotExist)
}
