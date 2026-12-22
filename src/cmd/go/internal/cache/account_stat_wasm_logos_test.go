// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build wasm && (js || wasip1)

package cache

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestScanDiskCacheWasmHardLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "original")
	data := []byte("shared cache file")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := before.Unmanaged
	if !before.Complete || want.Files != 1 || want.LogicalBytes != int64(len(data)) || before.HardLinksDeduplicated != 0 {
		t.Fatalf("single file: %+v", before)
	}
	if runtime.GOOS == "wasip1" && !want.AllocatedEstimated {
		t.Fatalf("WASI provides no block count; want estimated allocation, got %+v", want)
	}
	if want.AllocatedEstimated && want.AllocatedBytes != want.LogicalBytes {
		t.Fatalf("estimated allocation should equal logical size: %+v", want)
	}
	if err := os.Link(path, filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	after, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !after.Complete || after.HardLinksDeduplicated != 1 || after.Unmanaged != want || after.Unclassified != want {
		t.Fatalf("with hard link: %+v; want one deduplicated link and unchanged counts %+v", after, want)
	}
}
