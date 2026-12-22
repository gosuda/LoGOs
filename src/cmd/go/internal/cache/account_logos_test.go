// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestScanDiskCacheNonexistentStaysAbsent(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	snap, err := ScanDiskCache(missing, ScanOptions{})
	if err == nil {
		t.Fatalf("ScanDiskCache(%q) succeeded, want error", missing)
	}
	if snap.Complete {
		t.Fatalf("snap.Complete = true on missing root, want false")
	}
	if snap.CanAuthorizeEviction() {
		t.Fatalf("CanAuthorizeEviction() = true on missing root, want false")
	}
	if _, statErr := os.Lstat(missing); !os.IsNotExist(statErr) {
		t.Fatalf("missing root was modified or created: %v", statErr)
	}
}

func TestScanDiskCacheAccountingAndCategories(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return now }

	// Two action IDs sharing the same output payload.
	sharedData := []byte("shared payload bytes 0123456789")
	out1, _, err := c.Put(dummyID(1), bytes.NewReader(sharedData))
	if err != nil {
		t.Fatal(err)
	}
	out2, _, err := c.Put(dummyID(2), bytes.NewReader(sharedData))
	if err != nil {
		t.Fatal(err)
	}
	if out1 != out2 {
		t.Fatalf("expected identical output IDs for shared payload")
	}

	// Empty payload.
	if _, _, err := c.Put(dummyID(3), bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}

	// Executable entry.
	exeData := []byte("fake executable binary contents")
	exeOut, _, err := c.PutExecutable(dummyID(4), "tool", bytes.NewReader(exeData))
	if err != nil {
		t.Fatal(err)
	}

	// Incomplete action record.
	badAction := c.fileName(dummyID(5), "a")
	if err := os.WriteFile(badAction, []byte("v1 truncated"), 0o666); err != nil {
		t.Fatal(err)
	}

	// Action record pointing to missing target.
	if err := c.putIndexEntry(dummyID(6), dummyID(999), 42, true); err != nil {
		t.Fatal(err)
	}

	// Unreferenced payload.
	orphanOut := dummyID(888)
	orphanPath := c.fileName(orphanOut, "d")
	if err := os.WriteFile(orphanPath, []byte("orphan"), 0o666); err != nil {
		t.Fatal(err)
	}

	// Fuzz data (unmanaged).
	fuzzFile := filepath.Join(c.FuzzDir(), "pkg", "corpus")
	if err := os.MkdirAll(filepath.Dir(fuzzFile), 0o777); err != nil {
		t.Fatal(err)
	}
	fuzzData := []byte("fuzz-seed-data")
	if err := os.WriteFile(fuzzFile, fuzzData, 0o666); err != nil {
		t.Fatal(err)
	}

	// Control files and directories (disjoint from Managed and Unmanaged).
	trimData := []byte("1700000000")
	controlFiles := []struct {
		rel  string
		data []byte
	}{
		{"trim.txt", trimData},
		{"testexpire.txt", []byte("1700000001")},
		{"log.txt", []byte("get a\n")},
		{"evict.lock", nil},
		{"evict-state.txt", []byte("lastSweepAt=0\n")},
		{filepath.Join("active", "lease-1700000000000000000-1234-1.lock"), []byte("l")},
		{filepath.Join("reuse", fmt.Sprintf("%02x", dummyID(7)[0]), fmt.Sprintf("%x", dummyID(7))), nil},
	}
	var wantControlBytes int64
	for _, cf := range controlFiles {
		full := filepath.Join(dir, cf.rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, cf.data, 0o666); err != nil {
			t.Fatal(err)
		}
		wantControlBytes += int64(len(cf.data))
	}

	// Unclassified files (unmanaged).
	readmeData := []byte("readme")
	if err := os.WriteFile(filepath.Join(dir, "README"), readmeData, 0o666); err != nil {
		t.Fatal(err)
	}
	unknownInShard := filepath.Join(dir, "00", "notes.tmp")
	unknownData := []byte("tmp")
	if err := os.WriteFile(unknownInShard, unknownData, 0o666); err != nil {
		t.Fatal(err)
	}

	// Set an old mtime on one action file and verify scan does NOT refresh it.
	oldTime := now.Add(-48 * time.Hour).Truncate(time.Second)
	a1Path := c.fileName(dummyID(1), "a")
	if err := os.Chtimes(a1Path, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	// Optional symlink test (skipped if OS denies unprivileged symlink creation).
	outside := filepath.Join(t.TempDir(), "outside.bin")
	if err := os.WriteFile(outside, []byte("should-not-be-counted"), 0o666); err != nil {
		t.Fatal(err)
	}
	symlinkAdded := false
	if err := os.Symlink(outside, filepath.Join(dir, "00", "link-d")); err == nil {
		symlinkAdded = true
	}

	// Mark executable as protected.
	exePath := filepath.Join(c.fileName(exeOut, "d"), "tool")
	snap, err := c.ScanUsage(ScanOptions{
		Now: func() time.Time { return now },
		IsProtected: func(path string, _ fs.FileInfo) bool {
			return path == exePath
		},
	})
	if err != nil {
		t.Fatalf("ScanUsage failed: %v", err)
	}
	if !snap.Complete || !snap.CanAuthorizeEviction() {
		t.Fatalf("expected complete snapshot, got Complete=%v Errors=%v", snap.Complete, snap.ScanErrors)
	}

	// Verify actions (dummy 1, 2, 3, 4, 5[incomplete], 6[missing target] = 6 files).
	if snap.Actions.Files != 6 {
		t.Fatalf("Actions.Files = %d, want 6", snap.Actions.Files)
	}
	// Verify payloads (sharedData counted once + empty payload + orphan = 3 files).
	if snap.Payloads.Files != 3 {
		t.Fatalf("Payloads.Files = %d, want 3", snap.Payloads.Files)
	}
	wantPayloadBytes := int64(len(sharedData) + len("orphan"))
	if snap.Payloads.LogicalBytes != wantPayloadBytes {
		t.Fatalf("Payloads.LogicalBytes = %d, want %d", snap.Payloads.LogicalBytes, wantPayloadBytes)
	}
	if snap.Executables.Files != 1 || snap.Executables.LogicalBytes != int64(len(exeData)) {
		t.Fatalf("Executables = %+v, want 1 file / %d bytes", snap.Executables, len(exeData))
	}
	if snap.Fuzz.Files != 1 || snap.Fuzz.LogicalBytes != int64(len(fuzzData)) {
		t.Fatalf("Fuzz = %+v, want 1 file / %d bytes", snap.Fuzz, len(fuzzData))
	}
	if snap.Unclassified.Files != 2 || snap.Unclassified.LogicalBytes != int64(len(readmeData)+len(unknownData)) {
		t.Fatalf("Unclassified = %+v, want 2 files / %d bytes", snap.Unclassified, len(readmeData)+len(unknownData))
	}
	if snap.Control.Files != int64(len(controlFiles)) || snap.Control.LogicalBytes != wantControlBytes {
		t.Fatalf("Control = %+v, want %d files / %d bytes", snap.Control, len(controlFiles), wantControlBytes)
	}
	if snap.Managed.Files != snap.Actions.Files+snap.Payloads.Files+snap.Executables.Files {
		t.Fatalf("Managed.Files = %d, want sum of managed categories", snap.Managed.Files)
	}
	if snap.Unmanaged.Files != snap.Fuzz.Files+snap.Unclassified.Files {
		t.Fatalf("Unmanaged.Files = %d, want sum of unmanaged categories", snap.Unmanaged.Files)
	}
	if snap.Protected.Files != 1 || snap.Protected.LogicalBytes != int64(len(exeData)) {
		t.Fatalf("Protected = %+v, want 1 file / %d bytes", snap.Protected, len(exeData))
	}
	if snap.IncompleteEntries != 1 {
		t.Fatalf("IncompleteEntries = %d, want 1", snap.IncompleteEntries)
	}
	if snap.MissingTargets != 1 {
		t.Fatalf("MissingTargets = %d, want 1", snap.MissingTargets)
	}
	if snap.UnreferencedPayloads != 1 {
		t.Fatalf("UnreferencedPayloads = %d, want 1", snap.UnreferencedPayloads)
	}
	if symlinkAdded && snap.SymlinksSkipped != 1 {
		t.Fatalf("SymlinksSkipped = %d, want 1", snap.SymlinksSkipped)
	}
	if runtime.GOOS == "windows" && !snap.Managed.AllocatedEstimated {
		t.Fatalf("expected AllocatedEstimated=true on windows")
	}

	// Verify mtime and trim.txt were NOT modified by ScanUsage.
	info, err := os.Stat(a1Path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(oldTime) {
		t.Fatalf("ScanUsage refreshed mtime: got %v, want %v", info.ModTime(), oldTime)
	}
	if gotTrim, err := os.ReadFile(filepath.Join(dir, "trim.txt")); err != nil || !bytes.Equal(gotTrim, trimData) {
		t.Fatalf("trim.txt changed by scan: got %q, err=%v", gotTrim, err)
	}

	// Verify LastUsageSnapshot was stored and a subsequent failed scan does not replace it.
	last, ok := c.LastUsageSnapshot()
	if !ok || !last.Complete {
		t.Fatalf("LastUsageSnapshot() = (%v, %v), want complete snapshot", last.Complete, ok)
	}
	cBad := &DiskCache{dir: filepath.Join(t.TempDir(), "gone"), now: c.now}
	cBad.lastSnapshot.Store(&last)
	if _, err := cBad.ScanUsage(ScanOptions{}); err == nil {
		t.Fatalf("expected error scanning gone directory")
	}
	stillLast, ok := cBad.LastUsageSnapshot()
	if !ok || stillLast.Root != last.Root || !stillLast.Complete {
		t.Fatalf("failed scan overwrote LastUsageSnapshot: got (%+v, %v)", stillLast, ok)
	}
}

func TestScanDiskCacheConcurrentWithWritesAndTrim(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			payload := []byte(fmt.Sprintf("payload-%d", i))
			_, _, _ = c.Put(dummyID(100+i), bytes.NewReader(payload))
		}
		close(stop)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				snap, _ := c.ScanUsage(ScanOptions{})
				if !snap.Complete && snap.CanAuthorizeEviction() {
					t.Errorf("incomplete snapshot authorized eviction")
				}
			}
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = c.Trim()
			}
		}
	}()

	wg.Wait()
}

