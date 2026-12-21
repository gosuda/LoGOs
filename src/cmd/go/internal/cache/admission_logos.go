// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"cmd/go/internal/lockedfile"
)

const (
	defaultTrialHistorySlots = 4096
	maxTrialHistorySlots     = 1 << 20
	maxSmallOptionalBytes    = int64(4 << 20)
	maxSharedOptionalBudgets = 32
	optionalPendingDirName   = "optional-pending"
	optionalBudgetLockName   = "optional-budget.lock"
	optionalPendingTTL       = 45 * time.Second
)

type optionalCopyKind int

const (
	optionalCopyArchive optionalCopyKind = iota
	optionalCopyExecutable
)

type optionalBudget struct {
	mu               sync.Mutex
	dir              string
	lock             *lockedfile.Mutex
	limit            int64
	usedBytes        func() int64
	pending          int
	committedTracked int64
	seen             map[ActionID]struct{}
	ring             []ActionID
	ringHead         int
}

var (
	optionalBudgetRegistryMu sync.Mutex
	optionalBudgetRegistry   = make(map[string]*optionalBudget)
	anyOptionalTrial         atomic.Bool
)

func releaseOptionalNoop(bool, int64) {}

func canonicalCacheDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(dir)
}

func sharedOptionalBudget(dir string, create bool) *optionalBudget {
	key := canonicalCacheDir(dir)
	optionalBudgetRegistryMu.Lock()
	defer optionalBudgetRegistryMu.Unlock()
	if b := optionalBudgetRegistry[key]; b != nil || !create {
		return b
	}
	if len(optionalBudgetRegistry) >= maxSharedOptionalBudgets {
		for path, b := range optionalBudgetRegistry {
			b.mu.Lock()
			idle := b.pending == 0
			b.mu.Unlock()
			if idle {
				delete(optionalBudgetRegistry, path)
				break
			}
		}
	}
	b := &optionalBudget{dir: key, lock: lockedfile.MutexAt(filepath.Join(key, optionalBudgetLockName))}
	optionalBudgetRegistry[key] = b
	return b
}

func (c *DiskCache) attachSharedOptionalBudget() {
	if b := sharedOptionalBudget(c.dir, false); b != nil {
		c.budget.Store(b)
	}
}

func (c *DiskCache) configureOptionalBudgetTrial(limit int64, historySlots int, usedBytes func() int64) bool {
	if limit <= 0 {
		return false
	}
	if historySlots <= 0 {
		historySlots = defaultTrialHistorySlots
	}
	historySlots = min(historySlots, maxTrialHistorySlots)
	b := sharedOptionalBudget(c.dir, true)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.limit = limit
	b.usedBytes = usedBytes
	if len(b.ring) != historySlots {
		b.seen = make(map[ActionID]struct{}, historySlots)
		b.ring = make([]ActionID, historySlots)
		b.ringHead = 0
	}
	anyOptionalTrial.Store(true)
	c.budget.Store(b)
	return true
}

func (c *DiskCache) optionalBudgetEnabled() bool {
	if c.budget.Load() == nil && anyOptionalTrial.Load() {
		c.attachSharedOptionalBudget()
	}
	return c.budget.Load() != nil
}

func satAddInt64(a, b int64) int64 {
	if b > math.MaxInt64-a {
		return math.MaxInt64
	}
	return a + b
}

func optionalCharge(payload int64) int64 {
	return satAddInt64(max(payload, 0), entrySize)
}

func (b *optionalBudget) admitLocked(key ActionID, payload, charge, used int64) bool {
	_, seen := b.seen[key]
	if !seen {
		if len(b.seen) == len(b.ring) {
			delete(b.seen, b.ring[b.ringHead])
		}
		b.ring[b.ringHead] = key
		b.ringHead = (b.ringHead + 1) % len(b.ring)
		b.seen[key] = struct{}{}
	}
	small := min(max(1, b.limit/32), maxSmallOptionalBytes)
	return used <= b.limit-charge && (payload <= small || seen)
}

func sharedPendingName(key ActionID, charged int64, kind optionalCopyKind, token string) string {
	return fmt.Sprintf("%x-%d-%d-%s", key, charged, kind, token)
}

func optionalOwnerGone(token string) bool {
	owner, _, _ := strings.Cut(token, ".")
	pid, err := strconv.Atoi(owner)
	if err != nil || pid <= 0 {
		return true
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return errors.Is(err, os.ErrProcessDone)
	}
	defer p.Release()
	return errors.Is(p.Signal(syscall.Signal(0)), os.ErrProcessDone)
}

func (b *optionalBudget) measureLocked() (int64, error) {
	if b.usedBytes != nil {
		used := b.usedBytes()
		if used < 0 {
			return 0, errors.New("cache usage unavailable")
		}
		return used, nil
	}
	var used int64
	err := filepath.WalkDir(b.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			used = satAddInt64(used, info.Size())
		}
		return nil
	})
	return used, err
}

type optionalMarker struct {
	key       ActionID
	charge    int64
	committed bool
}

