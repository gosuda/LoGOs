// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSnapshotReads(t *testing.T) {
	paths := flag.Args()
	if len(paths) == 0 {
		dir := t.TempDir()
		a := sample(t, filepath.Join(dir, "a"), bytes.Repeat([]byte("a"), threshold+1))
		b := sample(t, filepath.Join(dir, "b"), append(bytes.Repeat([]byte("a"), threshold), 'b'))
		paths = []string{a, b, a, sample(t, filepath.Join(dir, "tiny"), []byte("tiny"))}
	}
	dir := t.TempDir()
	layout := materialize(t, dir, paths, 0)
	files, packed := packSnapshot(t, dir)
	r, err := measure(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != r.Files || packed.payload != r.Gear.UniqueBytes {
		t.Fatalf("packed %d outputs and %d unique bytes, want %d and %d", len(files), packed.payload, r.Files, r.Gear.UniqueBytes)
	}

	// All layouts consume and verify the same byte stream. Do a full warmup
	// before taking samples. Each order occurs equally often.
	buf := make([]byte, maxChunk)
	read := func(mode int) {
		for _, f := range files {
			if err := readSnapshot(dir, f, mode, buf); err != nil {
				t.Fatal(err)
			}
		}
	}
	for mode := range 3 {
		read(mode)
	}
	if *readRounds == 0 {
		return
	}
	if *readRounds < 0 || *readRounds%6 != 0 {
		t.Fatal("-read-rounds must be a positive multiple of six, or zero")
	}
	orders := [...][3]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}, {0, 2, 1}, {2, 0, 1}, {1, 0, 2}}
	var times [3][]time.Duration
	for i := range *readRounds {
		for _, mode := range orders[i%len(orders)] {
			start := time.Now()
			read(mode)
			times[mode] = append(times[mode], time.Since(start))
		}
	}
	blocks := [...]int64{layout.whole, layout.loose, packed.allocated}
	for mode, name := range []string{"whole", "loose", "packed"} {
		a := times[mode]
		slices.Sort(a)
		t.Logf("%s files=%d allocated=%d samples=%d p50=%s p95=%s", name, len(files), blocks[mode], len(a), a[(len(a)-1)/2], a[len(a)-1-len(a)/20])
	}
}

var readRounds = flag.Int("read-rounds", 0, "number of timed full-snapshot reads per layout (multiple of six)")

const (
	wholeMode = iota
	looseMode
	packedMode
)

type snapshotFile struct {
	whole, loose, packed string
	id                   digest
	large                bool
}

type packSize struct {
	allocated, payload int64
}

// Build a read-only pack in first-reference order. Each packed manifest
// adds an 8-byte offset to each loose reference. Readers need no index.
func packSnapshot(t *testing.T, dir string) ([]snapshotFile, packSize) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := os.Create(filepath.Join(dir, "payload"))
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	offsets := make(map[digest]int64)
	var files []snapshotFile
	var size packSize
	for _, entry := range entries {
		name, ok := strings.CutPrefix(entry.Name(), "whole-")
		if !ok {
			continue
		}
		id, err := hex.DecodeString(name)
		if err != nil || len(id) != sha256.Size {
			t.Fatalf("invalid output name %s", entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		f := snapshotFile{filepath.Join(dir, entry.Name()), filepath.Join(dir, "refs-"+name), filepath.Join(dir, "offsets-"+name), digest(id), info.Size() > threshold}
		files = append(files, f)
		if !f.large {
			size.allocated += info.Sys().(*syscall.Stat_t).Blocks * 512
			continue
		}
		refs, err := os.ReadFile(f.loose)
		if err != nil {
			t.Fatal(err)
		}
		const step = sha256.Size + 4
		if len(refs)%step != 0 {
			t.Fatal("partial loose reference")
		}
		var indexed []byte
		for len(refs) > 0 {
			id := digest(refs[:sha256.Size])
			start, found := offsets[id]
			if !found {
				start = size.payload
				data, err := os.ReadFile(filepath.Join(dir, hex.EncodeToString(id[:])))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := pack.Write(data); err != nil {
					t.Fatal(err)
				}
				offsets[id] = start
				size.payload += int64(len(data))
			}
			indexed = append(indexed, refs[:step]...)
			indexed = binary.LittleEndian.AppendUint64(indexed, uint64(start))
			refs = refs[step:]
		}
		size.allocated += storeFile(t, f.packed, bytes.NewReader(indexed))
	}
	if err := pack.Sync(); err != nil {
		t.Fatal(err)
	}
	info, err := pack.Stat()
	if err != nil {
		t.Fatal(err)
	}
	size.allocated += info.Sys().(*syscall.Stat_t).Blocks * 512
	return files, size
}

// Hash every restored stream, including whole-file reads. Reuse one
// payload buffer. Manifest reads and path construction remain timed.
func readSnapshot(dir string, f snapshotFile, mode int, buf []byte) error {
	h := sha256.New()
	if mode == wholeMode || !f.large {
		src, err := os.Open(f.whole)
		if err != nil {
			return err
		}
		defer src.Close()
		// Use the same scratch space instead of os.File.WriteTo's buffer.
		if _, err := io.CopyBuffer(h, struct{ io.Reader }{src}, buf); err != nil {
			return err
		}
	} else {
		const ref = sha256.Size + 4
		path, stride := f.loose, ref
		var pack *os.File
		if mode == packedMode {
			path, stride = f.packed, ref+8
			var err error
			pack, err = os.Open(filepath.Join(dir, "payload"))
			if err != nil {
				return err
			}
			defer pack.Close()
		}
		refs, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(refs)%stride != 0 {
			return fmt.Errorf("partial reference in %s", path)
		}
		for len(refs) > 0 {
			n := binary.LittleEndian.Uint32(refs[sha256.Size:ref])
			if n == 0 || n > maxChunk {
				return fmt.Errorf("bad chunk length %d in %s", n, path)
			}
			if mode == looseMode {
				src, err := os.Open(filepath.Join(dir, hex.EncodeToString(refs[:sha256.Size])))
				if err != nil {
					return err
				}
				_, err = io.ReadFull(src, buf[:n])
				src.Close()
				if err != nil {
					return err
				}
			} else {
				off := int64(binary.LittleEndian.Uint64(refs[ref:stride]))
				if _, err := pack.ReadAt(buf[:n], off); err != nil {
					return err
				}
			}
			h.Write(buf[:n])
			refs = refs[stride:]
		}
	}
	if digest(h.Sum(nil)) != f.id {
		return fmt.Errorf("restored bytes do not match %s", f.whole)
	}
	return nil
}

func TestTruncatedPack(t *testing.T) {
	dir := t.TempDir()
	path := sample(t, filepath.Join(dir, "input"), bytes.Repeat([]byte("a"), threshold+1))
	materialize(t, dir, []string{path}, 0)
	files, packed := packSnapshot(t, dir)
	if len(files) != 1 || packed.payload == 0 {
		t.Fatal("expected one packed output")
	}
	if err := os.Truncate(filepath.Join(dir, "payload"), packed.payload-1); err != nil {
		t.Fatal(err)
	}
	if err := readSnapshot(dir, files[0], packedMode, make([]byte, maxChunk)); err != io.EOF {
		t.Fatalf("read truncated pack: got %v, want EOF", err)
	}
}
