// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"internal/testenv"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

type failingExecReadSeeker struct {
	size    int64
	pos     int64
	seekErr error
	readErr error
	sawRead atomic.Bool
}

func (r *failingExecReadSeeker) Read(p []byte) (int, error) {
	r.sawRead.Store(true)
	if r.readErr != nil {
		return 0, r.readErr
	}
	if r.pos >= r.size {
		return 0, io.EOF
	}
	n := copy(p, make([]byte, min(int64(len(p)), r.size-r.pos)))
	r.pos += int64(n)
	return n, nil
}

func (r *failingExecReadSeeker) Seek(offset int64, whence int) (int64, error) {
	if r.seekErr != nil && whence == io.SeekEnd {
		return 0, r.seekErr
	}
	switch whence {
	case io.SeekStart:
		r.pos = offset
	case io.SeekCurrent:
		r.pos += offset
	case io.SeekEnd:
		r.pos = r.size + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if r.pos < 0 {
		return 0, errors.New("negative position")
	}
	return r.pos, nil
}

func openExecCache(t *testing.T, minFree, recheck, large, avail uint64) *DiskCache {
	t.Helper()
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	configureFreeSpaceForTest(c, minFree, recheck, large, func(string) (uint64, bool) {
		return avail, true
	})
	return c
}

func TestPutExecutableOptionalStoresExecutable(t *testing.T) {
	c := openExecCache(t, 1000, 500, 400, 1<<20)
	id := ActionID(dummyID(701))
	payload := []byte("#!/bin/sh\necho optional\n")

	out, size, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if out != OutputID(sha256.Sum256(payload)) || size != int64(len(payload)) {
		t.Fatalf("out=%x size=%d, want %x/%d", out, size, sha256.Sum256(payload), len(payload))
	}
	file, _, err := GetFile(c, id)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(file) != "tool" {
		t.Fatalf("OutputFile = %q, want base tool", file)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("stored bytes = %q, err=%v", got, err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("stored executable mode = %v, want owner execute bit", info.Mode())
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("GetBytes = %q, err=%v", got, err)
	}
}

func TestPutExecutableOptionalFromRealFile(t *testing.T) {
	c := openExecCache(t, 1000, 500, 400, 1<<20)
	payload := []byte("real file executable payload")
	path := filepath.Join(t.TempDir(), "built-tool")
	if err := os.WriteFile(path, payload, 0o666); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	id := ActionID(dummyID(702))
	out, size, err := c.PutExecutableOptional(id, "tool", f)
	if err != nil {
		t.Fatal(err)
	}
	if out != OutputID(sha256.Sum256(payload)) || size != int64(len(payload)) {
		t.Fatalf("out=%x size=%d", out, size)
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("GetBytes = %q, err=%v", got, err)
	}
}

func TestPutExecutableOptionalEmptyFile(t *testing.T) {
	c := openExecCache(t, 1000, 500, 400, 1<<20)
	id := ActionID(dummyID(703))
	out, size, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	if size != 0 || out != OutputID(sha256.Sum256(nil)) {
		t.Fatalf("out=%x size=%d", out, size)
	}
	if got, _, err := GetBytes(c, id); err != nil || len(got) != 0 {
		t.Fatalf("GetBytes = %q, err=%v", got, err)
	}
}

func TestPutExecutableOptionalSkippedBelowFloor(t *testing.T) {
	c := openExecCache(t, 1000, 500, 400, 800)
	id := ActionID(dummyID(704))
	r := &trackingReadSeeker{Reader: bytes.NewReader(bytes.Repeat([]byte("b"), 450))}

	if _, _, err := c.PutExecutableOptional(id, "tool", r); !errors.Is(err, ErrSkipped) {
		t.Fatalf("err = %v, want ErrSkipped", err)
	}
	if got := r.reads.Load(); got != 0 {
		t.Fatalf("skipped write read %d bytes, want 0", got)
	}
	if _, err := c.Get(id); err == nil {
		t.Fatal("skipped write created an index entry")
	}
	if got := countShardEntries(t, c.dir); got != 0 {
		t.Fatalf("shard entries = %d, want 0", got)
	}
}

func TestPutExecutableOptionalUnknownFreeSpaceNotZero(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	configureFreeSpaceForTest(c, 1<<30, 200, 500, func(string) (uint64, bool) {
		return 0, false
	})
	id := ActionID(dummyID(705))
	payload := bytes.Repeat([]byte("u"), 150)
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); err != nil {
		t.Fatalf("unknown free space must not skip: %v", err)
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("GetBytes = %d bytes, err=%v", len(got), err)
	}
}

func TestPutExecutableOptionalFileGrowsAfterEstimate(t *testing.T) {
	t.Run("growth past headroom skips without output", func(t *testing.T) {
		c := openExecCache(t, 1000, 500, 500, 1150)
		id := ActionID(dummyID(706))
		gr := &growingReadSeeker{fakeSize: 100, data: bytes.Repeat([]byte("g"), 250)}
		if _, _, err := c.PutExecutableOptional(id, "tool", gr); !errors.Is(err, ErrSkipped) {
			t.Fatalf("err = %v, want ErrSkipped", err)
		}
		if _, err := c.Get(id); err == nil {
			t.Fatal("growing skipped write created an index entry")
		}
		if got := countShardEntries(t, c.dir); got != 0 {
			t.Fatalf("shard entries = %d, want 0", got)
		}
	})

	t.Run("growth within headroom stores actual bytes", func(t *testing.T) {
		c := openExecCache(t, 1000, 500, 500, 1<<20)
		id := ActionID(dummyID(707))
		data := bytes.Repeat([]byte("g"), 250)
		gr := &growingReadSeeker{fakeSize: 100, data: data}
		out, size, err := c.PutExecutableOptional(id, "tool", gr)
		if err != nil {
			t.Fatal(err)
		}
		if out != OutputID(sha256.Sum256(data)) || size != int64(len(data)) {
			t.Fatalf("out=%x size=%d", out, size)
		}
		if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, data) {
			t.Fatalf("GetBytes = %d bytes, err=%v", len(got), err)
		}
	})
}