func TestScanDiskCacheHardLinkDeduplication(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	data := []byte("hard-linked-payload-0123456789")
	outID, _, err := c.Put(dummyID(201), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	payloadPath := c.fileName(outID, "d")
	info, err := os.Lstat(payloadPath)
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := fileStatMeta(info)
	if !id.valid {
		t.Skip("filesystem does not expose inode identity for hard-link deduplication")
	}

	// Place hard link in a later shard/name so the payload is counted first.
	linkPath := filepath.Join(dir, "ff", "hardlink-copy.tmp")
	if err := os.Link(payloadPath, linkPath); err != nil {
		t.Skipf("os.Link unsupported: %v", err)
	}

	before, err := c.ScanUsage(ScanOptions{})
	if err != nil {
		t.Fatalf("ScanUsage before unlink failed: %v", err)
	}
	if !before.Complete || before.HardLinksDeduplicated != 1 {
		t.Fatalf("before: Complete=%v HardLinksDeduplicated=%d, want true / 1", before.Complete, before.HardLinksDeduplicated)
	}
	if before.Payloads.Files != 1 || before.Payloads.LogicalBytes != int64(len(data)) {
		t.Fatalf("before Payloads = %+v, want 1 file / %d bytes", before.Payloads, len(data))
	}
	if before.Unclassified.Files != 0 {
		t.Fatalf("before Unclassified.Files = %d, want 0 (hard link should be deduplicated)", before.Unclassified.Files)
	}

	if err := os.Remove(linkPath); err != nil {
		t.Fatal(err)
	}

	after, err := c.ScanUsage(ScanOptions{})
	if err != nil {
		t.Fatalf("ScanUsage after unlink failed: %v", err)
	}
	if !after.Complete || after.HardLinksDeduplicated != 0 {
		t.Fatalf("after: Complete=%v HardLinksDeduplicated=%d, want true / 0", after.Complete, after.HardLinksDeduplicated)
	}
	if after.Payloads.Files != 1 || after.Payloads.LogicalBytes != int64(len(data)) {
		t.Fatalf("after Payloads = %+v, want 1 file / %d bytes", after.Payloads, len(data))
	}
	if after.Managed.LogicalBytes != before.Managed.LogicalBytes {
		t.Fatalf("Managed.LogicalBytes changed after removing hard link: before=%d after=%d", before.Managed.LogicalBytes, after.Managed.LogicalBytes)
	}
}

func TestScanDiskCacheHardLinkProtectedLaterAlias(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	data := []byte("protected-hard-linked-payload-012345")
	outID, _, err := c.Put(dummyID(301), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	payloadPath := c.fileName(outID, "d")
	info, err := os.Lstat(payloadPath)
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := fileStatMeta(info)
	if !id.valid {
		t.Skip("filesystem does not expose inode identity for hard-link deduplication")
	}

	// Create a second managed output path in shard "ff" hard-linked to the same inode.
	var laterOut OutputID
	laterOut[0] = 0xff
	laterOut[HashSize-1] = 0x01
	laterPath := c.fileName(laterOut, "d")
	if err := os.Link(payloadPath, laterPath); err != nil {
		t.Skipf("os.Link unsupported: %v", err)
	}

	// Protect only the later alias; Protected must still count the file once.
	snap, err := c.ScanUsage(ScanOptions{
		IsProtected: func(path string, _ fs.FileInfo) bool {
			return path == laterPath
		},
	})
	if err != nil {
		t.Fatalf("ScanUsage failed: %v", err)
	}
	if !snap.Complete || snap.HardLinksDeduplicated != 1 {
		t.Fatalf("Complete=%v HardLinksDeduplicated=%d, want true / 1", snap.Complete, snap.HardLinksDeduplicated)
	}
	if snap.Protected.Files != 1 || snap.Protected.LogicalBytes != int64(len(data)) {
		t.Fatalf("Protected = %+v, want 1 file / %d bytes", snap.Protected, len(data))
	}
}

func TestScanDiskCacheHardLinkUnmanagedFirstProtected(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Place managed payload in shard "ff" so unmanaged "00/alias.tmp" is scanned first.
	var outID OutputID
	outID[0] = 0xff
	outID[HashSize-1] = 0x02
	payloadPath := c.fileName(outID, "d")
	data := []byte("unmanaged-first-hardlink-payload")
	if err := os.WriteFile(payloadPath, data, 0o666); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(payloadPath)
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := fileStatMeta(info)
	if !id.valid {
		t.Skip("filesystem does not expose inode identity for hard-link deduplication")
	}

	aliasPath := filepath.Join(dir, "00", "alias.tmp")
	if err := os.Link(payloadPath, aliasPath); err != nil {
		t.Skipf("os.Link unsupported: %v", err)
	}

	snap, err := c.ScanUsage(ScanOptions{
		IsProtected: func(path string, _ fs.FileInfo) bool {
			return path == payloadPath
		},
	})
	if err != nil {
		t.Fatalf("ScanUsage failed: %v", err)
	}
	if !snap.Complete || snap.HardLinksDeduplicated != 1 {
		t.Fatalf("Complete=%v HardLinksDeduplicated=%d, want true / 1", snap.Complete, snap.HardLinksDeduplicated)
	}
	if snap.Unmanaged.Files != 0 || snap.Unmanaged.LogicalBytes != 0 {
		t.Fatalf("Unmanaged = %+v, want 0 files / 0 bytes after promotion", snap.Unmanaged)
	}
	if snap.Unclassified.Files != 0 || snap.Unclassified.LogicalBytes != 0 {
		t.Fatalf("Unclassified = %+v, want 0 files / 0 bytes after promotion", snap.Unclassified)
	}
	if snap.Payloads.Files != 1 || snap.Payloads.LogicalBytes != int64(len(data)) {
		t.Fatalf("Payloads = %+v, want 1 file / %d bytes", snap.Payloads, len(data))
	}
	if snap.Managed.Files != 1 || snap.Managed.LogicalBytes != int64(len(data)) {
		t.Fatalf("Managed = %+v, want 1 file / %d bytes", snap.Managed, len(data))
	}
	if snap.Protected.Files != 1 || snap.Protected.LogicalBytes != int64(len(data)) {
		t.Fatalf("Protected = %+v, want 1 file / %d bytes", snap.Protected, len(data))
	}
}

func TestScanDiskCacheHardLinkControlFirstProtected(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	var outID OutputID
	outID[0] = 0xff
	outID[HashSize-1] = 0x03
	payloadPath := c.fileName(outID, "d")
	data := []byte("control-first-hardlink-payload")
	if err := os.WriteFile(payloadPath, data, 0o666); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(payloadPath)
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := fileStatMeta(info)
	if !id.valid {
		t.Skip("filesystem does not expose inode identity for hard-link deduplication")
	}

	// "active" sorts before "ff", so the Control alias is scanned first.
	controlAlias := filepath.Join(dir, "active", "lease-1700000000000000000-1234-2.lock")
	if err := os.MkdirAll(filepath.Dir(controlAlias), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(payloadPath, controlAlias); err != nil {
		t.Skipf("os.Link unsupported: %v", err)
	}

	snap, err := c.ScanUsage(ScanOptions{
		IsProtected: func(path string, _ fs.FileInfo) bool {
			return path == payloadPath
		},
	})
	if err != nil {
		t.Fatalf("ScanUsage failed: %v", err)
	}
	if !snap.Complete || snap.HardLinksDeduplicated != 1 {
		t.Fatalf("Complete=%v HardLinksDeduplicated=%d, want true / 1", snap.Complete, snap.HardLinksDeduplicated)
	}
	if snap.Control.Files != 0 || snap.Control.LogicalBytes != 0 {
		t.Fatalf("Control = %+v, want 0 files / 0 bytes after promotion", snap.Control)
	}
	if snap.Unmanaged.Files != 0 || snap.Unmanaged.LogicalBytes != 0 {
		t.Fatalf("Unmanaged = %+v, want 0 files / 0 bytes (Control promotion must not touch Unmanaged)", snap.Unmanaged)
	}
	if snap.Managed.Files != 1 || snap.Managed.LogicalBytes != int64(len(data)) {
		t.Fatalf("Managed = %+v, want 1 file / %d bytes", snap.Managed, len(data))
	}
	if snap.Protected.Files != 1 || snap.Protected.LogicalBytes != int64(len(data)) {
		t.Fatalf("Protected = %+v, want 1 file / %d bytes", snap.Protected, len(data))
	}
}

func TestScanDiskCacheExecutableDirLayoutValidation(t *testing.T) {
	cases := []struct {
		name           string
		setup          func(t *testing.T, dir string)
		wantIncomplete int64
		wantExecFiles  int64
	}{
		{
			name: "clean_single_regular",
			setup: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("bin"), 0o777); err != nil {
					t.Fatal(err)
				}
			},
			wantIncomplete: 0,
			wantExecFiles:  1,
		},
		{
			name: "regular_plus_empty_subdir",
			setup: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("bin"), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(dir, "extra"), 0o777); err != nil {
					t.Fatal(err)
				}
			},
			wantIncomplete: 1,
			wantExecFiles:  1,
		},
		{
			name: "nested_single_regular",
			setup: func(t *testing.T, dir string) {
				sub := filepath.Join(dir, "nested")
				if err := os.Mkdir(sub, 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(sub, "tool"), []byte("bin"), 0o777); err != nil {
					t.Fatal(err)
				}
			},
			wantIncomplete: 1,
			wantExecFiles:  1,
		},
		{
			name: "regular_plus_symlink",
			setup: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("bin"), 0o777); err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(t.TempDir(), "target")
				if err := os.WriteFile(target, []byte("x"), 0o666); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
					t.Skipf("symlink unsupported: %v", err)
				}
			},
			wantIncomplete: 1,
			wantExecFiles:  1,
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			exeDir := c.fileName(OutputID(dummyID(500+i)), "d")
			if err := os.MkdirAll(exeDir, 0o777); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, exeDir)

			snap, err := ScanDiskCache(dir, ScanOptions{})
			if err != nil {
				t.Fatalf("ScanDiskCache: %v", err)
			}
			if !snap.Complete {
				t.Fatalf("expected Complete=true, got errors=%v", snap.ScanErrors)
			}
			if snap.IncompleteEntries != tc.wantIncomplete {
				t.Fatalf("IncompleteEntries = %d, want %d", snap.IncompleteEntries, tc.wantIncomplete)
			}
			if snap.Executables.Files != tc.wantExecFiles {
				t.Fatalf("Executables.Files = %d, want %d", snap.Executables.Files, tc.wantExecFiles)
			}
		})
	}
}

