// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

type trackingReadSeeker struct {
	Reader *bytes.Reader
	reads  atomic.Int64
}

func (r *trackingReadSeeker) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.reads.Add(int64(n))
	return n, err
}

func (r *trackingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return r.Reader.Seek(offset, whence)
}

// growingReadSeeker reports a smaller size on SeekEnd than Read actually yields
// to exercise the post-hash re-check in PutOptional.
type growingReadSeeker struct {
	fakeSize int64
	data     []byte
	pos      int64
}

func (r *growingReadSeeker) Read(p []byte) (int, error) {
	if r.pos >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += int64(n)
	return n, nil
}

func (r *growingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		r.pos = offset
	case io.SeekCurrent:
		r.pos += offset
	case io.SeekEnd:
		r.pos = r.fakeSize + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if r.pos < 0 {
		return 0, errors.New("negative position")
	}
	return r.pos, nil
}

func configureFreeSpaceForTest(c *DiskCache, minFree, recheck, large uint64, fn func(string) (uint64, bool)) {
	c.freeSpace.mu.Lock()
	defer c.freeSpace.mu.Unlock()
	c.freeSpace.customLimits = true
	c.freeSpace.minFreeBytes = minFree
	c.freeSpace.recheckBytes = recheck
	c.freeSpace.largeWriteBytes = large
	c.freeSpace.availableFn = fn
	c.freeSpace.checked = false
	c.freeSpace.known = false
	c.freeSpace.lastAvail = 0
	c.freeSpace.writtenSinceCheck = 0
	c.freeSpace.inflight = 0
}

func countShardEntries(t *testing.T, dir string) int {
	t.Helper()
	var total int
	for i := 0; i < 256; i++ {
		sub := filepath.Join(dir, hexByte(byte(i)))
		entries, err := os.ReadDir(sub)
		if err != nil {
			t.Fatal(err)
		}
		total += len(entries)
	}
	return total
}

func hexByte(b byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[b>>4], digits[b&0x0f]})
}

func TestPutOptionalFreeSpaceAboveBelowAndRecovery(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	var avail atomic.Uint64
	avail.Store(2000)
	configureFreeSpaceForTest(c, 1000, 500, 400, func(string) (uint64, bool) {
		return avail.Load(), true
	})

	// Above threshold: write succeeds and is readable.
	id1 := ActionID(dummyID(1))
	payload1 := bytes.Repeat([]byte("a"), 120)
	r1 := &trackingReadSeeker{Reader: bytes.NewReader(payload1)}
	if _, _, err := c.PutOptional(id1, r1); err != nil {
		t.Fatalf("PutOptional above threshold failed: %v", err)
	}
	if _, _, err := GetFile(c, id1); err != nil {
		t.Fatalf("GetFile(id1) failed: %v", err)
	}
	entriesAfterHit := countShardEntries(t, dir)

	// Below threshold: skipped with zero bytes read and no dangling index/data file.
	avail.Store(800)
	id2 := ActionID(dummyID(2))
	payload2 := bytes.Repeat([]byte("b"), 450) // >= largeWriteBytes forces probe
	r2 := &trackingReadSeeker{Reader: bytes.NewReader(payload2)}
	if _, _, err := c.PutOptional(id2, r2); !errors.Is(err, ErrSkipped) {
		t.Fatalf("PutOptional below threshold err = %v, want ErrSkipped", err)
	}
	if got := r2.reads.Load(); got != 0 {
		t.Fatalf("skipped write read %d bytes, want 0", got)
	}
	if _, err := c.Get(id2); err == nil {
		t.Fatalf("skipped write created an index entry for id2")
	}
	if got := countShardEntries(t, dir); got != entriesAfterHit {
		t.Fatalf("shard entry count changed after skipped write: got %d, want %d", got, entriesAfterHit)
	}

	// Existing entry remains readable.
	if got, _, err := GetBytes(c, id1); err != nil || !bytes.Equal(got, payload1) {
		t.Fatalf("GetBytes(id1) after skip = %d bytes, err=%v", len(got), err)
	}

	// Recovery on a new invocation repopulates the cache.
	c2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	configureFreeSpaceForTest(c2, 1000, 500, 400, func(string) (uint64, bool) {
		return 5000, true
	})
	if _, _, err := c2.PutOptional(id2, bytes.NewReader(payload2)); err != nil {
		t.Fatalf("PutOptional recovery failed: %v", err)
	}
	if got, _, err := GetBytes(c2, id2); err != nil || !bytes.Equal(got, payload2) {
		t.Fatalf("GetBytes(id2) after recovery failed: len=%d err=%v", len(got), err)
	}
}

