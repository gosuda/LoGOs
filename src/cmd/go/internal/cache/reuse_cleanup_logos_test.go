// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestCleanReuseMarkersConcurrentRootWrite(t *testing.T) {
	dir := t.TempDir()
	c := &DiskCache{dir: dir}
	root := filepath.Join(dir, evictReuseDirName)
	old := c.reuseMarkerPath(OutputID{1})
	fresh := c.reuseMarkerPath(OutputID{2})
	if err := os.MkdirAll(filepath.Dir(old), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, nil, 0o666); err != nil {
		t.Fatal(err)
	}

	err := CleanReuseMarkers(dir, false, func(path string, isDir bool) {
		if !isDir || path != root {
			return
		}
		if _, err := os.Lstat(filepath.Dir(old)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("original shard not removed before root cleanup: %v", err)
		}
		if err := os.Mkdir(filepath.Dir(fresh), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fresh, []byte("new"), 0o666); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Errorf("cleaning repopulated root: %v", err)
	}
	if got, err := os.ReadFile(fresh); err != nil || string(got) != "new" {
		t.Fatalf("new marker = %q, %v; want %q, nil", got, err, "new")
	}

	if err := CleanReuseMarkers(dir, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(root); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("reuse root not removed on second cleanup: %v", err)
	}
}
