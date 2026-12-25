// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
)

const (
	// defaultMinFreeBytes is the minimum unprivileged free space that optional
	// archive writes try to leave available on the cache volume.
	defaultMinFreeBytes uint64 = 512 << 20 // 512 MiB

	// defaultFreeSpaceRecheckBytes forces a fresh free-space probe after this
	// many optional bytes have been written within a single command.
	defaultFreeSpaceRecheckBytes uint64 = 16 << 20 // 16 MiB

	// defaultLargeWriteBytes forces a fresh free-space probe before writing any
	// single optional archive at least this large.
	defaultLargeWriteBytes uint64 = 4 << 20 // 4 MiB
)

// ErrSkipped is returned by DiskCache.PutOptional when an optional write is
// skipped to preserve free space on the cache volume.
var ErrSkipped = errors.New("cache write skipped: insufficient free space")

type freeSpaceGuard struct {
	mu                sync.Mutex
	customLimits      bool
	minFreeBytes      uint64
	recheckBytes      uint64
	largeWriteBytes   uint64
	availableFn       func(dir string) (uint64, bool)
	checked           bool
	known             bool
	lastAvail         uint64
	writtenSinceCheck uint64
	inflight          uint64
}

func (g *freeSpaceGuard) limitsLocked() (minFree, recheck, large uint64) {
	if g.customLimits {
		return g.minFreeBytes, g.recheckBytes, g.largeWriteBytes
	}
	return defaultMinFreeBytes, defaultFreeSpaceRecheckBytes, defaultLargeWriteBytes
}

func (g *freeSpaceGuard) availableFuncLocked() func(string) (uint64, bool) {
	if g.availableFn != nil {
		return g.availableFn
	}
	return diskAvailableBytes
}

func (g *freeSpaceGuard) acquire(dir string, pending uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	minFree, recheck, large := g.limitsLocked()
	needProbe := !g.checked || g.writtenSinceCheck >= recheck || pending >= large
	if !needProbe && g.known {
		eff := satSub(g.lastAvail, satAdd(g.writtenSinceCheck, g.inflight))
		if eff < minFree || eff-minFree < pending {
			needProbe = true
		}
	}
	if needProbe {
		avail, ok := g.availableFuncLocked()(dir)
		g.checked = true
		g.known = ok
		g.lastAvail = avail
		g.writtenSinceCheck = 0
	}
	if g.known {
		eff := satSub(g.lastAvail, g.inflight)
		if eff < minFree || eff-minFree < pending {
			return false
		}
	}
	g.inflight = satAdd(g.inflight, pending)
	return true
}

func (g *freeSpaceGuard) release(reserved, written uint64, invalidate bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.inflight = satSub(g.inflight, reserved)
	g.writtenSinceCheck = satAdd(g.writtenSinceCheck, written)
	if invalidate {
		g.checked = false
	}
}

func satAdd(a, b uint64) uint64 {
	if b > math.MaxUint64-a {
		return math.MaxUint64
	}
	return a + b
}

func satSub(a, b uint64) uint64 {
	if b >= a {
		return 0
	}
	return a - b
}

// PutOptional stores the given output in the cache unless doing so would push
// the local cache volume's unprivileged free space below the safety floor.
// When skipped, it returns ErrSkipped without copying file contents or writing
// an action index entry.
//
// In GODEBUG=gocacheverify=1 mode (unless wrapped with PutNoVerify), it
// delegates to Put so determinism verification remains intact. Unknown
// free-space readings are never treated as zero.
func (c *DiskCache) PutOptional(id ActionID, file io.ReadSeeker) (OutputID, int64, error) {
	return c.putOptional(id, file, false)
}

// PutOptionalStandard is PutOptional for immutable standard-library packages:
// it still honors free-space floors and hard budget limits, while admitting
// large GOROOT archives such as runtime on first sight so a cold cache never
// recompiles standard packages twice.
func (c *DiskCache) PutOptionalStandard(id ActionID, file io.ReadSeeker) (OutputID, int64, error) {
	return c.putOptional(id, file, true)
}

func (c *DiskCache) putOptional(id ActionID, file io.ReadSeeker, trustedFirstSight bool) (OutputID, int64, error) {
	file, policy := unwrapPutReader(file)
	if verify && policy.allowVerify() {
		return c.put(id, "", file, policy)
	}

	estSize, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return OutputID{}, 0, err
	}
	if estSize < 0 {
		return OutputID{}, 0, fmt.Errorf("negative file size %d", estSize)
	}

	reserved := uint64(estSize)
	if !c.freeSpace.acquire(c.dir, reserved) {
		return OutputID{}, 0, ErrSkipped
	}
	holding := true
	var written uint64
	invalidate := false
	defer func() {
		if holding {
			c.freeSpace.release(reserved, written, invalidate)
		}
	}()

	h := sha256.New()
	if _, err := file.Seek(0, 0); err != nil {
		invalidate = true
		return OutputID{}, 0, err
	}
	size, err := copyToHash(h, file)
	if err != nil {
		invalidate = true
		return OutputID{}, 0, err
	}
	if size < 0 {
		invalidate = true
		return OutputID{}, 0, fmt.Errorf("negative file size %d", size)
	}
	if uint64(size) > reserved {
		// File grew after the initial size check; re-check before copying.
		c.freeSpace.release(reserved, 0, false)
		holding = false
		if !c.freeSpace.acquire(c.dir, uint64(size)) {
			return OutputID{}, 0, ErrSkipped
		}
		reserved = uint64(size)
		holding = true
	}

	var out OutputID
	h.Sum(out[:0])

	settle, admitted := c.reserveOptionalWithTrust(id, size, optionalCopyArchive, &out, trustedFirstSight)
	if !admitted {
		return OutputID{}, 0, ErrSkipped
	}
	stored := false
	defer func() { settle(stored, size) }()

	if err := c.copyFile(file, "", out, size, 0o666); err != nil {
		invalidate = true
		return out, size, err
	}
	err = c.writeIndexEntry(id, out, size, policy)
	if err != nil {
		invalidate = true
		return out, size, err
	}
	written = uint64(size)
	stored = true
	return out, size, nil
}