func TestPutExecutableOptionalSeekError(t *testing.T) {
	c := openExecCache(t, 1000, 500, 400, 1<<20)
	id := ActionID(dummyID(708))
	boom := errors.New("seek boom")
	r := &failingExecReadSeeker{size: 10, seekErr: boom}
	if _, _, err := c.PutExecutableOptional(id, "tool", r); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if _, err := c.Get(id); err == nil {
		t.Fatal("failed seek created an index entry")
	}
	if got := countShardEntries(t, c.dir); got != 0 {
		t.Fatalf("shard entries = %d, want 0", got)
	}
}

func TestPutExecutableOptionalReadErrorReleasesReservation(t *testing.T) {
	c := openExecCache(t, 100, 10000, 10000, 100+500)
	id := ActionID(dummyID(709))
	boom := errors.New("read boom")
	r := &failingExecReadSeeker{size: 100, readErr: boom}
	if _, _, err := c.PutExecutableOptional(id, "tool", r); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if _, err := c.Get(id); err == nil {
		t.Fatal("failed read created an index entry")
	}
	if got := countShardEntries(t, c.dir); got != 0 {
		t.Fatalf("shard entries = %d, want 0", got)
	}

	// A leaked reservation would still leave headroom here only if small;
	// require five sequential 100-byte writes to fit the 500-byte budget.
	for i := range 5 {
		next := ActionID(dummyID(710 + i))
		payload := bytes.Repeat([]byte{byte('a' + i)}, 100)
		if _, _, err := c.PutExecutableOptional(next, "tool", bytes.NewReader(payload)); err != nil {
			t.Fatalf("write %d after read error failed: %v", i, err)
		}
	}
}

func TestPutExecutableOptionalIndexErrorCleansUp(t *testing.T) {
	c := openExecCache(t, 100, 10000, 10000, 100+2000)
	id := ActionID(dummyID(720))
	if err := os.Mkdir(c.fileName(id, "a"), 0o777); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("i"), 100)
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); err == nil {
		t.Fatal("index-blocked write succeeded unexpectedly")
	} else if errors.Is(err, ErrSkipped) {
		t.Fatalf("index error reported as ErrSkipped: %v", err)
	}
	if _, err := c.Get(id); err == nil {
		t.Fatal("index-blocked write left a readable entry")
	}

	if err := os.Remove(c.fileName(id, "a")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); err != nil {
		t.Fatalf("retry after index error failed: %v", err)
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("GetBytes after retry = %d bytes, err=%v", len(got), err)
	}
}