func TestScanDiskCacheMisplacedShardAndNonCanonicalEntries(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	var actionID ActionID
	actionID[0] = 0x10
	actionID[HashSize-1] = 0x01

	var targetOut OutputID
	targetOut[0] = 0x01
	targetOut[HashSize-1] = 0xab

	if err := c.putIndexEntry(actionID, targetOut, 16, true); err != nil {
		t.Fatal(err)
	}

	// Place the output payload in the wrong shard ("00" instead of "01").
	wrongOutPath := filepath.Join(dir, "00", fmt.Sprintf("%x-d", targetOut))
	if err := os.WriteFile(wrongOutPath, []byte("misplaced-output"), 0o666); err != nil {
		t.Fatal(err)
	}

	// Place an action-shaped file in the wrong shard ("00" instead of "02").
	var wrongActionID ActionID
	wrongActionID[0] = 0x02
	wrongActionID[HashSize-1] = 0x03
	wrongActionPath := filepath.Join(dir, "00", fmt.Sprintf("%x-a", wrongActionID))
	if err := os.WriteFile(wrongActionPath, []byte("bad"), 0o666); err != nil {
		t.Fatal(err)
	}

	// Place a non-canonical uppercase output name in the matching shard ("01").
	upperOutName := strings.ToUpper(fmt.Sprintf("%x", targetOut)) + "-d"
	if err := os.WriteFile(filepath.Join(dir, "01", upperOutName), []byte("upper"), 0o666); err != nil {
		t.Fatal(err)
	}

	// Non-matching entry types for reserved control names must stay Unclassified.
	if err := os.Mkdir(filepath.Join(dir, "trim.txt"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "trim.txt", "nested"), []byte("n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "active"), []byte("not-a-dir"), 0o666); err != nil {
		t.Fatal(err)
	}

	snap, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanDiskCache: %v", err)
	}
	if !snap.Complete {
		t.Fatalf("expected Complete=true, got errors=%v", snap.ScanErrors)
	}
	if snap.MissingTargets != 1 {
		t.Fatalf("MissingTargets = %d, want 1 (misplaced/uppercase outputs must not count as present)", snap.MissingTargets)
	}
	if snap.MisplacedEntries != 2 {
		t.Fatalf("MisplacedEntries = %d, want 2", snap.MisplacedEntries)
	}
	if snap.Payloads.Files != 0 || snap.Actions.Files != 1 {
		t.Fatalf("Payloads.Files=%d Actions.Files=%d, want 0 / 1", snap.Payloads.Files, snap.Actions.Files)
	}
	if snap.Control.Files != 0 {
		t.Fatalf("Control.Files = %d, want 0 for wrong-typed control names", snap.Control.Files)
	}
	// wrongOutPath, wrongActionPath, upperOutName, trim.txt/nested, active = 5.
	if snap.Unclassified.Files != 5 {
		t.Fatalf("Unclassified.Files = %d, want 5", snap.Unclassified.Files)
	}
}

