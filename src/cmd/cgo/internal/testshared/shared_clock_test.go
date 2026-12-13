// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package shared_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCloneTestdataIsolation(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "testdata", "exe", "exe.go")
	if err := os.MkdirAll(filepath.Dir(original), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, []byte("package main\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	originalStamp := time.Date(2001, time.February, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(original, originalStamp, originalStamp); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}

	t.Chdir(root)
	modRoot, err := cloneTestdataModule(filepath.Join(root, "gopath"))
	if err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(modRoot, "exe", "exe.go")
	cloneStamp := time.Date(2011, time.December, 13, 14, 15, 16, 0, time.UTC)
	if err := os.Chtimes(clone, cloneStamp, cloneStamp); err != nil {
		t.Fatal(err)
	}

	after, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("Chtimes on clone %s changed modtime of original %s from %v to %v", clone, original, before.ModTime(), after.ModTime())
	}
}