func TestPutExecutableOptionalEmptyNamePanics(t *testing.T) {
	c := openExecCache(t, 1000, 500, 400, 1<<20)
	defer func() {
		if recover() == nil {
			t.Fatal("empty name did not panic")
		}
	}()
	_, _, _ = c.PutExecutableOptional(ActionID(dummyID(721)), "", bytes.NewReader([]byte("x")))
}

func TestPutExecutableOptionalVerifyModeDelegates(t *testing.T) {
	oldVerify := verify
	verify = true
	t.Cleanup(func() { verify = oldVerify })

	c := openExecCache(t, 1000, 100, 100, 0)
	id := ActionID(dummyID(722))
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader([]byte("one"))); err != nil {
		t.Fatalf("verify-mode optional write failed: %v", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("mismatched optional executable in verify mode did not panic")
			}
		}()
		_, _, _ = c.PutExecutableOptional(id, "tool", bytes.NewReader([]byte("two")))
	}()

	// PutNoVerify wrapping skips verification, as with PutExecutable.
	c2 := openExecCache(t, 1000, 100, 100, 1<<20)
	nvID := ActionID(dummyID(723))
	if _, _, err := c2.PutExecutableOptional(nvID, "tool", noVerifyReadSeeker{bytes.NewReader([]byte("one"))}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c2.PutExecutableOptional(nvID, "tool", noVerifyReadSeeker{bytes.NewReader([]byte("two"))}); err != nil {
		t.Fatalf("no-verify optional executable mismatched write failed: %v", err)
	}
}

// openExecutableTrialCache opens a cache at dir with a configured shared
// trial budget and generous free space, so only the trial budget gates
// writes. The nil usedBytes callback measures files on disk,
// including payloads that survive a failed index write.
func openExecutableTrialCache(t *testing.T, dir string, limit int64) *DiskCache {
	t.Helper()
	oldVerify := verify
	verify = false
	t.Cleanup(func() { verify = oldVerify })
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	configureFreeSpaceForTest(c, 1000, 500, 400, func(string) (uint64, bool) {
		return 1 << 30, true
	})
	if !c.configureOptionalBudgetTrial(limit, 64, nil) {
		t.Fatalf("configureOptionalBudgetTrial(%d) = false, want true", limit)
	}
	return c
}

