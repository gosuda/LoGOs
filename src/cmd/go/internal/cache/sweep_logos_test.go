// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"crypto/sha256"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	sweepPayload = 1024
	sweepUnit    = int64(sweepPayload + entrySize)
)

var sweepEpoch = time.Unix(1_700_000_000, 0)

func logicalSize(m fileMeasurement) int64 { return m.logical }

func logicalManaged(dir string) optionalMeasure {
	return func(visit func(string, int64)) error {
		return listManagedFiles(dir, func(f managedFile) { visit(f.path, f.size.logical) })
	}
}

func sweepCommand(t *testing.T, dir string, at time.Time, budget int64) *DiskCache {
	t.Helper()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return at }
	if err := c.enableReuseSweep(budget); err != nil {
		t.Fatal(err)
	}
	c.sweep.size = logicalSize
	return c
}

func sweepData(key byte) []byte {
	return bytes.Repeat([]byte{key}, sweepPayload)
}

func sweepPut(t *testing.T, c *DiskCache, key byte, data []byte) {
	t.Helper()
	if _, _, err := c.Put(admissionKey(key), bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}

func sweepWrite(t *testing.T, dir string, at time.Time, keys ...byte) {
	t.Helper()
	for i, key := range keys {
		c := sweepCommand(t, dir, at.Add(time.Duration(i)*time.Minute), math.MaxInt64)
		sweepPut(t, c, key, sweepData(key))
		c.releaseSweepLease()
	}
}

func sweepUse(t *testing.T, c *DiskCache, keys ...byte) {
	t.Helper()
	for _, key := range keys {
		if _, _, err := GetFile(c, admissionKey(key)); err != nil {
			t.Fatalf("GetFile(%d): %v", key, err)
		}
	}
}

func sweepRun(t *testing.T, dir string, at time.Time, budget int64) (sweepReport, bool) {
	t.Helper()
	c := sweepCommand(t, dir, at, budget)
	defer c.releaseSweepLease()
	return c.sweepDue()
}

func survivors(t *testing.T, dir string, keys ...byte) []byte {
	t.Helper()
	c := &DiskCache{dir: dir}
	var got []byte
	for _, key := range keys {
		_, actionErr := os.Stat(c.fileName(admissionKey(key), "a"))
		_, payloadErr := os.Stat(c.fileName(sha256.Sum256(sweepData(key)), "d"))
		if (actionErr == nil) != (payloadErr == nil) {
			t.Errorf("key %d is half removed: action %v, payload %v", key, actionErr, payloadErr)
		}
		if actionErr == nil && payloadErr == nil {
			got = append(got, key)
		}
	}
	return got
}

func managedCount(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	if err := listManagedFiles(dir, func(managedFile) { n++ }); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSweepReclaimsOneUseBeforeReused(t *testing.T) {
	dir := t.TempDir()
	sweepWrite(t, dir, sweepEpoch, 1, 2, 3, 4)
	c := sweepCommand(t, dir, sweepEpoch.Add(2*time.Hour), math.MaxInt64)
	sweepUse(t, c, 1, 2, 3, 4)
	c.releaseSweepLease()
	sweepWrite(t, dir, sweepEpoch.Add(3*time.Hour), 5, 6, 7, 8)

	foreign := []string{
		filepath.Join(dir, "fuzz", "corpus"),
		filepath.Join(dir, "00", "notes.txt"),
		filepath.Join(dir, "README"),
	}
	for _, path := range foreign {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, 64<<10), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, sweepEpoch, sweepEpoch); err != nil {
			t.Fatal(err)
		}
	}

	report, ran := sweepRun(t, dir, sweepEpoch.Add(40*time.Hour), sweepUnit*17/2)
	if want := (sweepReport{Used: 8 * sweepUnit, Reclaimed: 2 * sweepUnit, Removed: 2}); !ran || report != want {
		t.Fatalf("sweep = %+v, %t; want %+v", report, ran, want)
	}
	if got, want := survivors(t, dir, 1, 2, 3, 4, 5, 6, 7, 8), []byte{1, 2, 3, 4, 7, 8}; !slices.Equal(got, want) {
		t.Fatalf("survivors = %v, want %v", got, want)
	}

	report, ran = sweepRun(t, dir, sweepEpoch.Add(42*time.Hour), 4*sweepUnit)
	if !ran || report.Removed != 3 {
		t.Fatalf("second sweep = %+v, %t; want 3 removals", report, ran)
	}
	if got := survivors(t, dir, 7, 8); len(got) != 0 {
		t.Errorf("one-use survivors = %v, want none", got)
	}
	if got := survivors(t, dir, 1, 2, 3, 4); len(got) != 3 {
		t.Errorf("reused survivors = %v, want three", got)
	}
	for _, path := range foreign {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("unmanaged file removed: %v", err)
		}
	}
}

