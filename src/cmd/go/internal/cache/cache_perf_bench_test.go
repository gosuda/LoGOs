// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func warmDiskCache(b *testing.B, data []byte) (*DiskCache, ActionID) {
	b.Helper()
	c, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	id := ActionID{1}
	if err := PutBytes(c, id, data); err != nil {
		b.Fatal(err)
	}
	return c, id
}

func BenchmarkDiskCachePutBytesHit(b *testing.B) {
	data := []byte("cache hot path")
	c, id := warmDiskCache(b, data)
	b.ReportAllocs()
	for b.Loop() {
		if err := PutBytes(c, id, data); err != nil {
			b.Fatal(err)
		}
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, data) {
		b.Fatalf("GetBytes = %q, %v; want %q, nil", got, err, data)
	}
}

func BenchmarkPutFile(b *testing.B) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 4096)
	c, id := warmDiskCache(b, data)
	f, err := os.CreateTemp(c.dir, "input")
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		b.Fatal(err)
	}
	want := sha256.Sum256(data)
	path := c.fileName(want, "d")
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if err := os.Remove(path); err != nil {
			b.Fatal(err)
		}
		out, size, err := c.Put(id, f)
		if err != nil || out != want || size != int64(len(data)) {
			b.Fatalf("Put = %x, %d, %v; want %x, %d, nil", out, size, err, want, len(data))
		}
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, data) {
		b.Fatalf("GetBytes = %d bytes, %v; want original %d bytes", len(got), err, len(data))
	}
}

func BenchmarkDiskCacheFileNameRoots(b *testing.B) {
	dir := b.TempDir()
	for _, root := range []struct{ name, dir string }{
		{"Clean", dir},
		{"Dirty", dir + filepath.FromSlash("/sub/.././")},
		{"Empty", ""},
	} {
		b.Run(root.name, func(b *testing.B) {
			c := &DiskCache{dir: root.dir}
			id := ActionID{0xab, 0xcd}
			want := referenceFileName(root.dir, id, "d")
			var got string
			b.ReportAllocs()
			for b.Loop() {
				got = c.fileName(id, "d")
			}
			if got != want {
				b.Fatalf("fileName = %q, want %q", got, want)
			}
		})
	}
}