func TestPutExecutableOptionalBudgetTrialSharedBudget(t *testing.T) {
	dir := t.TempDir()
	const payloadSize = 256 << 10
	const limit = int64(4) * (int64(payloadSize) + int64(entrySize))

	c1 := openExecutableTrialCache(t, dir, limit)

	// A second handle on the same directory attaches to the same shared
	// budget: sightings and commits made through one handle gate the other.
	c2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c2.Close() })
	configureFreeSpaceForTest(c2, 1000, 500, 400, func(string) (uint64, bool) {
		return 1 << 30, true
	})

	wantSkipped := func(c *DiskCache, id ActionID, payload []byte) {
		t.Helper()
		r := &trackingReadSeeker{Reader: bytes.NewReader(payload)}
		if _, _, err := c.PutExecutableOptional(id, "tool", r); !errors.Is(err, ErrSkipped) {
			t.Fatalf("PutExecutableOptional err = %v, want ErrSkipped", err)
		}
		if got := r.reads.Load(); got != int64(len(payload)) {
			t.Fatalf("refused trial write read %d bytes, want %d", got, len(payload))
		}
		if _, err := c1.Get(id); err == nil {
			t.Fatal("refused trial write created an index entry")
		}
		out := sha256.Sum256(payload)
		if _, err := os.Stat(c1.fileName(out, "d")); !os.IsNotExist(err) {
			t.Fatalf("refused trial write left output target, stat err = %v", err)
		}
		if _, err := os.Stat(c1.fileName(id, "a")); !os.IsNotExist(err) {
			t.Fatalf("refused trial write left action target, stat err = %v", err)
		}
	}
	wantStored := func(c *DiskCache, id ActionID, payload []byte) {
		t.Helper()
		out, size, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if out != OutputID(sha256.Sum256(payload)) || size != int64(len(payload)) {
			t.Fatalf("out = %x size = %d, want %x/%d", out, size, sha256.Sum256(payload), len(payload))
		}
		if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("GetBytes = %d bytes, err = %v", len(got), err)
		}
	}

	// First sighting of a large executable is refused; the repeat stores it within one payload-plus-entry charge.
	id1 := ActionID(dummyID(730))
	payload1 := bytes.Repeat([]byte("a"), payloadSize)
	wantSkipped(c1, id1, payload1)
	wantStored(c2, id1, payload1)
	file, _, err := GetFile(c1, id1)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("stored executable mode = %v, want owner execute bit", info.Mode())
	}

	// Two more large executables bring the budget to three
	// payload-plus-entry charges on their repeats.
	for i, seed := range []byte("bc") {
		id := ActionID(dummyID(731 + i))
		payload := bytes.Repeat([]byte{seed}, payloadSize)
		wantSkipped(c1, id, payload)
		wantStored(c2, id, payload)
	}

	// Admission of the fourth needs the limit above; one charge less refuses it.
	id4 := ActionID(dummyID(733))
	payload4 := bytes.Repeat([]byte("d"), payloadSize)
	wantSkipped(c2, id4, payload4)
	wantStored(c1, id4, payload4)

	// The budget is now full. A new large executable is refused on both
	// sightings and leaves no entries behind.
	before := countShardEntries(t, dir)
	id5 := ActionID(dummyID(734))
	payload5 := bytes.Repeat([]byte("e"), payloadSize)
	wantSkipped(c1, id5, payload5)
	wantSkipped(c2, id5, payload5)
	if got := countShardEntries(t, dir); got != before {
		t.Fatalf("over-budget trial writes left %d shard entries, want %d", got, before)
	}
}

func TestPutExecutableOptionalBudgetTrialSmallFirstSeen(t *testing.T) {
	dir := t.TempDir()
	c := openExecutableTrialCache(t, dir, 1<<20)

	// 32 KiB is the small threshold for a 1 MiB limit (limit/32), so a
	// first-seen executable of exactly that size is admitted at once,
	// with no repeat sighting needed.
	small := bytes.Repeat([]byte("s"), 32<<10)
	smallID := ActionID(dummyID(740))
	out, size, err := c.PutExecutableOptional(smallID, "tool", bytes.NewReader(small))
	if err != nil {
		t.Fatal(err)
	}
	if out != OutputID(sha256.Sum256(small)) || size != int64(len(small)) {
		t.Fatalf("out = %x size = %d, want %x/%d", out, size, sha256.Sum256(small), len(small))
	}
	if got, _, err := GetBytes(c, smallID); err != nil || !bytes.Equal(got, small) {
		t.Fatalf("GetBytes = %d bytes, err = %v", len(got), err)
	}

	// One byte over the threshold needs the repeat sighting.
	over := bytes.Repeat([]byte("o"), (32<<10)+1)
	overID := ActionID(dummyID(741))
	r := &trackingReadSeeker{Reader: bytes.NewReader(over)}
	if _, _, err := c.PutExecutableOptional(overID, "tool", r); !errors.Is(err, ErrSkipped) {
		t.Fatalf("over-threshold first sighting err = %v, want ErrSkipped", err)
	}
	if got := r.reads.Load(); got != int64(len(over)) {
		t.Fatalf("refused trial write read %d bytes, want %d", got, len(over))
	}
	if _, err := c.Get(overID); err == nil {
		t.Fatal("refused over-threshold write created an index entry")
	}
	if _, _, err := c.PutExecutableOptional(overID, "tool", bytes.NewReader(over)); err != nil {
		t.Fatal(err)
	}
	if got, _, err := GetBytes(c, overID); err != nil || !bytes.Equal(got, over) {
		t.Fatalf("GetBytes = %d bytes, err = %v", len(got), err)
	}
}

