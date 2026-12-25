// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"fmt"
	"internal/testenv"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestScanDiskCacheNonexistentStaysAbsent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	s, err := ScanDiskCache(root, ScanOptions{})
	if err == nil || s.Complete || s.CanAuthorizeEviction() {
		t.Errorf("scan of missing root = %+v, %v; want error and unusable snapshot", s, err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("Lstat after scan = %v, want nonexistent root", err)
	}
}

func checkStoredFiles(t *testing.T, name string, got UsageCounts, paths ...string) {
	t.Helper()
	var logical, allocated int64
	var estimated bool
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		logical += info.Size()
		sys := reflect.Indirect(reflect.ValueOf(info.Sys()))
		if sys.Kind() == reflect.Struct {
			if blocks := sys.FieldByName("Blocks"); blocks.IsValid() {
				allocated += blocks.Convert(reflect.TypeFor[int64]()).Int() * 512
				continue
			}
		}
		allocated += info.Size()
		estimated = true
	}
	if got.Files != int64(len(paths)) || got.LogicalBytes != logical || got.AllocatedBytes != allocated || got.AllocatedEstimated != estimated {
		t.Errorf("%s = %+v, want %d files, %d logical and %d allocated bytes (estimated=%t)", name, got, len(paths), logical, allocated, estimated)
	}
}

