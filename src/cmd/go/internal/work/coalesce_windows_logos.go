// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package work

import (
	"errors"
	"internal/syscall/windows"
	"os"
	"path/filepath"
	"syscall"
)

const (
	archiveLockReserved = 0
	archiveLockAllBytes = ^uint32(0)
)

func openArchiveClaim(name string) (*os.File, error) {
	r, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return r.OpenFile(filepath.Base(name), os.O_CREATE|os.O_RDWR, 0o666)
}

func statArchiveClaim(name string) (os.FileInfo, error) {
	r, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return r.Stat(filepath.Base(name))
}

func removeArchiveClaim(name string) error {
	r, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	return r.Remove(filepath.Base(name))
}

func tryLockArchive(f *os.File) (bool, error) {
	var ol syscall.Overlapped
	err := windows.LockFileEx(
		syscall.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		archiveLockReserved,
		archiveLockAllBytes,
		archiveLockAllBytes,
		&ol,
	)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return false, err
}

func unlockArchive(f *os.File) {
	var ol syscall.Overlapped
	_ = windows.UnlockFileEx(
		syscall.Handle(f.Fd()),
		archiveLockReserved,
		archiveLockAllBytes,
		archiveLockAllBytes,
		&ol,
	)
}

func isArchiveClaimTransient(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}

func isArchiveClaimGone(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}