func TestPutExecutableOptionalBudgetTrialGrowthCommitsActualOnce(t *testing.T) {
	dir := t.TempDir()
	// The limit admits two 256 KiB commits at their actual size.
	c := openExecutableTrialCache(t, dir, 2*((256<<10)+int64(entrySize)))

	// The estimate (100 bytes) is small, but the hashed payload is
	// 256 KiB. Admission is re-checked at the actual size on growth, and
	// the commit charges the actual payload plus one entrySize, once.
	data := bytes.Repeat([]byte("g"), 256<<10)
	id := ActionID(dummyID(750))
	gr := &growingReadSeeker{fakeSize: 100, data: data}
	if _, _, err := c.PutExecutableOptional(id, "tool", gr); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first growing write err = %v, want ErrSkipped", err)
	}
	if got := countShardEntries(t, dir); got != 0 {
		t.Fatalf("first growing write left %d shard entries", got)
	}
	gr = &growingReadSeeker{fakeSize: 100, data: data}
	out, size, err := c.PutExecutableOptional(id, "tool", gr)
	if err != nil {
		t.Fatal(err)
	}
	if out != OutputID(sha256.Sum256(data)) || size != int64(len(data)) {
		t.Fatalf("out = %x size = %d, want %x/%d", out, size, sha256.Sum256(data), len(data))
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("GetBytes = %d bytes, err = %v", len(got), err)
	}

	// One more repeat-admitted 256 KiB payload exactly fills the limit.
	// A double charge on growth (or a second entrySize) would refuse this repeat.
	payload2 := bytes.Repeat([]byte("h"), 256<<10)
	id2 := ActionID(dummyID(751))
	if _, _, err := c.PutExecutableOptional(id2, "tool", bytes.NewReader(payload2)); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first sighting err = %v, want ErrSkipped", err)
	}
	if _, _, err := c.PutExecutableOptional(id2, "tool", bytes.NewReader(payload2)); err != nil {
		t.Fatalf("repeat sighting at exact budget fit failed: %v", err)
	}

	// The budget is now full, so a further large executable is refused
	// on both sightings and leaves no targets behind.
	payload3 := bytes.Repeat([]byte("i"), 256<<10)
	id3 := ActionID(dummyID(752))
	for attempt := 0; attempt < 2; attempt++ {
		if _, _, err := c.PutExecutableOptional(id3, "tool", bytes.NewReader(payload3)); !errors.Is(err, ErrSkipped) {
			t.Fatalf("over-budget attempt %d err = %v, want ErrSkipped", attempt, err)
		}
	}
	if _, err := c.Get(id3); err == nil {
		t.Fatal("over-budget write created an index entry")
	}
	out3 := sha256.Sum256(payload3)
	if _, err := os.Stat(c.fileName(out3, "d")); !os.IsNotExist(err) {
		t.Fatalf("over-budget write left output target, stat err = %v", err)
	}
	if _, err := os.Stat(c.fileName(id3, "a")); !os.IsNotExist(err) {
		t.Fatalf("over-budget write left action target, stat err = %v", err)
	}
}

func TestPutExecutableOptionalBudgetTrialIdenticalPayloadChargesPayload(t *testing.T) {
	dir := t.TempDir()
	const payloadSize = 256 << 10
	limit := int64(2*payloadSize) + 2*int64(entrySize)
	c := openExecutableTrialCache(t, dir, limit)

	wantSkipped := func(id ActionID, payload []byte) {
		t.Helper()
		r := &trackingReadSeeker{Reader: bytes.NewReader(payload)}
		if _, _, err := c.PutExecutableOptional(id, "tool", r); !errors.Is(err, ErrSkipped) {
			t.Fatalf("PutExecutableOptional err = %v, want ErrSkipped", err)
		}
		if got := r.reads.Load(); got != int64(len(payload)) {
			t.Fatalf("refused trial write read %d bytes, want %d", got, len(payload))
		}
		if _, err := c.Get(id); err == nil {
			t.Fatal("refused trial write created an index entry")
		}
	}
	wantStored := func(id ActionID, payload []byte) {
		t.Helper()
		out, size, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if out != OutputID(sha256.Sum256(payload)) || size != int64(len(payload)) {
			t.Fatalf("out = %x size = %d, want %x/%d", out, size, sha256.Sum256(payload), len(payload))
		}
		if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("GetBytes = %d bytes, err = %v, want identical payload content", len(got), err)
		}
	}

	payload := bytes.Repeat([]byte("a"), payloadSize)
	id1 := ActionID(dummyID(760))
	wantSkipped(id1, payload)
	wantStored(id1, payload)

	// Same payload and name under a different ActionID: the executable
	// output already exists and is retained, but admission charges
	// the full payload again.
	inner := filepath.Join(c.fileName(sha256.Sum256(payload), "d"), "tool")
	before, err := os.Stat(inner)
	if err != nil {
		t.Fatal(err)
	}
	id2 := ActionID(dummyID(761))
	wantSkipped(id2, payload)
	wantStored(id2, payload)
	after, err := os.Stat(inner)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("identical payload commit replaced the retained executable: %v", err)
	}

	payload3 := bytes.Repeat([]byte("c"), payloadSize)
	id3 := ActionID(dummyID(762))
	wantSkipped(id3, payload3)
	wantSkipped(id3, payload3)
	if _, err := c.Get(id3); err == nil {
		t.Fatal("over-budget write created an index entry")
	}
}