func TestSweepKeepsSharedPayloadWhileOneReferenceIsFresh(t *testing.T) {
	dir := t.TempDir()
	sweepWrite(t, dir, sweepEpoch, 1, 2)
	c := sweepCommand(t, dir, sweepEpoch.Add(30*time.Hour), math.MaxInt64)
	sweepPut(t, c, 3, sweepData(1))
	c.releaseSweepLease()

	report, ran := sweepRun(t, dir, sweepEpoch.Add(31*time.Hour), 1)
	if !ran || report.Removed != 1 {
		t.Fatalf("sweep = %+v, %t; want one removal", report, ran)
	}
	if got, want := survivors(t, dir, 1, 2), []byte{1}; !slices.Equal(got, want) {
		t.Fatalf("survivors = %v, want %v", got, want)
	}
	reader := &DiskCache{dir: dir, now: func() time.Time { return sweepEpoch.Add(31 * time.Hour) }}
	for _, key := range []byte{1, 3} {
		if data, _, err := GetBytes(reader, admissionKey(key)); err != nil || !bytes.Equal(data, sweepData(1)) {
			t.Errorf("GetBytes(%d) after sweep: %v", key, err)
		}
	}
}

func TestSweepRemovesCachedExecutable(t *testing.T) {
	dir := t.TempDir()
	c := sweepCommand(t, dir, sweepEpoch, math.MaxInt64)
	out, _, err := c.PutExecutable(admissionKey(1), "a.out", bytes.NewReader(sweepData(1)))
	if err != nil {
		t.Fatal(err)
	}
	c.releaseSweepLease()
	if err := os.Chtimes(c.fileName(out, "d"), sweepEpoch, sweepEpoch); err != nil {
		t.Fatal(err)
	}

	if report, ran := sweepRun(t, dir, sweepEpoch.Add(40*time.Hour), 1); !ran || report.Removed != 1 {
		t.Fatalf("sweep = %+v, %t; want one removal", report, ran)
	}
	if _, err := os.Stat(c.fileName(out, "d")); !os.IsNotExist(err) {
		t.Errorf("executable directory survived: %v", err)
	}
	if n := managedCount(t, dir); n != 0 {
		t.Errorf("%d managed files remain", n)
	}
}

func TestSweepProtectsSingleLargeBuild(t *testing.T) {
	dir := t.TempDir()
	keys := []byte{1, 2, 3, 4, 5, 6}
	sweepWrite(t, dir, sweepEpoch, keys...)

	at := sweepEpoch.Add(time.Hour)
	c := sweepCommand(t, dir, at, 2*sweepUnit)
	defer c.releaseSweepLease()
	report, ran := c.sweepDue()
	if want := (sweepReport{Used: 6 * sweepUnit, Protected: 6 * sweepUnit}); !ran || report != want {
		t.Fatalf("sweep = %+v, %t; want %+v", report, ran, want)
	}
	if report, ran := sweepRun(t, dir, at.Add(5*time.Minute), 2*sweepUnit); ran {
		t.Errorf("sweep after a fruitless scan did not back off: %+v", report)
	}

	if !c.configureOptionalBudgetTrial(2*sweepUnit, 64, logicalManaged(dir)) {
		t.Fatal("configureOptionalBudgetTrial = false")
	}
	for range 2 {
		if release, admitted := c.reserveOptionalWrite(admissionKey(9), sweepPayload); admitted {
			release(false, 0)
			t.Error("optional write admitted over a budget full of protected entries")
		}
	}
	c.sweep.wait()
	if c.sweep.budget != 2*sweepUnit {
		t.Errorf("budget = %d, want unchanged %d", c.sweep.budget, 2*sweepUnit)
	}
	if got := survivors(t, dir, keys...); !slices.Equal(got, keys) {
		t.Errorf("survivors = %v, want %v", got, keys)
	}
}