func TestScanDiskCacheInventory(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(id int, data string) string {
		t.Helper()
		out, _, err := c.Put(dummyID(id), strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return c.fileName(out, "d")
	}
	shared := put(1, "shared payload")
	if put(2, "shared payload") != shared {
		t.Fatal("fixture did not share an output")
	}
	empty := put(3, "")
	out, _, err := c.PutExecutable(dummyID(4), "tool", strings.NewReader("executable"))
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(c.fileName(out, "d"), "tool")
	if err := c.putIndexEntry(dummyID(6), dummyID(99), 42, true); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for i := 1; i <= 6; i++ {
		actions = append(actions, c.fileName(dummyID(i), "a"))
	}
	orphan := c.fileName(dummyID(88), "d")
	seed := filepath.Join(c.FuzzDir(), "pkg", "corpus")
	if err := os.MkdirAll(filepath.Dir(seed), 0777); err != nil {
		t.Fatal(err)
	}
	trim := filepath.Join(dir, "trim.txt")
	notes := filepath.Join(dir, "00", "notes.tmp")
	for path, data := range map[string]string{
		actions[4]: "v1 truncated",
		orphan:     "orphan",
		seed:       "fuzz seed",
		trim:       "1000000000",
		notes:      "not cache data",
	} {
		if err := os.WriteFile(path, []byte(data), 0666); err != nil {
			t.Fatal(err)
		}
	}

	old := time.Unix(1000000000, 0)
	for _, path := range []string{actions[0], shared, empty, filepath.Dir(tool), tool, trim} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	type state struct {
		mode  fs.FileMode
		mtime time.Time
		data  string
	}
	tree := func() map[string]state {
		files := make(map[string]state)
		err := filepath.Walk(dir, func(path string, info fs.FileInfo, err error) error {
			if err != nil {
				return err
			}
			var data []byte
			if info.Mode().IsRegular() {
				data, err = os.ReadFile(path)
				if err != nil {
					return err
				}
			}
			files[path] = state{info.Mode(), info.ModTime(), string(data)}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := tree()
	now := time.Unix(1700000000, 0)
	s, err := c.ScanUsage(ScanOptions{
		Now:         func() time.Time { return now },
		IsProtected: func(path string, _ fs.FileInfo) bool { return path == tool || path == seed || path == trim },
	})
	after := tree()
	for path, want := range before {
		if got, ok := after[path]; !ok || got != want {
			t.Errorf("scan changed %s: %+v -> %+v (present=%t)", path, want, got, ok)
		}
		delete(after, path)
	}
	if len(after) != 0 {
		t.Errorf("scan created entries: %v", after)
	}
	if err != nil || !s.Complete || !s.CanAuthorizeEviction() || len(s.ScanErrors) != 0 || s.Root != dir || !s.ScannedAt.Equal(now) {
		t.Fatalf("expected complete scan of %s at %v, got %+v, %v", dir, now, s, err)
	}
	if s.IncompleteEntries != 1 || s.MissingTargets != 1 || s.UnreferencedPayloads != 1 || s.MisplacedEntries != 0 || s.HardLinksDeduplicated != 0 {
		t.Errorf("want one truncated action, one missing target, one orphan, zero misplaced and no hard links: %+v", s)
	}

	checkStoredFiles(t, "Actions", s.Actions, actions...)
	checkStoredFiles(t, "Payloads", s.Payloads, shared, empty, orphan)
	checkStoredFiles(t, "Executables", s.Executables, tool)
	checkStoredFiles(t, "Fuzz", s.Fuzz, seed)
	checkStoredFiles(t, "Control", s.Control, trim)
	checkStoredFiles(t, "Unclassified", s.Unclassified, notes)
	checkStoredFiles(t, "Managed", s.Managed, append(actions, shared, empty, orphan, tool)...)
	checkStoredFiles(t, "Protected", s.Protected, tool)
	checkStoredFiles(t, "Unmanaged", s.Unmanaged, seed, notes)
}

func TestScanDiskCacheWrongShard(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{1, 2} {
		if err := c.putIndexEntry(dummyID(id), dummyID(id+10), 3, true); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c.fileName(dummyID(id+10), "d"), []byte("abc"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{c.fileName(dummyID(1), "a"), c.fileName(dummyID(12), "d")} {
		if err := os.Rename(path, filepath.Join(dir, "00", filepath.Base(path))); err != nil {
			t.Fatal(err)
		}
	}
	s, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil || !s.Complete || s.Actions.Files != 1 || s.Payloads.Files != 1 || s.Managed.Files != 2 ||
		s.Unclassified.Files != 2 || s.Unmanaged.Files != 2 || s.Control.Files != 0 ||
		s.MisplacedEntries != 2 || s.MissingTargets != 1 || s.UnreferencedPayloads != 1 || s.IncompleteEntries != 0 {
		t.Fatalf("wrong-shard files must increment MisplacedEntries and neither supply nor reference outputs: %+v, %v", s, err)
	}
}

func TestScanDiskCacheControlSelectiveSubentries(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	keyHex := fmt.Sprintf("%x", ActionID{0xab, 0x07})
	upperKeyHex := strings.ToUpper(fmt.Sprintf("%x", ActionID{0xcd, 0x07}))
	outHex := fmt.Sprintf("%x", OutputID{0xef, 0x08})
	claimKey := dummyID(9)
	claimShard := fmt.Sprintf("%02x", claimKey[0])
	wrongShard := "ff"
	if claimShard == wrongShard {
		wrongShard = "fe"
	}

	controlFiles := []string{
		filepath.Join(dir, "trim.txt"),
		filepath.Join(dir, "testexpire.txt"),
		filepath.Join(dir, "log.txt"),
		filepath.Join(dir, sweepStateName),
		filepath.Join(dir, sweepStateName+".lock"),
		filepath.Join(dir, optionalBudgetLockName),
		filepath.Join(dir, sweepActiveDirName, "12345.lease"),
		filepath.Join(dir, optionalOutputLockDirName, "0a"),
		filepath.Join(dir, optionalHistoryDirName, keyHex),
		filepath.Join(dir, optionalPendingDirName, fmt.Sprintf("%s-%s-64-136-0-committed", keyHex, outHex)),
		filepath.Join(dir, optionalPendingDirName, fmt.Sprintf("%s-x-1024-136-2-committed", keyHex)),
		filepath.Join(dir, optionalPendingDirName, fmt.Sprintf("%s-x-512-136-1-4242.tmp", keyHex)),
		filepath.Join(dir, "logos-lowered", ".lock"),
		filepath.Join(dir, claimShard, fmt.Sprintf("build-%x-a", claimKey)),
	}
	unclassifiedFiles := []string{
		filepath.Join(dir, "README"),
		filepath.Join(dir, "logos-lowered", keyHex, "lowered.go"),
		filepath.Join(dir, sweepActiveDirName, "stray"),
		filepath.Join(dir, optionalOutputLockDirName, "0B"),
		filepath.Join(dir, optionalHistoryDirName, upperKeyHex),
		filepath.Join(dir, optionalPendingDirName, "malformed-marker"),
		filepath.Join(dir, wrongShard, fmt.Sprintf("build-%x-a", claimKey)),
	}
	for i, path := range controlFiles {
		if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(fmt.Sprintf("ctrl-%d", i)), 0666); err != nil {
			t.Fatal(err)
		}
	}
	for i, path := range unclassifiedFiles {
		if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(fmt.Sprintf("unclass-%d", i)), 0666); err != nil {
			t.Fatal(err)
		}
	}
	// A directory bearing a reserved control file name must stay Unclassified.
	if err := os.MkdirAll(filepath.Join(dir, "trim.txt.lock", "nested"), 0777); err != nil {
		t.Fatal(err)
	}
	dirReservedChild := filepath.Join(dir, "trim.txt.lock", "nested", "file")
	if err := os.WriteFile(dirReservedChild, []byte("nested"), 0666); err != nil {
		t.Fatal(err)
	}
	unclassifiedFiles = append(unclassifiedFiles, dirReservedChild)

	s, err := c.ScanUsage(ScanOptions{})
	if err != nil || !s.Complete || !s.CanAuthorizeEviction() {
		t.Fatalf("ScanUsage = %+v, %v; want complete snapshot", s, err)
	}
	checkStoredFiles(t, "Control", s.Control, controlFiles...)
	checkStoredFiles(t, "Unclassified", s.Unclassified, unclassifiedFiles...)
	checkStoredFiles(t, "Unmanaged", s.Unmanaged, unclassifiedFiles...)
	checkStoredFiles(t, "Managed", s.Managed)
}

func TestExecutableEntryCanonicalShardOnly(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := dummyID(4)
	validDir := c.fileName(out, "d")
	validChild := filepath.Join(validDir, "tool")
	if got, ok := c.executableEntry(validChild); !ok || got != validDir {
		t.Fatalf("executableEntry(%q) = %q, %t; want %q, true", validChild, got, ok, validDir)
	}
	for _, bad := range []string{
		filepath.Join(c.dir, "00", filepath.Base(validDir), "tool"),
		filepath.Join(c.dir, "logos-lowered", "abc-d", "tool"),
		filepath.Join(validDir, "nested", "tool"),
		validDir,
	} {
		if got, ok := c.executableEntry(bad); ok {
			t.Errorf("executableEntry(%q) = %q, true; want false", bad, got)
		}
	}
}

func TestScanDiskCacheMalformedExecutable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
	}{
		{"empty", nil},
		{"multiple", []string{"tool", "other"}},
		{"nested", []string{"sub/tool"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			out := dummyID(42)
			if err := c.putIndexEntry(dummyID(1), out, 1, true); err != nil {
				t.Fatal(err)
			}
			dir := c.fileName(out, "d")
			if err := os.Mkdir(dir, 0777); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("x"), 0666); err != nil {
					t.Fatal(err)
				}
			}
			s, err := c.ScanUsage(ScanOptions{})
			n := int64(len(tc.files))
			if err != nil || !s.Complete || len(s.ScanErrors) != 0 || s.IncompleteEntries != 1 || s.MissingTargets != 1 ||
				s.Executables.Files != n || s.Executables.LogicalBytes != n {
				t.Fatalf("want %d stored bytes but no resolvable executable: %+v, %v", n, s, err)
			}
		})
	}
}