func TestPutExecutableOptionalBudgetTrialIndexFailureRetainsPayloadOnce(t *testing.T) {
	const size = 64 << 10
	c := openExecutableTrialCache(t, t.TempDir(), 2*size+int64(entrySize))
	id := ActionID(dummyID(780))
	data := bytes.Repeat([]byte("x"), size)
	put := func() error {
		_, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(data))
		return err
	}
	if err := put(); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first sighting = %v, want ErrSkipped", err)
	}
	index := c.fileName(id, "a")
	if err := os.Mkdir(index, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := put(); err == nil || errors.Is(err, ErrSkipped) {
		t.Fatalf("blocked index = %v, want write error", err)
	}
	path := filepath.Join(c.fileName(sha256.Sum256(data), "d"), "tool")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := put(); err != nil {
		t.Fatalf("retry with only index space remaining: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("retry replaced the retained executable: %v", err)
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("retry returned %d bytes, err = %v", len(got), err)
	}

	other := bytes.Repeat([]byte("y"), size)
	otherID := ActionID(dummyID(781))
	for attempt := 0; attempt < 2; attempt++ {
		if _, _, err := c.PutExecutableOptional(otherID, "tool", bytes.NewReader(other)); !errors.Is(err, ErrSkipped) {
			t.Fatalf("over-budget attempt %d err = %v, want ErrSkipped", attempt, err)
		}
	}
}

func TestPutExecutableOptionalBudgetTrialSameSizeMismatchChargesPayload(t *testing.T) {
	dir := t.TempDir()
	const payloadSize = 256 << 10
	// The seeded payload occupies the budget, then the same-size rewrite and one smaller payload fill it.
	c := openExecutableTrialCache(t, dir, int64(2*payloadSize)+2*int64(entrySize))

	payload := bytes.Repeat([]byte("a"), payloadSize)
	out := OutputID(sha256.Sum256(payload))
	inner := filepath.Join(c.fileName(out, "d"), "tool")
	if err := os.MkdirAll(filepath.Dir(inner), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inner, bytes.Repeat([]byte("w"), payloadSize), 0o666); err != nil {
		t.Fatal(err)
	}

	wantSkipped := func(id ActionID, payload []byte) {
		t.Helper()
		r := &trackingReadSeeker{Reader: bytes.NewReader(payload)}
		if _, _, err := c.PutExecutableOptional(id, "tool", r); !errors.Is(err, ErrSkipped) {
			t.Fatalf("PutExecutableOptional err = %v, want ErrSkipped", err)
		}
		if got := r.reads.Load(); got != int64(len(payload)) {
			t.Fatalf("refused trial write read %d bytes, want %d", got, len(payload))
		}
		if _, err := c.Get(id); err == nil {
			t.Fatal("refused trial write created an index entry")
		}
	}
	wantStored := func(id ActionID, payload []byte) {
		t.Helper()
		gotOut, size, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if gotOut != OutputID(sha256.Sum256(payload)) || size != int64(len(payload)) {
			t.Fatalf("out = %x size = %d, want %x/%d", gotOut, size, sha256.Sum256(payload), len(payload))
		}
		if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("GetBytes = %d bytes, err = %v, want identical payload content", len(got), err)
		}
	}

	// Same size as the seeded file but different bytes: hash
	// verification fails, copyFile rewrites it, and the full payload
	// plus entrySize is charged.
	id1 := ActionID(dummyID(770))
	wantSkipped(id1, payload)
	wantStored(id1, payload)

	payload2 := bytes.Repeat([]byte("b"), payloadSize-int(entrySize))
	id2 := ActionID(dummyID(771))
	wantSkipped(id2, payload2)
	wantStored(id2, payload2)

	// The budget is exactly full only when id1 charged the payload.
	// Charging only entrySize for the rewrite would leave room for
	// this repeat sighting.
	payload3 := bytes.Repeat([]byte("c"), payloadSize-int(entrySize))
	id3 := ActionID(dummyID(772))
	wantSkipped(id3, payload3)
	wantSkipped(id3, payload3)
}

