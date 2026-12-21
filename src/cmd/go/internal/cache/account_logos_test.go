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
	// README, 00/notes.tmp, and the 0-byte evict.lock created by Put.
	if snap.Unclassified.Files != 3 || snap.Unclassified.LogicalBytes != int64(len(readmeData)+len(unknownData)) {
		t.Fatalf("Unclassified = %+v, want 3 files / %d bytes", snap.Unclassified, len(readmeData)+len(unknownData))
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

	// Verify mtime was NOT refreshed by ScanUsage.
	info, err := os.Stat(a1Path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(oldTime) {
		t.Fatalf("ScanUsage refreshed mtime: got %v, want %v", info.ModTime(), oldTime)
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

	// Writer goroutine.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			payload := []byte(fmt.Sprintf("payload-%d", i))
			_, _, _ = c.Put(dummyID(100+i), bytes.NewReader(payload))
		}
		close(stop)
	}()

	// Scanner goroutine.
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

	// Trimmer goroutine.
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
	// Only the 0-byte evict.lock created by Put should appear in Unclassified;
	// the hard link itself must be deduplicated against the managed payload.
	if before.Unclassified.Files != 1 || before.Unclassified.LogicalBytes != 0 {
		t.Fatalf("before Unclassified = %+v, want 1 file / 0 bytes (evict.lock only)", before.Unclassified)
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

			snap, err := ScanDiskCache(dir, ScanOptions{ManagedOnly: true})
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

func TestScanDiskCacheMisplacedShardEntries(t *testing.T) {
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
	targetOut[HashSize-1] = 0x02

	if err := c.putIndexEntry(actionID, targetOut, 16, true); err != nil {
		t.Fatal(err)
	}

	// Place the output payload in the wrong shard ("00" instead of "01").
	wrongOutPath := filepath.Join(dir, "00", fmt.Sprintf("%x-d", targetOut))
	wrongOutData := []byte("misplaced-output")
	if err := os.WriteFile(wrongOutPath, wrongOutData, 0o666); err != nil {
		t.Fatal(err)
	}

	// Also place an action-shaped file in the wrong shard ("00" instead of "02").
	var wrongActionID ActionID
	wrongActionID[0] = 0x02
	wrongActionID[HashSize-1] = 0x03
	wrongActionPath := filepath.Join(dir, "00", fmt.Sprintf("%x-a", wrongActionID))
	if err := os.WriteFile(wrongActionPath, []byte("bad"), 0o666); err != nil {
		t.Fatal(err)
	}

	full, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanDiskCache full: %v", err)
	}
	if !full.Complete {
		t.Fatalf("expected Complete=true, got errors=%v", full.ScanErrors)
	}
	if full.MissingTargets != 1 {
		t.Fatalf("MissingTargets = %d, want 1 (misplaced output must not count as present)", full.MissingTargets)
	}
	if full.MisplacedEntries != 2 {
		t.Fatalf("MisplacedEntries = %d, want 2", full.MisplacedEntries)
	}
	if full.Payloads.Files != 0 || full.Actions.Files != 1 {
		t.Fatalf("Payloads.Files=%d Actions.Files=%d, want 0 / 1", full.Payloads.Files, full.Actions.Files)
	}
	if full.Unclassified.Files != 2 {
		t.Fatalf("Unclassified.Files = %d, want 2", full.Unclassified.Files)
	}

	managed, err := ScanDiskCache(dir, ScanOptions{ManagedOnly: true})
	if err != nil {
		t.Fatalf("ScanDiskCache ManagedOnly: %v", err)
	}
	if managed.MissingTargets != 1 || managed.MisplacedEntries != 2 || managed.Payloads.Files != 0 {
		t.Fatalf("ManagedOnly = MissingTargets:%d Misplaced:%d Payloads:%d, want 1 / 2 / 0",
			managed.MissingTargets, managed.MisplacedEntries, managed.Payloads.Files)
	}
}