func TestUsageCountsSubClearsAllocatedEstimated(t *testing.T) {
	var u UsageCounts
	u.add(10, 10, false)
	if !u.AllocatedEstimated || u.estimatedFiles != 1 {
		t.Fatalf("after first estimated add: %+v", u)
	}
	u.add(20, 4096, true)
	u.add(30, 30, false)
	if !u.AllocatedEstimated || u.estimatedFiles != 2 {
		t.Fatalf("after second estimated add: %+v", u)
	}

	u.sub(10, 10, false)
	if !u.AllocatedEstimated || u.estimatedFiles != 1 {
		t.Fatalf("after first estimated sub: %+v (must stay estimated)", u)
	}
	u.sub(30, 30, false)
	if u.AllocatedEstimated || u.estimatedFiles != 0 {
		t.Fatalf("after last estimated sub: %+v (must clear AllocatedEstimated)", u)
	}
	if u.Files != 1 || u.LogicalBytes != 20 || u.AllocatedBytes != 4096 {
		t.Fatalf("unexpected remaining counts: %+v", u)
	}

	// Extra sub with !allocSupported must not underflow estimatedFiles.
	u.sub(0, 0, false)
	if u.AllocatedEstimated || u.estimatedFiles != 0 {
		t.Fatalf("estimatedFiles underflowed: %+v", u)
	}
}