func TestScanDiskCacheProtectionMatchesTrimForExecutables(t *testing.T) {
	previous := DebugTest
	defer func() { DebugTest = previous }()
	DebugTest = true
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1700000000, 0)
	c.now = func() time.Time { return start }
	put := func(id int, data string) (OutputID, string, string) {
		t.Helper()
		out, _, err := c.PutExecutable(dummyID(id), "tool", strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		dir := c.fileName(out, "d")
		return out, dir, filepath.Join(dir, "tool")
	}
	usedOut, usedDir, usedTool := put(1, "executable reused after five days")
	_, staleDir, staleTool := put(2, "stale")
	old := start.Add(-10 * 24 * time.Hour)
	for path, mtime := range map[string]time.Time{usedTool: old, staleTool: start} {
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{usedDir, staleDir} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.OutputFile(usedOut); got != usedTool {
		t.Fatalf("OutputFile = %q, want %q", got, usedTool)
	}
	mtime := func(path string) time.Time {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime()
	}
	if !mtime(usedDir).Equal(start) || !mtime(usedTool).Equal(old) || !mtime(staleDir).Equal(old) || !mtime(staleTool).Equal(start) {
		t.Fatal("fixture needs a refreshed directory holding an old file and an old directory holding a fresh file")
	}

	cutoff := start.Add(-trimLimit - mtimeInterval)
	c.reportUsage(start, cutoff)
	before, ok := c.LastUsageSnapshot()
	if !ok || !before.Complete || before.Executables.Files != 2 {
		t.Fatalf("debug report before Trim = %+v (published=%t), want both executables", before, ok)
	}
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(usedTool); err != nil {
		t.Fatalf("Trim removed the executable refreshed by OutputFile: %v", err)
	}
	if _, err := os.Lstat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("Trim kept the old executable entry holding a fresh file: %v", err)
	}
	after, err := ScanDiskCache(c.dir, ScanOptions{})
	if err != nil || !after.Complete || after.Executables.Files != 1 {
		t.Fatalf("scan after Trim = %+v, %v", after, err)
	}
	if before.Protected != after.Managed {
		t.Errorf("Protected before Trim = %+v, want the managed files Trim kept: %+v", before.Protected, after.Managed)
	}
	report, ok := c.LastUsageSnapshot()
	if !ok || !report.Complete || report.Protected != report.Managed || report.Managed != after.Managed {
		t.Errorf("debug Trim report = %+v (published=%t), want every surviving managed file protected: %+v", report, ok, after.Managed)
	}
}

