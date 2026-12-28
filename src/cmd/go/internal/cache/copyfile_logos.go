// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cmd/go/internal/base"
)

const (
	payloadTempPrefix   = ".logos-tmp-d-"
	stalePayloadTempAge = 5 * time.Minute
)

var emptySHA256 = OutputID(sha256.Sum256(nil))

func isShardPayloadTempFile(name string) bool {
	return strings.HasPrefix(name, payloadTempPrefix)
}

func verifyExistingPayload(path string, out OutputID, size int64) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	if size == 0 {
		return out == emptySHA256
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	h := sha256.New()
	copyToHash(h, f)
	_ = f.Close()
	var got OutputID
	h.Sum(got[:0])
	return got == out
}

func isBrokenZeroBytePayload(name string, size int64) bool {
	if size != 0 || len(name) != hexSize+2 || !strings.HasSuffix(name, "-d") || !lowerHex(name[:hexSize]) {
		return false
	}
	var out OutputID
	if _, err := hex.Decode(out[:], []byte(name[:hexSize])); err != nil {
		return false
	}
	return out != emptySHA256
}

// logosCopyFile writes file into the cache at <OutputID>-d (or
// <OutputID>-d/<executableName>), holding back the final byte until SHA-256
// verification succeeds so partial in-progress copies remain observable to
// optional-budget deduplication while unlinking failed or mismatched writes
// immediately instead of leaving 0-byte orphan payloads or empty executable
// subdirectories behind.
func (c *DiskCache) logosCopyFile(file io.ReadSeeker, executableName string, out OutputID, size int64, perm os.FileMode) error {
	if size < 0 {
		return fmt.Errorf("invalid cache payload size %d", size)
	}
	entryPath := c.fileName(out, "d")
	name := entryPath
	info, err := os.Stat(name)
	if executableName != "" {
		if err != nil {
			if !os.IsNotExist(err) {
				return err
			}
			if err := os.Mkdir(entryPath, 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			if info, err = os.Stat(entryPath); err != nil {
				return err
			}
		}
		if !info.IsDir() {
			return errors.New("internal error: invalid binary cache entry: not a directory")
		}
		name = filepath.Join(entryPath, executableName)
		info, err = os.Stat(name)
	}
	if err == nil && info.Mode().IsRegular() && info.Size() == size {
		if verifyExistingPayload(name, out, size) {
			c.keepReused(out)
			return nil
		}
	}

	c.touchedPayloadShards[out[0]].Store(true)
	mode := os.O_RDWR | os.O_CREATE
	if err == nil && info.Size() > size {
		mode |= os.O_TRUNC
	}
	f, err := os.OpenFile(name, mode, perm)
	if err != nil {
		if base.IsETXTBSY(err) {
			return nil
		}
		return err
	}

	cleanupFailed := func() {
		_ = f.Truncate(0)
		_ = f.Close()
		if !verifyExistingPayload(name, out, size) {
			_ = os.Remove(name)
			if executableName != "" {
				_ = os.Remove(entryPath)
			}
		}
		c.invalidateBudgetShard(out[0])
	}

	if size == 0 {
		if out != emptySHA256 {
			cleanupFailed()
			return fmt.Errorf("file content changed underfoot")
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(name)
			if executableName != "" {
				_ = os.Remove(entryPath)
			}
			c.invalidateBudgetShard(out[0])
			return err
		}
		now := c.now()
		_ = os.Chtimes(name, now, now)
		c.invalidateBudgetShard(out[0])
		return nil
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		cleanupFailed()
		return err
	}
	h := sha256.New()
	w := io.MultiWriter(f, h)
	if err := copyFilePrefix(w, file, size-1); err != nil {
		cleanupFailed()
		return err
	}
	var last [1]byte
	if _, err := io.ReadFull(file, last[:]); err != nil {
		cleanupFailed()
		return err
	}
	h.Write(last[:])
	var got OutputID
	h.Sum(got[:0])
	if got != out {
		cleanupFailed()
		return fmt.Errorf("file content changed underfoot")
	}
	if _, err := f.Write(last[:]); err != nil {
		cleanupFailed()
		return err
	}
	if err := f.Close(); err != nil {
		if !verifyExistingPayload(name, out, size) {
			_ = os.Remove(name)
			if executableName != "" {
				_ = os.Remove(entryPath)
			}
		}
		c.invalidateBudgetShard(out[0])
		return err
	}
	now := c.now()
	_ = os.Chtimes(name, now, now)
	c.invalidateBudgetShard(out[0])
	return nil
}

func (c *DiskCache) releaseAtExit() {
	if c == nil {
		return
	}
	c.releaseSweepLease()
	if !c.postCleanedOnExit.Load() {
		c.cleanPostCompilationJunk()
	}
}

func (c *DiskCache) cleanPayloadStaging() {
	if c == nil || c.dir == "" {
		return
	}
	c.activeTempPayloads.Range(func(key, _ any) bool {
		if path, ok := key.(string); ok && path != "" {
			_ = os.Remove(path)
		}
		c.activeTempPayloads.Delete(key)
		return true
	})
	now := c.now()
	for i := range 256 {
		if !c.touchedPayloadShards[i].Swap(false) {
			continue
		}
		shardDir := filepath.Join(c.dir, shardHexNames[i])
		entries, err := os.ReadDir(shardDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if isShardPayloadTempFile(name) && !e.IsDir() {
				if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > stalePayloadTempAge {
					_ = os.Remove(filepath.Join(shardDir, name))
				}
				continue
			}
			if !e.IsDir() && len(name) == hexSize+2 && strings.HasSuffix(name, "-d") {
				if info, err := e.Info(); err == nil && info.Mode().IsRegular() && isBrokenZeroBytePayload(name, info.Size()) && now.Sub(info.ModTime()) > stalePayloadTempAge {
					if os.Remove(filepath.Join(shardDir, name)) == nil {
						c.invalidateBudgetShard(byte(i))
					}
				}
			}
		}
	}
}