func TestScanDiskCacheControlSelectiveSubentries(t *testing.T) {
	dir := t.TempDir()
	var reuseOK, reuseUpper, reuseWrongShard OutputID
	reuseOK[0], reuseOK[HashSize-1] = 0x0a, 0xbc
	reuseUpper[0], reuseUpper[HashSize-1] = 0x0a, 0xcd
	reuseWrongShard[0], reuseWrongShard[HashSize-1] = 0x0b, 0xde

	valid := []string{
		filepath.Join("active", "lease-1700000000000000000-42-1.lock"),
		filepath.Join("reuse", "0a", fmt.Sprintf("%x", reuseOK)),
	}
	unclassified := []string{
		filepath.Join("active", "notes.tmp"),
		filepath.Join("active", "lease.lock"),
		filepath.Join("active", "lease-a-b-c.lock"),
		filepath.Join("active", "subdir", "nested"),
		filepath.Join("reuse", "manifest.json"),
		filepath.Join("reuse", "nonhex", "file"),
		filepath.Join("reuse", "0a", "keep.txt"),
		filepath.Join("reuse", "0a", fmt.Sprintf("%x", reuseWrongShard)),
		filepath.Join("reuse", "0a", strings.ToUpper(fmt.Sprintf("%x", reuseUpper))),
		filepath.Join("reuse", "0a", "sub", "inside"),
	}

	for i, rel := range append(append([]string(nil), valid...), unclassified...) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(fmt.Sprintf("f-%d", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	snap, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanDiskCache: %v", err)
	}
	if !snap.Complete {
		t.Fatalf("expected Complete=true, got errors=%v", snap.ScanErrors)
	}
	if snap.Control.Files != int64(len(valid)) {
		t.Fatalf("Control.Files = %d, want %d", snap.Control.Files, len(valid))
	}
	if snap.Unclassified.Files != int64(len(unclassified)) || snap.Unmanaged.Files != int64(len(unclassified)) {
		t.Fatalf("Unclassified=%d Unmanaged=%d, want %d / %d", snap.Unclassified.Files, snap.Unmanaged.Files, len(unclassified), len(unclassified))
	}
	if snap.Managed.Files != 0 {
		t.Fatalf("Managed.Files = %d, want 0", snap.Managed.Files)
	}
}

func TestScanDiskCacheHardLinkControlToUnmanagedPromotion(t *testing.T) {
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "active", "lease-1700000000000000000-99-1.lock")
	if err := os.MkdirAll(filepath.Dir(controlPath), 0o777); err != nil {
		t.Fatal(err)
	}
	data := []byte("control-unmanaged-hardlink")
	if err := os.WriteFile(controlPath, data, 0o666); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(controlPath)
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := fileStatMeta(info)
	if !id.valid {
		t.Skip("filesystem does not expose inode identity for hard-link deduplication")
	}

	// "active" sorts before "zz", so the Control alias is scanned first.
	unmanagedPath := filepath.Join(dir, "zz", "alias.tmp")
	if err := os.MkdirAll(filepath.Dir(unmanagedPath), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(controlPath, unmanagedPath); err != nil {
		t.Skipf("os.Link unsupported: %v", err)
	}

	snap, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanDiskCache: %v", err)
	}
	if !snap.Complete || snap.HardLinksDeduplicated != 1 {
		t.Fatalf("Complete=%v HardLinksDeduplicated=%d, want true / 1", snap.Complete, snap.HardLinksDeduplicated)
	}
	if snap.Control.Files != 0 || snap.Control.LogicalBytes != 0 {
		t.Fatalf("Control = %+v, want 0 files / 0 bytes after promotion to Unmanaged", snap.Control)
	}
	if snap.Unclassified.Files != 1 || snap.Unmanaged.Files != 1 || snap.Unmanaged.LogicalBytes != int64(len(data)) {
		t.Fatalf("Unclassified=%+v Unmanaged=%+v, want 1 file / %d bytes", snap.Unclassified, snap.Unmanaged, len(data))
	}
}