func TestSweepStartsWhenAdmissionSeesPressure(t *testing.T) {
	dir := t.TempDir()
	sweepWrite(t, dir, sweepEpoch, 1, 2, 3, 4)
	at := sweepEpoch.Add(40 * time.Hour)
	if _, ran := sweepRun(t, dir, at, math.MaxInt64); !ran {
		t.Fatal("first check did not run")
	}

	c := sweepCommand(t, dir, at.Add(time.Minute), 4*sweepUnit)
	defer c.releaseSweepLease()
	if !c.configureOptionalBudgetTrial(4*sweepUnit, 64, logicalManaged(dir)) {
		t.Fatal("configureOptionalBudgetTrial = false")
	}
	release, admitted := c.reserveOptionalWrite(admissionKey(9), sweepPayload)
	if admitted {
		release(false, 0)
	}
	c.sweep.wait()
	if got, want := survivors(t, dir, 1, 2, 3, 4), []byte{2, 3, 4}; !slices.Equal(got, want) {
		t.Errorf("survivors = %v, want %v", got, want)
	}
}

func TestSweepDoesNotCreditRetainedHardLink(t *testing.T) {
	dir := t.TempDir()
	at := sweepEpoch.Add(40 * time.Hour)
	c := sweepCommand(t, dir, at, 1)
	defer c.releaseSweepLease()
	oldID := OutputID(admissionKey(1))
	freshID := OutputID(admissionKey(2))
	oldPath := c.fileName(oldID, "d")
	freshPath := c.fileName(freshID, "d")
	if err := os.WriteFile(oldPath, sweepData(1), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(oldPath, freshPath); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := c.writeIndexEntry(admissionKey(3), freshID, sweepPayload, putOrdinary); err != nil {
		t.Fatal(err)
	}
	old := at.Add(-30 * time.Hour)
	if err := os.Chtimes(oldPath, old, old); err != nil {
		t.Fatal(err)
	}
	report, ran := c.sweepDue()
	if !ran {
		t.Fatal("sweep did not run")
	}
	if report.Reclaimed != 0 {
		t.Fatalf("reclaimed = %d, want 0 while a fresh hard link retains the payload", report.Reclaimed)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Fatalf("fresh hard link removed: %v", err)
	}
}

func TestSweepResumesAfterInterruption(t *testing.T) {
	dir := t.TempDir()
	sweepWrite(t, dir, sweepEpoch, 1, 2, 3)
	at := sweepEpoch.Add(40 * time.Hour)

	func() {
		c := sweepCommand(t, dir, at, 1)
		defer c.releaseSweepLease()
		removals := 0
		c.sweep.remove = func(path string) error {
			if removals++; removals == 2 {
				panic("interrupted")
			}
			return os.Remove(path)
		}
		defer func() {
			if recover() == nil {
				t.Fatal("sweep was not interrupted")
			}
		}()
		c.sweepDue()
	}()
	if n := managedCount(t, dir); n != 5 {
		t.Fatalf("managed files after interruption = %d, want 5", n)
	}
	orphan := (&DiskCache{dir: dir}).fileName(sha256.Sum256(sweepData(1)), "d")
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("interrupted sweep removed the payload before its index: %v", err)
	}

	if _, ran := sweepRun(t, dir, at.Add(5*time.Minute), 1); ran {
		t.Error("sweep ran while another sweep's claim was live")
	}
	report, ran := sweepRun(t, dir, at.Add(sweepClaimLease+time.Minute), 1)
	if !ran || report.Removed != 3 {
		t.Fatalf("resumed sweep = %+v, %t; want 3 removals", report, ran)
	}
	if n := managedCount(t, dir); n != 0 {
		t.Errorf("%d managed files remain", n)
	}
}

func TestSweepProtectsActiveCommandAcrossTrim(t *testing.T) {
	dir := t.TempDir()
	sweepWrite(t, dir, sweepEpoch, 1, 2)

	long := sweepCommand(t, dir, sweepEpoch.Add(100*time.Hour), math.MaxInt64)
	sweepUse(t, long, 1)

	if report, ran := sweepRun(t, dir, sweepEpoch.Add(140*time.Hour), 1); !ran || report.Removed != 1 {
		t.Fatalf("sweep during command = %+v, %t; want one removal", report, ran)
	}
	if got, want := survivors(t, dir, 1, 2), []byte{1}; !slices.Equal(got, want) {
		t.Fatalf("survivors during command = %v, want %v", got, want)
	}

	long.releaseSweepLease()
	if _, ran := sweepRun(t, dir, sweepEpoch.Add(142*time.Hour), 1); !ran {
		t.Fatal("sweep after command did not run")
	}
	if got := survivors(t, dir, 1); len(got) != 0 {
		t.Errorf("survivors after command = %v, want none", got)
	}
}

