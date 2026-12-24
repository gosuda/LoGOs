// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strconv"
)

// RunCacheTrialEnv opts executables cached by "go run" and "logos run"
// into the shared optional-cache trial budget. Its value is the budget
// limit in bytes. Unset, empty, unparsable, or non-positive means the
// trial is off and run executables follow the plain PutExecutable path.
const RunCacheTrialEnv = "LOGOS_RUN_CACHE_TRIAL_BYTES"

// RunCacheTrialLimit returns the trial budget limit in bytes enabled by
// RunCacheTrialEnv, or 0 when the trial is off.
func RunCacheTrialLimit() int64 {
	s := os.Getenv(RunCacheTrialEnv)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// UseOptionalExecutableCache reports whether "go run" and "logos run" should
// store linked executables through PutExecutableOptional. It is enabled by
// default whenever the default DiskCache has an active cache budget, and can
// also be explicitly overridden via RunCacheTrialEnv.
func UseOptionalExecutableCache() bool {
	if RunCacheTrialLimit() > 0 {
		return true
	}
	dc, ok := Default().(*DiskCache)
	return ok && dc.optionalBudgetEnabled()
}

func (c *DiskCache) configureOptionalTrialFromEnv() {
	if limit := RunCacheTrialLimit(); limit > 0 {
		if b := c.budget.Load(); b == nil || b.limit != limit || b.execLimit != 0 {
			c.configureOptionalBudgetTrial(limit, 0, nil)
		}
		return
	}
}

func (c *DiskCache) recordExecutableSighting(id ActionID, size int64) {
	c.recordOptionalSighting(id, size)
}

func executableEstimateSize(file io.ReadSeeker) (int64, error) {
	estSize, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if estSize < 0 {
		return 0, fmt.Errorf("negative file size %d", estSize)
	}
	return estSize, nil
}

func hashOptionalExecutable(file io.ReadSeeker) (OutputID, int64, error) {
	h := sha256.New()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return OutputID{}, 0, err
	}
	size, err := copyToHash(h, file)
	if err != nil {
		return OutputID{}, 0, err
	}
	if size < 0 {
		return OutputID{}, 0, fmt.Errorf("negative file size %d", size)
	}
	var out OutputID
	h.Sum(out[:0])
	return out, size, nil
}

// PutExecutableOptional is PutExecutable for optional outputs: it stores
// the executable unless the shared trial admission or the free-space
// floor rejects it. A rejection returns ErrSkipped and leaves no
// cached output behind. In verify mode it delegates to PutExecutable.
func (c *DiskCache) PutExecutableOptional(id ActionID, name string, file io.ReadSeeker) (OutputID, int64, error) {
	if name == "" {
		panic("PutExecutableOptional called without a name")
	}
	file, policy := unwrapPutReader(file)
	if verify && policy.allowVerify() {
		return c.put(id, name, file, policy&^putQuiet)
	}
	c.configureOptionalTrialFromEnv()

	estSize, err := executableEstimateSize(file)
	if err != nil {
		return OutputID{}, 0, err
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

	out, size, err := hashOptionalExecutable(file)
	if err != nil {
		invalidate = true
		return OutputID{}, 0, err
	}
	if uint64(size) > reserved {
		c.freeSpace.release(reserved, 0, false)
		holding = false
		if !c.freeSpace.acquire(c.dir, uint64(size)) {
			return OutputID{}, 0, ErrSkipped
		}
		reserved = uint64(size)
		holding = true
	}

	settle, admitted := c.reserveOptionalExecutable(id, size, &out)
	if !admitted {
		c.recordExecutableSighting(id, size)
		return OutputID{}, 0, ErrSkipped
	}
	stored := false
	defer func() { settle(stored, size) }()

	if err := c.copyFile(file, name, out, size, 0o777); err != nil {
		invalidate = true
		return out, size, err
	}
	if err := c.writeIndexEntry(id, out, size, policy); err != nil {
		invalidate = true
		return out, size, err
	}
	written = uint64(size)
	stored = true
	return out, size, nil
}
