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
	"strings"
	"testing"
	"time"
)

type errAtOffsetReadSeeker struct {
	data   []byte
	pos    int64
	failAt int64
}

func (r *errAtOffsetReadSeeker) Read(p []byte) (int, error) {
	if r.pos >= r.failAt {
		return 0, errors.New("injected read failure")
	}
	if r.pos >= int64(len(r.data)) {
		return 0, io.EOF
	}
	limit := min(int64(len(p)), r.failAt-r.pos, int64(len(r.data))-r.pos)
	n := copy(p, r.data[r.pos:r.pos+limit])
	r.pos += int64(n)
	if r.pos >= r.failAt {
		return n, errors.New("injected read failure")
	}
	return n, nil
}

func (r *errAtOffsetReadSeeker) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = int64(len(r.data)) + offset
	default:
		return 0, errors.New("bad whence")
	}
	r.pos = next
	return next, nil
}

func TestCopyFileUnlinksFailedAndMismatchedPayloads(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	payload := bytes.Repeat([]byte("verified-cache-payload-"), 512)
	out := OutputID(sha256.Sum256(payload))

	// 1. Mid-stream failure unlinks partial regular payload instead of leaving a 0-byte orphan.
	broken := &errAtOffsetReadSeeker{data: payload, failAt: int64(len(payload) / 2)}
	if err := c.copyFile(broken, "", out, int64(len(payload)), 0o666); err == nil {
		t.Fatal("copyFile unexpectedly succeeded on failing reader")
	}
	target := c.fileName(out, "d")
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("failed regular copy left orphan payload at %s: err=%v", target, err)
	}

	// 2. Hash mismatch on executable payload removes both the inner file and empty <OutputID>-d/ dir.
	wrongOut := out
	wrongOut[3] ^= 0xff
	if err := c.copyFile(bytes.NewReader(payload), "app", wrongOut, int64(len(payload)), 0o777); err == nil {
		t.Fatal("copyFile unexpectedly succeeded on mismatched hash")
	}
	execDir := c.fileName(wrongOut, "d")
	if _, err := os.Lstat(execDir); !os.IsNotExist(err) {
		t.Fatalf("failed executable copy left empty directory at %s: err=%v", execDir, err)
	}

	// 3. Valid empty payload (sha256("")) and non-empty payload commit cleanly.
	if err := c.copyFile(bytes.NewReader(nil), "", emptySHA256, 0, 0o666); err != nil {
		t.Fatalf("empty payload copyFile failed: %v", err)
	}
	if info, err := os.Stat(c.fileName(emptySHA256, "d")); err != nil || info.Size() != 0 {
		t.Fatalf("valid empty payload missing: %v, %v", info, err)
	}

	if err := c.copyFile(bytes.NewReader(payload), "", out, int64(len(payload)), 0o666); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("published payload mismatch: err=%v len=%d", err, len(got))
	}
}

func TestAutoCleanStalePayloadJunkAndDualPut(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	shard0 := filepath.Join(dir, "00")
	staleTmp := filepath.Join(shard0, payloadTempPrefix+"999999-1-0")
	freshTmp := filepath.Join(shard0, payloadTempPrefix+"999999-2-0")
	staleZeroPayload := filepath.Join(shard0, "00"+strings.Repeat("a", hexSize-2)+"-d")
	if err := os.WriteFile(staleTmp, []byte("abandoned"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshTmp, []byte("in-flight"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleZeroPayload, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-stalePayloadTempAge - time.Minute)
	for _, p := range []string{staleTmp, staleZeroPayload} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}

	emptyExecDir := filepath.Join(shard0, strings.Repeat("0", hexSize)+"-d")
	if err := os.Mkdir(emptyExecDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(emptyExecDir, old, old); err != nil {
		t.Fatal(err)
	}

	c.touchedPayloadShards[0].Store(true)
	c.cleanPostCompilationJunk()
	if _, err := os.Lstat(staleTmp); !os.IsNotExist(err) {
		t.Fatalf("stale payload staging file still exists after post-compilation clean: %v", err)
	}
	if _, err := os.Lstat(staleZeroPayload); !os.IsNotExist(err) {
		t.Fatalf("stale 0-byte non-empty-hash payload survived post-compilation clean: %v", err)
	}
	if _, err := os.Lstat(freshTmp); err != nil {
		t.Fatalf("fresh payload staging file removed prematurely: %v", err)
	}

	// Re-create stale junk and verify trimSubdirJunk sweeps stale temp, stale 0-byte payload, and empty exec dir.
	if err := os.WriteFile(staleTmp, []byte("abandoned-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleZeroPayload, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{staleTmp, staleZeroPayload} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	c.trimSubdir(shard0, time.Now().Add(-24*time.Hour))
	if _, err := os.Lstat(staleTmp); !os.IsNotExist(err) {
		t.Fatalf("stale payload staging file survived trimSubdir: %v", err)
	}
	if _, err := os.Lstat(staleZeroPayload); !os.IsNotExist(err) {
		t.Fatalf("stale 0-byte payload survived trimSubdir: %v", err)
	}
	if _, err := os.Lstat(emptyExecDir); !os.IsNotExist(err) {
		t.Fatalf("empty executable payload directory survived trimSubdir: %v", err)
	}
	if _, err := os.Lstat(freshTmp); err != nil {
		t.Fatalf("fresh payload staging file removed by trimSubdir: %v", err)
	}
	_ = os.Remove(freshTmp)

	// Verify PutBytesDualNoVerify and RemoveEntry.
	id1 := ActionID{0x10, 0x01}
	id2 := ActionID{0x20, 0x02}
	body := []byte("shared-test-output-payload\n")
	if err := PutBytesDualNoVerify(c, id1, id2, body); err != nil {
		t.Fatal(err)
	}
	for _, id := range []ActionID{id1, id2} {
		got, _, err := GetBytes(c, id)
		if err != nil || !bytes.Equal(got, body) {
			t.Fatalf("GetBytes(%x) = %q, %v; want %q", id[:4], got, err, body)
		}
	}
	RemoveEntry(c, id1)
	if _, err := c.Get(id1); err == nil {
		t.Fatal("expected id1 to be removed by RemoveEntry")
	}
	if got, _, err := GetBytes(c, id2); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("id2 unreadable after removing id1: %q, %v", got, err)
	}
}
