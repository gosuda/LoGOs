// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix

package eject

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestH2PackageReservedSkipsNonregular(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package p\n\nconst A = 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "_input.go"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan map[string]bool, 1)
	go func() { done <- h2PackageReserved(dir) }()
	select {
	case used := <-done:
		if !used["A"] {
			t.Errorf("regular file names missing: %v", used)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("h2PackageReserved hangs on a .go-named pipe")
	}
}