func readOptionalMarker(dir string, e fs.DirEntry) (optionalMarker, error) {
	var m optionalMarker
	parts := strings.SplitN(e.Name(), "-", 4)
	if len(parts) != 4 || len(parts[0]) != hexSize {
		return m, fmt.Errorf("invalid optional reservation %q", e.Name())
	}
	if _, err := hex.Decode(m.key[:], []byte(parts[0])); err != nil {
		return m, err
	}
	n, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || n <= 0 {
		return m, fmt.Errorf("invalid optional charge %q", parts[1])
	}
	m.charge = n
	m.committed = parts[3] == "committed"
	if m.committed {
		return m, nil
	}
	info, err := e.Info()
	if err != nil {
		return m, err
	}
	if time.Since(info.ModTime()) > optionalPendingTTL && optionalOwnerGone(parts[3]) {
		return optionalMarker{}, os.Remove(filepath.Join(dir, e.Name()))
	}
	return m, nil
}

func (b *optionalBudget) usageLocked(key ActionID) (used, same int64, err error) {
	used, err = b.measureLocked()
	if err != nil {
		return 0, 0, err
	}
	b.committedTracked = used
	dir := filepath.Join(b.dir, optionalPendingDirName)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return used, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	type charge struct{ pending, committed int64 }
	charges := make(map[ActionID]charge)
	for _, e := range entries {
		m, err := readOptionalMarker(dir, e)
		if err != nil {
			return 0, 0, err
		}
		cost := charges[m.key]
		if m.committed {
			cost.committed = max(cost.committed, m.charge)
		} else {
			cost.pending = max(cost.pending, m.charge)
		}
		charges[m.key] = cost
	}
	for id, cost := range charges {
		b.committedTracked = satAddInt64(b.committedTracked, cost.committed)
		charge := max(cost.pending, cost.committed)
		used = satAddInt64(used, charge)
		if id == key {
			same = charge
		}
	}
	return used, same, nil
}

func (c *DiskCache) admitOptionalOutput(key ActionID, out OutputID, size int64) (func(), bool) {
	b := c.budget.Load()
	b.mu.Lock()
	unlockFile, err := b.lock.Lock()
	if err != nil {
		b.mu.Unlock()
		return nil, false
	}
	unlock := func() {
		unlockFile()
		b.mu.Unlock()
	}
	used, _, err := b.usageLocked(key)
	if err != nil {
		unlock()
		return nil, false
	}
	payload, index := size, int64(entrySize)
	if info, err := os.Stat(c.fileName(out, "d")); err == nil && info.Mode().IsRegular() && info.Size() == size {
		payload = 0
	}
	if info, err := os.Stat(c.fileName(key, "a")); err == nil && info.Mode().IsRegular() && info.Size() == entrySize {
		index = 0
	}
	if payload > math.MaxInt64-index || !b.admitLocked(key, payload, payload+index, used) {
		unlock()
		return nil, false
	}
	return unlock, true
}

func (c *DiskCache) reserveOptional(key ActionID, size int64, kind optionalCopyKind) (func(bool, int64), bool) {
	if !c.optionalBudgetEnabled() {
		return releaseOptionalNoop, true
	}
	b := c.budget.Load()
	b.mu.Lock()
	defer b.mu.Unlock()
	unlock, err := b.lock.Lock()
	if err != nil {
		return releaseOptionalNoop, false
	}
	defer unlock()
	used, same, err := b.usageLocked(key)
	if size > math.MaxInt64-entrySize {
		return releaseOptionalNoop, false
	}
	charged := optionalCharge(size)
	payload := size
	if same > 0 {
		payload = 0
	}
	if err != nil || !b.admitLocked(key, payload, max(0, charged-same), used) {
		return releaseOptionalNoop, false
	}
	dir := filepath.Join(b.dir, optionalPendingDirName)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return releaseOptionalNoop, false
	}
	f, err := os.CreateTemp(dir, sharedPendingName(key, charged, kind, strconv.Itoa(os.Getpid())+"."))
	if err != nil {
		return releaseOptionalNoop, false
	}
	path := f.Name()
	if err := f.Close(); err != nil {
		os.Remove(path)
		return releaseOptionalNoop, false
	}
	b.pending++
	var settled atomic.Bool
	return func(committed bool, actual int64) {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.pending--
		unlock, err := b.lock.Lock()
		if err != nil {
			return
		}
		defer unlock()
		if !committed {
			os.Remove(path)
			return
		}
		if _, err := os.Stat(c.fileName(key, "a")); os.IsNotExist(err) {
			dest := filepath.Join(dir, sharedPendingName(key, optionalCharge(actual), kind, "committed"))
			if err := os.Rename(path, dest); err != nil {
				return
			}
		} else if err != nil {
			return
		} else {
			os.Remove(path)
		}
		if _, _, err := b.usageLocked(key); err != nil {
			b.committedTracked = -1
		}
	}, true
}

func (c *DiskCache) reserveOptionalWrite(key ActionID, size int64) (func(bool, int64), bool) {
	return c.reserveOptional(key, size, optionalCopyArchive)
}

func (c *DiskCache) reserveOptionalExecutable(key ActionID, size int64) (func(bool, int64), bool) {
	return c.reserveOptional(key, size, optionalCopyExecutable)
}