func TestTrackingReadSeekerObservesHashedBytes(t *testing.T) {
	payload := []byte("hashing must not bypass the read counter")
	want := sha256.Sum256(payload)

	t.Run("tracking", func(t *testing.T) {
		r := &trackingReadSeeker{Reader: bytes.NewReader(payload)}
		h := sha256.New()
		n, err := copyToHash(h, r)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(h.Sum(nil), want[:]) || r.reads.Load() != int64(len(payload)) || n != int64(len(payload)) {
			t.Fatalf("hashed %x, counted %d bytes, n=%d; want %x, %d bytes", h.Sum(nil), r.reads.Load(), n, want, len(payload))
		}
	})

	t.Run("blocking", func(t *testing.T) {
		br := &blockingReadSeeker{Reader: bytes.NewReader(payload)}
		h := sha256.New()
		n, err := copyToHash(h, br)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(h.Sum(nil), want[:]) || br.reads.Load() != int64(len(payload)) || n != int64(len(payload)) {
			t.Fatalf("hashed %x, counted %d bytes, n=%d; want %x, %d bytes", h.Sum(nil), br.reads.Load(), n, want, len(payload))
		}
	})
}

func TestPutOptionalUnknownFreeSpaceNotZero(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	var probes atomic.Int64
	configureFreeSpaceForTest(c, 1<<30, 200, 500, func(string) (uint64, bool) {
		probes.Add(1)
		return 0, false
	})

	for i := 0; i < 3; i++ {
		id := ActionID(dummyID(100 + i))
		data := bytes.Repeat([]byte{byte('x' + i)}, 150)
		if _, _, err := c.PutOptional(id, bytes.NewReader(data)); err != nil {
			t.Fatalf("PutOptional(%d) with unknown free space failed: %v", i, err)
		}
		if _, _, err := GetFile(c, id); err != nil {
			t.Fatalf("GetFile(%d) failed: %v", i, err)
		}
	}
	// Write 0 probes (1), written=150 < 200. Write 1 skips probe, written=300 >= 200.
	// Write 2 probes (2).
	if got := probes.Load(); got != 2 {
		t.Fatalf("probes = %d, want 2", got)
	}
}

func TestPutOptionalSpaceDropsAndLargeArchive(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	var avail atomic.Uint64
	var probes atomic.Int64
	avail.Store(1200) // only 200 bytes headroom above minFree=1000
	configureFreeSpaceForTest(c, 1000, 200, 250, func(string) (uint64, bool) {
		probes.Add(1)
		return avail.Load(), true
	})

	// Single archive larger than remaining headroom is skipped without reading.
	idBig := ActionID(dummyID(201))
	big := &trackingReadSeeker{Reader: bytes.NewReader(bytes.Repeat([]byte("L"), 300))}
	if _, _, err := c.PutOptional(idBig, big); !errors.Is(err, ErrSkipped) {
		t.Fatalf("large archive err = %v, want ErrSkipped", err)
	}
	if big.reads.Load() != 0 {
		t.Fatalf("large archive read %d bytes before skipping", big.reads.Load())
	}

	// Smaller archive fitting in the 200-byte headroom still succeeds.
	idSmall := ActionID(dummyID(202))
	smallData := bytes.Repeat([]byte("s"), 150)
	if _, _, err := c.PutOptional(idSmall, bytes.NewReader(smallData)); err != nil {
		t.Fatalf("small archive failed: %v", err)
	}

	// Space falls below threshold mid-command; next write whose remaining headroom
	// check triggers a probe must skip without copying.
	avail.Store(900)
	idDrop := ActionID(dummyID(203))
	dropReader := &trackingReadSeeker{Reader: bytes.NewReader(bytes.Repeat([]byte("d"), 100))}
	if _, _, err := c.PutOptional(idDrop, dropReader); !errors.Is(err, ErrSkipped) {
		t.Fatalf("post-drop archive err = %v, want ErrSkipped", err)
	}
	if dropReader.reads.Load() != 0 {
		t.Fatalf("post-drop archive read %d bytes before skipping", dropReader.reads.Load())
	}

	// Earlier stored output stays readable.
	if got, _, err := GetBytes(c, idSmall); err != nil || !bytes.Equal(got, smallData) {
		t.Fatalf("GetBytes(idSmall) = %d bytes, err=%v", len(got), err)
	}
}

func TestPutOptionalVerifyModeBypassesGuard(t *testing.T) {
	oldVerify := verify
	verify = true
	t.Cleanup(func() { verify = oldVerify })

	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	configureFreeSpaceForTest(c, 1000, 100, 100, func(string) (uint64, bool) {
		return 0, true // below threshold
	})

	id := ActionID(dummyID(301))
	if _, _, err := c.PutOptional(id, bytes.NewReader([]byte("one"))); err != nil {
		t.Fatalf("PutOptional in verify mode skipped or failed: %v", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("mismatched PutOptional in verify mode did not panic")
		}
	}()
	_, _, _ = c.PutOptional(id, bytes.NewReader([]byte("two")))
}

