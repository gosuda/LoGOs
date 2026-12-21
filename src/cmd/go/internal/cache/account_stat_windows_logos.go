// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package cache

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func measureFile(dir *os.Root, info fs.FileInfo) (fileID, fileMeasurement, error) {
	f, err := dir.Open(info.Name())
	if err != nil {
		return fileID{}, fileMeasurement{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return fileID{}, fileMeasurement{}, err
	}
	if !os.SameFile(info, opened) {
		return fileID{}, fileMeasurement{}, errors.New("cache file replaced during scan")
	}
	raw, err := f.SyscallConn()
	if err != nil {
		return fileID{}, fileMeasurement{}, err
	}
	var st syscall.ByHandleFileInformation
	var statErr error
	if err := raw.Control(func(fd uintptr) {
		statErr = syscall.GetFileInformationByHandle(syscall.Handle(fd), &st)
	}); err != nil {
		return fileID{}, fileMeasurement{}, err
	}
	if statErr != nil {
		return fileID{}, fileMeasurement{}, statErr
	}
	size := int64(st.FileSizeHigh)<<32 | int64(st.FileSizeLow)
	if st.NumberOfLinks == 0 || st.FileAttributes&(syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_REPARSE_POINT) != 0 ||
		size != info.Size() || st.LastWriteTime.Nanoseconds() != info.ModTime().UnixNano() {
		return fileID{}, fileMeasurement{}, errors.New("cache file changed during scan")
	}
	id := fileID{uint64(st.VolumeSerialNumber), uint64(st.FileIndexHigh)<<32 | uint64(st.FileIndexLow)}
	return id, fileMeasurement{
		links:     uint64(st.NumberOfLinks),
		logical:   size,
		allocated: size,
		modified:  info.ModTime(),
		estimated: true,
	}, nil
}