func TestPutExecutableOptionalSightingsDoNotChargeBudget(t *testing.T) {
	dir := t.TempDir()
	const payloadSize = 256 << 10
	c := openExecutableTrialCache(t, dir, int64(payloadSize)+int64(entrySize))
	for i := range 4 {
		id := ActionID(dummyID(790 + i))
		payload := bytes.Repeat([]byte{byte('b' + i)}, payloadSize)
		if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); !errors.Is(err, ErrSkipped) {
			t.Fatalf("one-use sighting %d err = %v, want ErrSkipped", i, err)
		}
		if _, err := c.Get(id); err == nil {
			t.Fatalf("one-use sighting %d left an index entry", i)
		}
	}
	payload := bytes.Repeat([]byte("a"), payloadSize)
	id := ActionID(dummyID(795))
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first sighting err = %v, want ErrSkipped", err)
	}
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); err != nil {
		t.Fatalf("repeat sighting after one-use sightings err = %v, want stored", err)
	}
	if got, _, err := GetBytes(c, id); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("GetBytes after repeat err = %v, equal = %v", err, bytes.Equal(got, payload))
	}
}

func TestPutExecutableOptionalSymlinkedCacheDirCountsUsage(t *testing.T) {
	testenv.MustHaveSymlink(t)
	const limit = int64(1 << 20)
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.Mkdir(realDir, 0o777); err != nil {
		t.Fatal(err)
	}
	// Fill the real directory to the trial limit with a cache-shaped
	// payload. The usage scan counts managed cache entries rather than
	// unrelated files that happen to share the directory.
	filler := bytes.Repeat([]byte("f"), int(limit))
	shardDir := filepath.Join(realDir, "aa")
	if err := os.MkdirAll(shardDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shardDir, strings.Repeat("a", hexSize)+"-d"), filler, 0o666); err != nil {
		t.Fatal(err)
	}

	linkDir := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	c := openExecutableTrialCache(t, linkDir, limit)

	// Usage measured through the symlink is already at the limit, so
	// both the first sighting and the repeat sighting are refused.
	id := ActionID(dummyID(796))
	payload := bytes.Repeat([]byte("a"), 256<<10)
	for attempt := 0; attempt < 2; attempt++ {
		if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); !errors.Is(err, ErrSkipped) {
			t.Fatalf("attempt %d err = %v, want ErrSkipped", attempt, err)
		}
	}
	if _, err := c.Get(id); err == nil {
		t.Fatal("over-budget write through symlinked dir created an index entry")
	}
}

func TestClearOptionalSightingsKeepsPendingMarkers(t *testing.T) {
	const payloadSize = 256 << 10
	dir := t.TempDir()
	c := openExecutableTrialCache(t, dir, int64(payloadSize)+int64(entrySize))
	id := ActionID(dummyID(797))
	payload := bytes.Repeat([]byte("a"), payloadSize)

	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(payload)); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first sighting err = %v, want ErrSkipped", err)
	}
	release, admitted := c.reserveOptionalWrite(ActionID(dummyID(798)), 16)
	if !admitted {
		t.Fatal("pending reservation rejected")
	}
	defer release(false, 0)
	c.budget.Load().noteOptionalHistory(id)
	if err := ClearOptionalSightings(dir); err != nil {
		t.Fatal(err)
	}
	b := c.budget.Load()
	b.mu.Lock()
	sightings, err := b.sightingsLocked(nil)
	b.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(sightings) != 0 {
		t.Fatalf("sightings after clear = %d, want 0", len(sightings))
	}
	if _, err := os.Stat(filepath.Join(dir, optionalHistoryDirName)); !os.IsNotExist(err) {
		t.Fatalf("optional history after clear err = %v, want not exist", err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, optionalPendingDirName))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("pending markers after clear = %d, want 1", len(entries))
	}
}

