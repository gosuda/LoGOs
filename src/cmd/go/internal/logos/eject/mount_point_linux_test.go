// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package eject

import "testing"

func TestMountInfoHas(t *testing.T) {
	info := []byte("22 1 8:1 / /tmp/bind rw,relatime - ext4 /dev/sda1 rw\n" +
		"67 22 0:50 /host/export /mnt/export rw - tmpfs tmpfs rw\n" +
		"68 22 0:51 / /mnt/my\\040dir rw - tmpfs tmpfs rw\n")
	for _, target := range []string{"/tmp/bind", "/mnt/export", "/mnt/my dir"} {
		if !mountInfoHas(info, target) {
			t.Errorf("mountInfoHas(%q) = false, want true", target)
		}
	}
	for _, target := range []string{"/host/export", "/mnt", "/tmp", "/"} {
		if mountInfoHas(info, target) {
			t.Errorf("mountInfoHas(%q) = true, want false", target)
		}
	}
}

func TestIsEjectMountPoint(t *testing.T) {
	if !isEjectMountPoint("/") {
		t.Error("isEjectMountPoint(/) = false, want true")
	}
	if isEjectMountPoint(t.TempDir()) {
		t.Error("isEjectMountPoint(temp dir) = true, want false")
	}
}
