// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package cache

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"internal/syscall/windows"
)

const unknownReparseTag = 0xdeadbeef

func TestAcceptableFileAttributes(t *testing.T) {
	const reparse = syscall.FILE_ATTRIBUTE_REPARSE_POINT
	tests := []struct {
		name       string
		attrs      uint32
		reparseTag uint32
		want       bool
	}{
		{"ordinary file", syscall.FILE_ATTRIBUTE_NORMAL, 0, true},
		{"non-reparse file ignores tag", syscall.FILE_ATTRIBUTE_NORMAL, unknownReparseTag, true},
		{"dedup reparse file", syscall.FILE_ATTRIBUTE_NORMAL | reparse, windows.IO_REPARSE_TAG_DEDUP, true},
		{"symlink", syscall.FILE_ATTRIBUTE_NORMAL | reparse, syscall.IO_REPARSE_TAG_SYMLINK, false},
		{"mount point", syscall.FILE_ATTRIBUTE_NORMAL | reparse, windows.IO_REPARSE_TAG_MOUNT_POINT, false},
		{"AF_UNIX socket", syscall.FILE_ATTRIBUTE_NORMAL | reparse, windows.IO_REPARSE_TAG_AF_UNIX, false},
		{"unknown tag", syscall.FILE_ATTRIBUTE_NORMAL | reparse, unknownReparseTag, false},
		{"reparse without tag", syscall.FILE_ATTRIBUTE_NORMAL | reparse, 0, false},
		{"directory", syscall.FILE_ATTRIBUTE_DIRECTORY, 0, false},
		{"dedup reparse directory", syscall.FILE_ATTRIBUTE_DIRECTORY | reparse, windows.IO_REPARSE_TAG_DEDUP, false},
	}
	for _, tt := range tests {
		if got := acceptableFileAttributes(tt.attrs, tt.reparseTag); got != tt.want {
			t.Errorf("%s: acceptableFileAttributes(%#x, %#x) = %v, want %v", tt.name, tt.attrs, tt.reparseTag, got, tt.want)
		}
	}
}

func TestMeasureFileOrdinaryWindowsFile(t *testing.T) {
	dir := t.TempDir()
	data := []byte("cache payload")
	if err := os.WriteFile(filepath.Join(dir, "payload"), data, 0666); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, err := root.Lstat("payload")
	if err != nil {
		t.Fatal(err)
	}
	id, m, err := measureFile(root, info)
	if err != nil {
		t.Fatal(err)
	}
	if id == (fileID{}) {
		t.Fatal("measureFile returned zero file identity")
	}
	if m.links != 1 || m.logical != int64(len(data)) || m.allocated != int64(len(data)) || !m.estimated || !m.modified.Equal(info.ModTime()) {
		t.Fatalf("measureFile = %+v, want links=1 logical=allocated=%d estimated=true modified=%v", m, len(data), info.ModTime())
	}
}