func TestScanDiskCacheExecutableDirStatus(t *testing.T) {
	t.Run("missing_dir_skipped", func(t *testing.T) {
		var snap DiskUsageSnapshot
		missing := filepath.Join(t.TempDir(), "gone")
		st := scanExecutableDirReadOnly(missing, func(string, fs.FileInfo) {}, &snap)
		if st != execDirMissing {
			t.Fatalf("status = %v, want execDirMissing", st)
		}
		if len(snap.ScanErrors) != 0 || snap.IncompleteEntries != 0 {
			t.Fatalf("unexpected errors=%v incomplete=%d", snap.ScanErrors, snap.IncompleteEntries)
		}
	})

	t.Run("read_dir_error_no_double_count", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("requires non-root Unix permissions to trigger ReadDir EACCES")
		}
		dir := t.TempDir()
		c, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		exeOut, _, err := c.PutExecutable(dummyID(601), "tool", bytes.NewReader([]byte("bin")))
		if err != nil {
			t.Fatal(err)
		}
		exeDir := c.fileName(exeOut, "d")
		if err := os.Chmod(exeDir, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(exeDir, 0o777) })

		snap, err := ScanDiskCache(dir, ScanOptions{})
		if err != nil {
			t.Fatalf("ScanDiskCache: %v", err)
		}
		if snap.Complete || len(snap.ScanErrors) == 0 {
			t.Fatalf("expected Complete=false with ScanErrors, got Complete=%v errors=%v", snap.Complete, snap.ScanErrors)
		}
		if snap.IncompleteEntries != 0 {
			t.Fatalf("IncompleteEntries = %d, want 0 (ReadDir error must not double-count)", snap.IncompleteEntries)
		}
		if snap.MissingTargets != 1 {
			t.Fatalf("MissingTargets = %d, want 1 (unreadable exec dir not recorded present)", snap.MissingTargets)
		}
	})

	t.Run("lstat_error_single_and_multiple_children", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("requires non-root Unix permissions to allow ReadDir (0o400) while denying Lstat")
		}
		cases := []struct {
			name           string
			files          []string
			wantIncomplete int64
			wantErrors     int
		}{
			{"single_child", []string{"tool"}, 0, 1},
			{"two_children", []string{"tool", "extra"}, 1, 2},
		}
		for i, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				c, err := Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				exeDir := c.fileName(OutputID(dummyID(610+i)), "d")
				if err := os.MkdirAll(exeDir, 0o777); err != nil {
					t.Fatal(err)
				}
				for _, f := range tc.files {
					if err := os.WriteFile(filepath.Join(exeDir, f), []byte("x"), 0o666); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Chmod(exeDir, 0o400); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(exeDir, 0o777) })

				snap, err := ScanDiskCache(dir, ScanOptions{})
				if err != nil {
					t.Fatalf("ScanDiskCache: %v", err)
				}
				if snap.Complete || len(snap.ScanErrors) != tc.wantErrors {
					t.Fatalf("Complete=%v len(ScanErrors)=%d (%v), want false / %d", snap.Complete, len(snap.ScanErrors), snap.ScanErrors, tc.wantErrors)
				}
				if snap.IncompleteEntries != tc.wantIncomplete {
					t.Fatalf("IncompleteEntries = %d, want %d", snap.IncompleteEntries, tc.wantIncomplete)
				}
			})
		}
	})
}

