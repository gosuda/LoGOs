// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"fmt"
	"path/filepath"
	"testing"
)

func referenceFileName(dir string, id [HashSize]byte, key string) string {
	return filepath.Join(dir, fmt.Sprintf("%02x", id[0]), fmt.Sprintf("%x", id)+"-"+key)
}

func TestDiskCacheFileNameFormat(t *testing.T) {
	sep := string(filepath.Separator)
	base := t.TempDir()
	clean := filepath.Join(base, "cache")
	roots := []string{
		clean,
		clean + sep,
		clean + sep + sep,
		base + sep + "." + sep + "cache",
		base + sep + "dirty" + sep + ".." + sep + "cache",
	}
	for _, root := range roots[1:] {
		if root == filepath.Clean(root) {
			t.Fatalf("root %q is already clean; the test needs a dirty root", root)
		}
	}
	for _, root := range roots {
		c := &DiskCache{dir: root}
		for first := 0; first < 256; first++ {
			var id ActionID
			for i := range id {
				id[i] = byte(first + i)
			}
			for _, key := range []string{"a", "d"} {
				got := c.fileName(id, key)
				want := clean + sep + fmt.Sprintf("%02x", first) + sep + fmt.Sprintf("%x-%s", id, key)
				if got != want {
					t.Fatalf("fileName(%q, %d, %q) = %q, want %q", root, first, key, got, want)
				}
				if ref := referenceFileName(root, id, key); got != ref {
					t.Fatalf("fileName(%q, %d, %q) = %q, fmt reference %q", root, first, key, got, ref)
				}
			}
		}
	}
}

var fileNameSink string

func TestDiskCacheFileNameAllocs(t *testing.T) {
	c := &DiskCache{dir: t.TempDir()}
	id := ActionID(dummyID(1))
	got := testing.AllocsPerRun(100, func() { fileNameSink = c.fileName(id, "a") })
	if fileNameSink != referenceFileName(c.dir, id, "a") {
		t.Fatalf("fileName = %q, want fmt reference %q", fileNameSink, referenceFileName(c.dir, id, "a"))
	}
	ref := testing.AllocsPerRun(100, func() { fileNameSink = referenceFileName(c.dir, id, "a") })
	if got >= ref {
		t.Errorf("fileName allocs = %v, want fewer than fmt reference allocs = %v", got, ref)
	}
}

func BenchmarkDiskCacheFileName(b *testing.B) {
	c := &DiskCache{dir: b.TempDir()}
	var id ActionID
	for i := range id {
		id[i] = byte(i)
	}
	var name string
	b.ReportAllocs()
	for b.Loop() {
		name = c.fileName(id, "a")
	}
	if name == "" {
		b.Fatal("fileName returned an empty path")
	}
}

func BenchmarkDiskCacheGet(b *testing.B) {
	c, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	id := ActionID(dummyID(1))
	data := []byte("cache hot path")
	if err := PutBytes(c, id, data); err != nil {
		b.Fatal(err)
	}
	var entry Entry
	b.ReportAllocs()
	for b.Loop() {
		entry, err = c.Get(id)
		if err != nil {
			b.Fatal(err)
		}
	}
	if entry.Size != int64(len(data)) {
		b.Fatalf("Get returned size %d, want %d", entry.Size, len(data))
	}
}

func BenchmarkDiskCacheGetFile(b *testing.B) {
	c, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	id := ActionID(dummyID(1))
	data := []byte("cache hot path")
	if err := PutBytes(c, id, data); err != nil {
		b.Fatal(err)
	}
	var file string
	var entry Entry
	b.ReportAllocs()
	for b.Loop() {
		file, entry, err = GetFile(c, id)
		if err != nil {
			b.Fatal(err)
		}
	}
	if file == "" || entry.Size != int64(len(data)) {
		b.Fatalf("GetFile returned %q, size %d", file, entry.Size)
	}
}

func BenchmarkDiskCachePutBytes(b *testing.B) {
	c, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	id := ActionID(dummyID(1))
	data := []byte("cache hot path")
	b.ReportAllocs()
	for b.Loop() {
		if err := PutBytes(c, id, data); err != nil {
			b.Fatal(err)
		}
	}
}
