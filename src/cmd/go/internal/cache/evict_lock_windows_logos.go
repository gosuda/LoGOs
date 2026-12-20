// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package cache

import (
	"errors"
	"internal/syscall/windows"
	"os"
	"syscall"
)

func tryLockFileExclusive(f *os.File) (bool, error) {
	const allBytes = ^uint32(0)
	ol := new(syscall.Overlapped)
	err := windows.LockFileEx(
		syscall.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		allBytes,
		allBytes,
		ol,
	)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return false, err
}
func lockFileShared(f *os.File) error {
	const allBytes = ^uint32(0)
	ol := new(syscall.Overlapped)
	return windows.LockFileEx(
		syscall.Handle(f.Fd()),
		0,
		0,
		allBytes,
		allBytes,
		ol,
	)
}

func unlockFile(f *os.File) error {
	const allBytes = ^uint32(0)
	ol := new(syscall.Overlapped)
	return windows.UnlockFileEx(syscall.Handle(f.Fd()), 0, allBytes, allBytes, ol)
}