func TestScanDiskCacheSilentActionEntry(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := ActionID(dummyID(701))
	data := []byte("silent compiler archive bytes")
	out, _, err := c.Put(id, SilentArchive{ReadSeeker: bytes.NewReader(data)})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := c.getParsed(id)
	if err != nil || !parsed.silent || parsed.OutputID != out {
		t.Fatalf("getParsed = (%+v, %v), want silent=true out=%x", parsed, err, out)
	}

	snap, err := c.ScanUsage(ScanOptions{})
	if err != nil {
		t.Fatalf("ScanUsage: %v", err)
	}
	if !snap.Complete || snap.IncompleteEntries != 0 {
		t.Fatalf("Complete=%v IncompleteEntries=%d errors=%v, want true / 0", snap.Complete, snap.IncompleteEntries, snap.ScanErrors)
	}
	if snap.Actions.Files != 1 || snap.Payloads.Files != 1 || snap.Payloads.LogicalBytes != int64(len(data)) {
		t.Fatalf("Actions=%+v Payloads=%+v, want 1 / 1 (%d bytes)", snap.Actions, snap.Payloads, len(data))
	}
	if snap.MissingTargets != 0 || snap.UnreferencedPayloads != 0 {
		t.Fatalf("MissingTargets=%d UnreferencedPayloads=%d, want 0 / 0", snap.MissingTargets, snap.UnreferencedPayloads)
	}
}

