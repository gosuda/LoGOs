// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix

package cache

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func physicalCounts(t *testing.T, distinctPaths ...string) UsageCounts {
	t.Helper()
	var want UsageCounts
	for _, path := range distinctPaths {
		var st syscall.Stat_t
		if err := syscall.Stat(path, &st); err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		want.Files++
		want.LogicalBytes += int64(st.Size)
		want.AllocatedBytes += int64(st.Blocks) * 512
	}
	return want
}

func TestScanDiskCachePhysicalAliases(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := OutputID{0x80}
	payload := c.fileName(out, "d")
	alias := c.fileName(OutputID{0x20}, "d")
	unknown := filepath.Join(c.dir, "00", "unknown")
	fuzz := filepath.Join(c.FuzzDir(), "seed")
	if err := os.MkdirAll(c.FuzzDir(), 0777); err != nil {
		t.Fatal(err)
	}
	data := []byte("shared output")
	if err := os.WriteFile(payload, data, 0666); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{unknown, alias, fuzz} {
		if err := os.Link(payload, path); err != nil {
			t.Fatal(err)
		}
	}
	var actions []string
	for _, id := range []ActionID{{1}, {2}} {
		if err := c.putIndexEntry(id, out, int64(len(data)), false); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, c.fileName(id, "a"))
	}
	old := time.Unix(1000000000, 0)
	for _, path := range []string{payload, actions[0], actions[1]} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	check := func(protected string, links, missing int64, managed, unmanaged []string) {
		t.Helper()
		s, err := ScanDiskCache(c.dir, ScanOptions{IsProtected: func(path string, info os.FileInfo) bool {
			return path == protected
		}})
		if err != nil || !s.Complete {
			t.Fatalf("scan: %v, errors: %v", err, s.ScanErrors)
		}
		var share UsageCounts
		if protected != "" {
			share = physicalCounts(t, protected)
		}
		if s.Actions != physicalCounts(t, actions...) || s.Payloads != physicalCounts(t, managed...) ||
			s.Managed != physicalCounts(t, append(actions, managed...)...) || s.Protected != share ||
			s.Unmanaged != physicalCounts(t, unmanaged...) || s.Fuzz != (UsageCounts{}) ||
			s.Unclassified != physicalCounts(t, unmanaged...) || s.HardLinksDeduplicated != links || s.MissingTargets != missing {
			t.Fatalf("protected %q, want %d duplicate names and %d missing targets: %+v", protected, links, missing, s)
		}
		for _, path := range append(append(actions, managed...), unmanaged...) {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(old) {
				t.Fatalf("scan refreshed %s: %v", path, info.ModTime())
			}
		}
	}
	remove := func(path string) {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	check(payload, 3, 0, []string{payload}, nil)
	check(alias, 3, 0, []string{payload}, nil)
	remove(alias)
	check("", 2, 0, []string{payload}, nil)
	remove(fuzz)
	check("", 1, 0, []string{payload}, nil)
	remove(payload)
	check("", 0, 2, nil, []string{unknown})
	remove(unknown)
	check("", 0, 2, nil, nil)
	remove(actions[1])
	actions = actions[:1]
	check("", 0, 1, nil, nil)
}

func TestScanDiskCachePhysicalSparseAndOrdinary(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ordinary := c.fileName(OutputID{1}, "d")
	sparse := c.fileName(OutputID{2}, "d")
	for _, path := range []string{ordinary, sparse} {
		if err := os.WriteFile(path, []byte("content"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Truncate(sparse, 8<<20+1); err != nil {
		t.Fatal(err)
	}
	want := physicalCounts(t, ordinary, sparse)
	s, err := ScanDiskCache(c.dir, ScanOptions{IsProtected: func(path string, info os.FileInfo) bool {
		return path == sparse
	}})
	if err != nil || !s.Complete {
		t.Fatalf("scan: %v, errors: %v", err, s.ScanErrors)
	}
	if s.Payloads != want || s.Managed != want || s.Protected != physicalCounts(t, sparse) || s.UnreferencedPayloads != 2 {
		t.Fatalf("want two unreferenced payloads totaling %+v, got %+v", want, s)
	}
}