func TestScanDiskCacheMisplacedTypesAndProtectedScope(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := dummyID(7)
	wrongActionID := dummyID(6)
	wrongShard := "00"
	for i := 0; wrongShard == fmt.Sprintf("%02x", out[0]) || wrongShard == fmt.Sprintf("%02x", wrongActionID[0]) ||
		wrongShard == fmt.Sprintf("%02x", dummyID(8)[0]) || wrongShard == fmt.Sprintf("%02x", dummyID(9)[0]); i++ {
		wrongShard = fmt.Sprintf("%02x", i+1)
	}
	wrongAction := filepath.Join(dir, wrongShard, fmt.Sprintf("%x-a", wrongActionID))
	wrongPayload := filepath.Join(dir, wrongShard, fmt.Sprintf("%x-d", out))
	wrongActionDir := filepath.Join(dir, wrongShard, fmt.Sprintf("%x-a", dummyID(8)))
	wrongActionDirFile := filepath.Join(wrongActionDir, "nested")
	wrongExecDir := filepath.Join(dir, wrongShard, fmt.Sprintf("%x-d", dummyID(9)))
	wrongExecFile := filepath.Join(wrongExecDir, "tool")

	actionID := ActionID(dummyID(1))
	payloadID := OutputID(dummyID(2))
	if err := c.putIndexEntry(actionID, payloadID, 4, true); err != nil {
		t.Fatal(err)
	}
	action := c.fileName(actionID, "a")
	payload := c.fileName(payloadID, "d")
	if err := os.WriteFile(payload, []byte("data"), 0666); err != nil {
		t.Fatal(err)
	}
	toolOut, _, err := c.PutExecutable(dummyID(3), "tool", strings.NewReader("exec"))
	if err != nil {
		t.Fatal(err)
	}
	toolAction := c.fileName(dummyID(3), "a")
	tool := filepath.Join(c.fileName(toolOut, "d"), "tool")
	seed := filepath.Join(c.FuzzDir(), "pkg", "seed")
	trim := filepath.Join(dir, "trim.txt")
	lease := filepath.Join(dir, sweepActiveDirName, "12345.lease")
	readme := filepath.Join(dir, "README")

	for _, path := range []string{wrongAction, wrongPayload, wrongActionDirFile, wrongExecFile, seed, trim, lease, readme} {
		if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0666); err != nil {
			t.Fatal(err)
		}
	}

	managed := map[string]bool{
		action:     true,
		payload:    true,
		toolAction: true,
		tool:       true,
	}
	var called []string
	s, err := ScanDiskCache(dir, ScanOptions{
		IsProtected: func(path string, _ fs.FileInfo) bool {
			called = append(called, path)
			return true
		},
	})
	if err != nil || !s.Complete || len(s.ScanErrors) != 0 {
		t.Fatalf("ScanDiskCache = %+v, %v; want complete scan", s, err)
	}
	if s.MisplacedEntries != 3 {
		t.Fatalf("MisplacedEntries = %d, want 3 (wrong-shard -a file, -d file, and -d dir, not -a dir): %+v", s.MisplacedEntries, s)
	}
	for _, path := range called {
		if !managed[path] {
			t.Errorf("IsProtected called for non-managed path %s", path)
		}
	}
	if len(called) != len(managed) {
		t.Errorf("IsProtected called %d times (%v), want %d managed files", len(called), called, len(managed))
	}
	checkStoredFiles(t, "Protected", s.Protected, action, payload, toolAction, tool)

	t.Run("symlink", func(t *testing.T) {
		testenv.MustHaveSymlink(t)
		linkDir := t.TempDir()
		lc, err := Open(linkDir)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(target, []byte("t"), 0666); err != nil {
			t.Fatal(err)
		}
		id := dummyID(10)
		shard := "00"
		if fmt.Sprintf("%02x", id[0]) == shard {
			shard = "01"
		}
		if err := os.MkdirAll(filepath.Join(linkDir, shard), 0777); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"-a", "-d"} {
			if err := os.Symlink(target, filepath.Join(linkDir, shard, fmt.Sprintf("%x%s", id, suffix))); err != nil {
				t.Fatal(err)
			}
		}
		ls, err := lc.ScanUsage(ScanOptions{})
		if err != nil || !ls.Complete || len(ls.ScanErrors) != 0 || ls.MisplacedEntries != 0 || ls.SymlinksSkipped != 2 {
			t.Fatalf("wrong-shard symlinks = (%+v, %v); want Complete=true ScanErrors=0 Misplaced=0 SymlinksSkipped=2", ls, err)
		}
	})
}

