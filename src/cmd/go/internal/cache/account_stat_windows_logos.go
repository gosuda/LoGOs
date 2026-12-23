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
	"unsafe"

	"internal/syscall/windows"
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
	var reparseTag uint32
	var statErr error
	if err := raw.Control(func(fd uintptr) {
		statErr = syscall.GetFileInformationByHandle(syscall.Handle(fd), &st)
		if statErr != nil {
			return
		}
		if st.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			var ti windows.FILE_ATTRIBUTE_TAG_INFO
			statErr = windows.GetFileInformationByHandleEx(syscall.Handle(fd), windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&ti)), uint32(unsafe.Sizeof(ti)))
			if statErr == nil {
				reparseTag = ti.ReparseTag
			}
		}
	}); err != nil {
		return fileID{}, fileMeasurement{}, err
	}
	if statErr != nil {
		return fileID{}, fileMeasurement{}, statErr
	}
	size := int64(st.FileSizeHigh)<<32 | int64(st.FileSizeLow)
	if st.NumberOfLinks == 0 || !acceptableFileAttributes(st.FileAttributes, reparseTag) ||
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

func acceptableFileAttributes(attrs, reparseTag uint32) bool {
	if attrs&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return false
	}
	if attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return true
	}
	return reparseTag == windows.IO_REPARSE_TAG_DEDUP
}