func TestScanDiskCacheAdmissionAndLoweredClassification(t *testing.T) {
	dir := t.TempDir()
	var key ActionID
	var out OutputID
	key[0], key[HashSize-1] = 0x1a, 0x01
	out[0], out[HashSize-1] = 0x2b, 0x02
	keyHex := fmt.Sprintf("%x", key)
	outHex := fmt.Sprintf("%x", out)
	loweredHash := strings.Repeat("a", 64)

	control := []string{
		optionalBudgetLockName,
		filepath.Join(optionalOutputLockDirName, "00"),
		filepath.Join(optionalOutputLockDirName, "ff"),
		filepath.Join(optionalPendingDirName, fmt.Sprintf("%s-%s-1024-%d-%d-%s", keyHex, outHex, entrySize, optionalCopyArchive, optionalCommittedToken)),
		filepath.Join(optionalPendingDirName, fmt.Sprintf("%s-%s-0-%d-%d-1234.987654", keyHex, unknownOutputTag, entrySize, optionalCopyExecutable)),
		filepath.Join("logos-lowered", ".lock"),
	}
	unclassified := []string{
		filepath.Join(optionalOutputLockDirName, "ZZ"),
		filepath.Join(optionalOutputLockDirName, "notes.tmp"),
		filepath.Join(optionalOutputLockDirName, "sub", "lock"),
		filepath.Join(optionalPendingDirName, "manifest.json"),
		filepath.Join(optionalPendingDirName, fmt.Sprintf("%s-%s-0-0-%d-%s", keyHex, outHex, optionalCopyArchive, optionalCommittedToken)),
		filepath.Join(optionalPendingDirName, fmt.Sprintf("%s-%s-10-%d-9-%s", keyHex, outHex, entrySize, optionalCommittedToken)),
		filepath.Join(optionalPendingDirName, fmt.Sprintf("%s-%s-10-%d-%d-0.123", keyHex, outHex, entrySize, optionalCopyArchive)),
		filepath.Join(optionalPendingDirName, fmt.Sprintf("%s-%s-10-%d-%d-%s", strings.ToUpper(keyHex), outHex, entrySize, optionalCopyArchive, optionalCommittedToken)),
		filepath.Join(optionalPendingDirName, "sub", "marker"),
		filepath.Join("logos-lowered", loweredHash, "example.go"),
		filepath.Join("logos-lowered", loweredHash, ".tmp-12345"),
		filepath.Join("logos-lowered", "notes.tmp"),
	}

	for i, rel := range append(append([]string(nil), control...), unclassified...) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(fmt.Sprintf("item-%d", i)), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	snap, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanDiskCache: %v", err)
	}
	if !snap.Complete {
		t.Fatalf("expected Complete=true, got errors=%v", snap.ScanErrors)
	}
	if snap.Control.Files != int64(len(control)) {
		t.Fatalf("Control.Files = %d, want %d", snap.Control.Files, len(control))
	}
	if snap.Unclassified.Files != int64(len(unclassified)) || snap.Unmanaged.Files != int64(len(unclassified)) {
		t.Fatalf("Unclassified=%d Unmanaged=%d, want %d / %d", snap.Unclassified.Files, snap.Unmanaged.Files, len(unclassified), len(unclassified))
	}
	if snap.Managed.Files != 0 {
		t.Fatalf("Managed.Files = %d, want 0 (logos-lowered sources stay outside hex-shard Managed budget)", snap.Managed.Files)
	}
}