func TestSweepWithConcurrentReaders(t *testing.T) {
	dir := t.TempDir()
	hot, cold := []byte{1, 2, 3, 4}, []byte{5, 6, 7, 8, 9, 10, 11, 12}
	sweepWrite(t, dir, sweepEpoch, append(slices.Clone(hot), cold...)...)
	at := sweepEpoch.Add(40 * time.Hour)
	reader := sweepCommand(t, dir, at, 1)
	defer reader.releaseSweepLease()
	sweepUse(t, reader, hot...)

	var readers, sweepers sync.WaitGroup
	var stop atomic.Bool
	for range 4 {
		readers.Go(func() {
			for !stop.Load() {
				for _, key := range hot {
					data, _, err := GetBytes(reader, admissionKey(key))
					if err != nil || !bytes.Equal(data, sweepData(key)) {
						t.Errorf("GetBytes(%d) during sweep: %v", key, err)
						return
					}
				}
			}
		})
	}
	var ran atomic.Int32
	for range 8 {
		c := sweepCommand(t, dir, at, 1)
		t.Cleanup(c.releaseSweepLease)
		sweepers.Go(func() {
			if _, ok := c.sweepDue(); ok {
				ran.Add(1)
			}
		})
	}
	sweepers.Wait()
	stop.Store(true)
	readers.Wait()

	if n := ran.Load(); n != 1 {
		t.Errorf("%d concurrent sweeps scanned, want 1", n)
	}
	if got := survivors(t, dir, hot...); !slices.Equal(got, hot) {
		t.Errorf("hot survivors = %v, want %v", got, hot)
	}
	if got := survivors(t, dir, cold...); len(got) != 0 {
		t.Errorf("cold survivors = %v, want none", got)
	}
}

func TestOptionalBudgetMeasuresOnlyManagedEntries(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := c.Put(admissionKey(1), bytes.NewReader(sweepData(1)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(c.FuzzDir(), 0o777); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(c.FuzzDir(), "corpus"), filepath.Join(c.dir, "README")} {
		if err := os.WriteFile(path, sweepData(2), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	got := make(map[string]bool)
	b := &optionalBudget{dir: c.dir}
	if err := b.walkLocked(func(path string, _ int64) { got[path] = true }); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{c.fileName(admissionKey(1), "a"): true, c.fileName(out, "d"): true}
	if !maps.Equal(got, want) {
		t.Errorf("measured %v, want %v", got, want)
	}
}

func TestParseCacheBudget(t *testing.T) {
	volume := func(n uint64) func() (uint64, bool) {
		return func() (uint64, bool) { return n, n != 0 }
	}
	for _, tt := range []struct {
		value    string
		capacity uint64
		want     int64
		fails    bool
	}{
		{value: "", capacity: 100 << 30, want: 5 << 30},
		{value: "", capacity: 1 << 40, want: 16 << 30},
		{value: ""},
		{value: "off", capacity: 1 << 40},
		{value: "auto", capacity: 100 << 30, want: 5 << 30},
		{value: "auto", capacity: 1 << 40, want: 16 << 30},
		{value: "auto"},
		{value: "2GiB", want: 2 << 30},
		{value: "3MiB", want: 3 << 20},
		{value: "4KiB", want: 4 << 10},
		{value: "5B", want: 5},
		{value: "6", want: 6},
		{value: "0", fails: true},
		{value: "-1", fails: true},
		{value: "1TB", fails: true},
		{value: "9223372036854775807GiB", fails: true},
	} {
		got, err := parseCacheBudget(tt.value, volume(tt.capacity))
		if got != tt.want || (err != nil) != tt.fails {
			t.Errorf("parseCacheBudget(%q, %d) = %d, %v; want %d, failure %t", tt.value, tt.capacity, got, err, tt.want, tt.fails)
		}
	}
}