func TestOptionalMarkerNameStrictValidation(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	keyHex := fmt.Sprintf("%x", ActionID{0xab, 0x07})
	upperKeyHex := strings.ToUpper(fmt.Sprintf("%x", ActionID{0xcd, 0x07}))
	outHex := fmt.Sprintf("%x", OutputID{0xef, 0x08})
	upperOutHex := strings.ToUpper(fmt.Sprintf("%x", OutputID{0xde, 0x08}))

	badMarkers := []string{
		fmt.Sprintf("%s-%s-+10-136-0-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-010-136-0-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-64-00-0-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-64-+0-0-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-64--0-0-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-64-136-01-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-64-136-+0-committed", keyHex, outHex),
		fmt.Sprintf("%s-%s-64-136-0-committed", upperKeyHex, outHex),
		fmt.Sprintf("%s-%s-64-136-0-committed", keyHex, upperOutHex),
		fmt.Sprintf("%s-%s-64-136-0-", keyHex, outHex),
	}
	badScanOnly := []string{
		fmt.Sprintf("%s-x-512-136-1-+4242.tmp", keyHex),
		fmt.Sprintf("%s-x-512-136-1-04242.tmp", keyHex),
		fmt.Sprintf("%s-x-512-136-1-0.tmp", keyHex),
		fmt.Sprintf("%s-x-512-136-1--1.tmp", keyHex),
		fmt.Sprintf("%s-x-512-136-1-123", keyHex),
		fmt.Sprintf("%s-x-512-136-1-123.", keyHex),
		fmt.Sprintf("%s-x-512-136-1-.tmp", keyHex),
	}
	badActive := []string{
		"+123.lease",
		"0123.lease",
		"0.lease",
		"-1.lease",
		"123",
		"123.",
		".lease",
	}
	var unclassified []string
	pendingDir := filepath.Join(dir, optionalPendingDirName)
	for _, name := range append(append([]string(nil), badMarkers...), badScanOnly...) {
		if runtime.GOOS == "windows" && strings.HasSuffix(name, ".") {
			continue
		}
		p := filepath.Join(pendingDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0666); err != nil {
			t.Fatal(err)
		}
		unclassified = append(unclassified, p)
	}
	activeDir := filepath.Join(dir, sweepActiveDirName)
	for _, name := range badActive {
		if runtime.GOOS == "windows" && strings.HasSuffix(name, ".") {
			continue
		}
		p := filepath.Join(activeDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0666); err != nil {
			t.Fatal(err)
		}
		unclassified = append(unclassified, p)
	}
	s, err := c.ScanUsage(ScanOptions{})
	if err != nil || !s.Complete || s.Control.Files != 0 {
		t.Fatalf("ScanUsage = %+v, %v; want complete scan with no Control files", s, err)
	}
	checkStoredFiles(t, "Unclassified", s.Unclassified, unclassified...)

	for _, name := range badMarkers {
		if _, _, err := parseOptionalMarkerName(name); err == nil {
			t.Errorf("parseOptionalMarkerName(%q) succeeded, want error", name)
		}
	}
	for _, name := range badScanOnly {
		if isCanonicalOptionalMarkerName(name) {
			t.Errorf("isCanonicalOptionalMarkerName(%q) = true, want false", name)
		}
	}
	for _, name := range badActive {
		if isPIDTokenFileName(name) {
			t.Errorf("isPIDTokenFileName(%q) = true, want false", name)
		}
	}
	// readOptionalMarker must continue accepting non-PID owner tokens such as "stale.1".
	staleDir := filepath.Join(t.TempDir(), optionalPendingDirName)
	if err := os.MkdirAll(staleDir, 0777); err != nil {
		t.Fatal(err)
	}
	staleName := optionalMarker{key: ActionID{0xab, 0x07}, tag: unknownOutputTag, payload: 31, index: entrySize}.name("stale.1")
	stalePath := filepath.Join(staleDir, staleName)
	if err := os.WriteFile(stalePath, nil, 0666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * optionalPendingTTL)
	if err := os.Chtimes(stalePath, old, old); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(staleDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("ReadDir(%s) = %v, %v", staleDir, entries, err)
	}
	if _, live, err := readOptionalMarker(staleDir, entries[0]); err != nil || live {
		t.Fatalf("readOptionalMarker(%q) = live=%t err=%v; want live=false err=nil", staleName, live, err)
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("stale marker stat err=%v, want not exist", err)
	}
	// Non-canonical PID tokens matching the current live PID must still expire as owner-gone.
	selfPID := strconv.Itoa(os.Getpid())
	for _, badToken := range []string{"+" + selfPID + ".tmp", "0" + selfPID + ".tmp", selfPID + ".", selfPID} {
		if !optionalOwnerGone(badToken) {
			t.Errorf("optionalOwnerGone(%q) = false for non-canonical live-PID token, want true", badToken)
		}
	}
	if optionalOwnerGone(selfPID + ".tmp") {
		t.Errorf("optionalOwnerGone(%q) = true for canonical current-PID token, want false", selfPID+".tmp")
	}
	nonCanonicalLiveName := optionalMarker{key: ActionID{0xab, 0x07}, tag: unknownOutputTag, payload: 31, index: entrySize}.name("0" + selfPID + ".tmp")
	nonCanonicalLivePath := filepath.Join(staleDir, nonCanonicalLiveName)
	if err := os.WriteFile(nonCanonicalLivePath, nil, 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(nonCanonicalLivePath, old, old); err != nil {
		t.Fatal(err)
	}
	entries, err = os.ReadDir(staleDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("ReadDir(%s) = %v, %v", staleDir, entries, err)
	}
	if _, live, err := readOptionalMarker(staleDir, entries[0]); err != nil || live {
		t.Fatalf("readOptionalMarker(%q) = live=%t err=%v; want live=false err=nil", nonCanonicalLiveName, live, err)
	}
	if _, err := os.Stat(nonCanonicalLivePath); !os.IsNotExist(err) {
		t.Fatalf("non-canonical live-PID marker stat err=%v, want not exist", err)
	}
}