func TestPutOptionalFileGrowsAfterInitialSeek(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	configureFreeSpaceForTest(c, 1000, 500, 500, func(string) (uint64, bool) {
		return 1150, true // 150 bytes headroom
	})

	id := ActionID(dummyID(401))
	gr := &growingReadSeeker{
		fakeSize: 100,
		data:     bytes.Repeat([]byte("g"), 250),
	}
	if _, _, err := c.PutOptional(id, gr); !errors.Is(err, ErrSkipped) {
		t.Fatalf("growing file err = %v, want ErrSkipped", err)
	}
	if _, err := c.Get(id); err == nil {
		t.Fatalf("growing skipped write created an index entry")
	}
	if got := countShardEntries(t, dir); got != 0 {
		t.Fatalf("shard entries = %d, want 0", got)
	}
}

type blockingReadSeeker struct {
	Reader  *bytes.Reader
	once    sync.Once
	onFirst func()
	gate    <-chan struct{}
	reads   atomic.Int64
}

func (r *blockingReadSeeker) Read(p []byte) (int, error) {
	r.once.Do(func() {
		if r.onFirst != nil {
			r.onFirst()
		}
		if r.gate != nil {
			<-r.gate
		}
	})
	n, err := r.Reader.Read(p)
	r.reads.Add(int64(n))
	return n, err
}

func (r *blockingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return r.Reader.Seek(offset, whence)
}

func TestPutOptionalConcurrent(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	configureFreeSpaceForTest(c, 500, 10000, 10000, func(string) (uint64, bool) {
		return 1000, true // room for exactly five 100-byte in-flight writes
	})

	const n = 16
	const maxInflight = 5
	entered := make(chan struct{}, n)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	var stored atomic.Int64
	var skipped atomic.Int64
	errs := make(chan error, n)
	okIDs := make(chan ActionID, n)
	skipIDs := make(chan ActionID, n)
	readers := make([]*blockingReadSeeker, n)

	for i := 0; i < n; i++ {
		readers[i] = &blockingReadSeeker{
			Reader: bytes.NewReader(bytes.Repeat([]byte{byte(i)}, 100)),
			onFirst: func() {
				entered <- struct{}{}
			},
			gate: gate,
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := ActionID(dummyID(500 + i))
			_, _, err := c.PutOptional(id, readers[i])
			if errors.Is(err, ErrSkipped) {
				skipped.Add(1)
				skipIDs <- id
				return
			}
			if err != nil {
				errs <- err
				return
			}
			stored.Add(1)
			okIDs <- id
		}(i)
	}

	// Wait for the 5 allowed writes to reserve capacity and block in Read,
	// and for the remaining 11 writes to skip without reading.
	for i := 0; i < maxInflight; i++ {
		<-entered
	}
	for i := 0; i < n-maxInflight; i++ {
		<-skipIDs
	}
	close(gate)
	wg.Wait()
	close(errs)
	close(okIDs)
	close(skipIDs)

	for err := range errs {
		t.Errorf("unexpected error: %v", err)
	}
	if got := stored.Load(); got != maxInflight {
		t.Fatalf("stored = %d, want %d (skipped=%d)", got, maxInflight, skipped.Load())
	}
	if got := skipped.Load(); got != n-maxInflight {
		t.Fatalf("skipped = %d, want %d", got, n-maxInflight)
	}
	for id := range okIDs {
		if _, _, err := GetFile(c, id); err != nil {
			t.Errorf("stored entry %x unreadable: %v", id, err)
		}
	}
	var zeroReadSkipped int
	for i, r := range readers {
		if r.reads.Load() == 0 {
			zeroReadSkipped++
			id := ActionID(dummyID(500 + i))
			if _, err := c.Get(id); err == nil {
				t.Errorf("skipped entry %x has dangling index", id)
			}
		}
	}
	if zeroReadSkipped != n-maxInflight {
		t.Fatalf("zeroReadSkipped = %d, want %d", zeroReadSkipped, n-maxInflight)
	}
}

func TestPutOptionalRequiredWriteStillReportsError(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := ActionID(dummyID(601))
	// Replace the target index file path with a directory so Put fails with a real error.
	if err := os.Mkdir(c.fileName(id, "a"), 0o777); err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Put(id, bytes.NewReader([]byte("must-fail")))
	if err == nil {
		t.Fatal("required Put succeeded unexpectedly")
	}
	if errors.Is(err, ErrSkipped) {
		t.Fatalf("required Put returned ErrSkipped: %v", err)
	}
}

func TestDiskAvailableBytesProbe(t *testing.T) {
	avail, ok := diskAvailableBytes(t.TempDir())
	if runtime.GOOS == "linux" {
		if !ok || avail == 0 {
			t.Fatalf("diskAvailableBytes on linux = (%d, %v), want (>0, true)", avail, ok)
		}
		return
	}
	if ok || avail != 0 {
		t.Fatalf("diskAvailableBytes on %s = (%d, %v), want (0, false)", runtime.GOOS, avail, ok)
	}
}
