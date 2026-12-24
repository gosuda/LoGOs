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

func TestScanDiskCachePhysicalControlPromotion(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Directory entries are visited in lexical order: "00" < "log.txt" < "zz" < "zz-unclass".
	// Place the control file in "00/build-<00...>-a" so Control is visited first,
	// then " README" / "zz_unclassified" (Unmanaged), then "ff/<ff...>-d" (Managed).
	ctrlID := ActionID{0x00, 0x11}
	ctrl := filepath.Join(c.dir, "00", "build-"+encodeID(ctrlID)+"-a")
	unmanaged := filepath.Join(c.dir, "zz_unclassified")
	managedOut := OutputID{0xff, 0x22}
	managed := c.fileName(managedOut, "d")

	if err := os.WriteFile(ctrl, []byte("control-linked-payload"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(ctrl, unmanaged); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(ctrl, managed); err != nil {
		t.Fatal(err)
	}

	want := physicalCounts(t, ctrl)

	// Control + Unmanaged + Managed -> promoted to Managed (and Protected when requested).
	s, err := ScanDiskCache(c.dir, ScanOptions{
		IsProtected: func(path string, _ os.FileInfo) bool { return path == managed },
	})
	if err != nil || !s.Complete {
		t.Fatalf("scan: %v, errors: %v", err, s.ScanErrors)
	}
	if s.Managed != want || s.Payloads != want || s.Protected != want ||
		s.Unmanaged != (UsageCounts{}) || s.Unclassified != (UsageCounts{}) || s.Control != (UsageCounts{}) ||
		s.HardLinksDeduplicated != 2 {
		t.Fatalf("Control < Unmanaged < Managed promotion failed: %+v", s)
	}

	// Remove Managed link -> Control + Unmanaged promotes to Unmanaged.
	if err := os.Remove(managed); err != nil {
		t.Fatal(err)
	}
	s, err = ScanDiskCache(c.dir, ScanOptions{
		IsProtected: func(string, os.FileInfo) bool { return true },
	})
	if err != nil || !s.Complete {
		t.Fatalf("scan after removing managed: %v, errors: %v", err, s.ScanErrors)
	}
	if s.Unmanaged != want || s.Unclassified != want || s.Managed != (UsageCounts{}) ||
		s.Protected != (UsageCounts{}) || s.Control != (UsageCounts{}) || s.HardLinksDeduplicated != 1 {
		t.Fatalf("Control < Unmanaged promotion failed: %+v", s)
	}

	// Remove Unmanaged link -> stays in Control.
	if err := os.Remove(unmanaged); err != nil {
		t.Fatal(err)
	}
	s, err = ScanDiskCache(c.dir, ScanOptions{})
	if err != nil || !s.Complete {
		t.Fatalf("scan after removing unmanaged: %v, errors: %v", err, s.ScanErrors)
	}
	if s.Control != want || s.Unmanaged != (UsageCounts{}) || s.Managed != (UsageCounts{}) || s.HardLinksDeduplicated != 0 {
		t.Fatalf("Control-only count failed: %+v", s)
	}
}

func encodeID(id [HashSize]byte) string {
	const hextable = "0123456789abcdef"
	buf := make([]byte, HashSize*2)
	for i, b := range id {
		buf[i*2] = hextable[b>>4]
		buf[i*2+1] = hextable[b&0x0f]
	}
	return string(buf)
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