type duringCopyReadSeeker struct {
	reader  *bytes.Reader
	rewinds int
	during  func()
}

func (r *duringCopyReadSeeker) Seek(offset int64, whence int) (int64, error) {
	if offset == 0 && whence == io.SeekStart {
		r.rewinds++
	}
	return r.reader.Seek(offset, whence)
}

func (r *duringCopyReadSeeker) Read(p []byte) (int, error) {
	if during := r.during; r.rewinds == 2 && during != nil {
		r.during = nil
		during()
	}
	return r.reader.Read(p)
}

func TestPutExecutableOptionalInFlightOutputsDoNotShareCharge(t *testing.T) {
	const payloadSize = 256 << 10
	c := openExecutableTrialCache(t, t.TempDir(), int64(payloadSize)+int64(entrySize))
	id := ActionID(dummyID(799))
	first := bytes.Repeat([]byte("a"), payloadSize)
	second := bytes.Repeat([]byte("b"), payloadSize)
	if _, _, err := c.PutExecutableOptional(id, "tool", bytes.NewReader(first)); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first sighting err = %v, want ErrSkipped", err)
	}
	var secondErr error
	writing := &duringCopyReadSeeker{reader: bytes.NewReader(first), during: func() {
		_, _, secondErr = c.PutExecutableOptional(id, "tool", bytes.NewReader(second))
	}}
	if _, _, err := c.PutExecutableOptional(id, "tool", writing); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(secondErr, ErrSkipped) {
		t.Fatalf("second output written during the first err = %v, want ErrSkipped", secondErr)
	}
	if _, err := os.Stat(c.fileName(sha256.Sum256(second), "d")); !os.IsNotExist(err) {
		t.Fatalf("refused output left a target, stat err = %v", err)
	}
}

func TestOptionalExecutableSubBudgetAllowance(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	const totalBudget = 80 << 10
	if !c.configureOptionalBudgetTrial(totalBudget, 64, nil) {
		t.Fatal("configureOptionalBudgetTrial = false")
	}
	c.setOptionalExecutableAllowance(totalBudget)

	smallExe := bytes.Repeat([]byte("s"), 2048)
	if _, _, err := c.PutExecutableOptional(ActionID(dummyID(901)), "small", bytes.NewReader(smallExe)); err != nil {
		t.Fatalf("small PutExecutableOptional failed: %v", err)
	}

	largeExe := bytes.Repeat([]byte("L"), 6144)
	idLarge := ActionID(dummyID(902))
	if _, _, err := c.PutExecutableOptional(idLarge, "large", bytes.NewReader(largeExe)); !errors.Is(err, ErrSkipped) {
		t.Fatalf("first large PutExecutableOptional err = %v, want ErrSkipped", err)
	}
	if _, _, err := c.PutExecutableOptional(idLarge, "large", bytes.NewReader(largeExe)); err != nil {
		t.Fatalf("second large PutExecutableOptional failed: %v", err)
	}

	overExe := bytes.Repeat([]byte("X"), 6144)
	idOver := ActionID(dummyID(903))
	for range 2 {
		if _, _, err := c.PutExecutableOptional(idOver, "over", bytes.NewReader(overExe)); !errors.Is(err, ErrSkipped) {
			t.Fatalf("over-allowance PutExecutableOptional err = %v, want ErrSkipped", err)
		}
	}

	arch := bytes.Repeat([]byte("A"), 2048)
	if _, _, err := c.PutOptional(ActionID(dummyID(904)), bytes.NewReader(arch)); err != nil {
		t.Fatalf("archive PutOptional blocked by executable sub-cap: %v", err)
	}
}
