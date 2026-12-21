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
	unknownOutputTag         = "x"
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
	claims           map[OutputID]*optionalClaim
}

var (
	optionalBudgetRegistryMu sync.Mutex
	optionalBudgetRegistry   = make(map[string]*optionalBudget)
	anyOptionalTrial         atomic.Bool
)

type optionalClaim struct {
	sync.Mutex
	refs int
}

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
			idle := b.pending == 0 && len(b.claims) == 0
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

func optionalOutputTag(out *OutputID) string {
	if out == nil {
		return unknownOutputTag
	}
	return hex.EncodeToString(out[:])
}

func sharedPendingName(key ActionID, tag string, charged int64, kind optionalCopyKind, token string) string {
	return fmt.Sprintf("%x-%s-%d-%d-%s", key, tag, charged, kind, token)
}

func optionalOwnerGone(token string) bool {
	owner, _, _ := strings.Cut(token, ".")
	pid, err := strconv.Atoi(owner)
	if err != nil || pid <= 0 {
		return true
	}
	return optionalProcessGone(pid)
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
	tag       string
	charge    int64
	committed bool
}

func readOptionalMarker(dir string, e fs.DirEntry) (optionalMarker, error) {
	var m optionalMarker
	parts := strings.SplitN(e.Name(), "-", 5)
	if len(parts) != 5 || len(parts[0]) != hexSize || (parts[1] != unknownOutputTag && len(parts[1]) != hexSize) {
		return m, fmt.Errorf("invalid optional reservation %q", e.Name())
	}
	if _, err := hex.Decode(m.key[:], []byte(parts[0])); err != nil {
		return m, err
	}
	m.tag = parts[1]
	n, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || n <= 0 {
		return m, fmt.Errorf("invalid optional charge %q", parts[2])
	}
	m.charge = n
	m.committed = parts[4] == "committed"
	if m.committed {
		return m, nil
	}
	info, err := e.Info()
	if err != nil {
		return m, err
	}
	if time.Since(info.ModTime()) > optionalPendingTTL && optionalOwnerGone(parts[4]) {
		return optionalMarker{}, os.Remove(filepath.Join(dir, e.Name()))
	}
	return m, nil
}

func (b *optionalBudget) usageLocked(key ActionID, tag string) (used, same int64, err error) {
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
	type owner struct {
		key ActionID
		tag string
	}
	charges := make(map[owner]charge)
	for _, e := range entries {
		m, err := readOptionalMarker(dir, e)
		if err != nil {
			return 0, 0, err
		}
		o := owner{m.key, m.tag}
		cost := charges[o]
		if m.committed {
			cost.committed = max(cost.committed, m.charge)
		} else {
			cost.pending = max(cost.pending, m.charge)
		}
		charges[o] = cost
	}
	for o, cost := range charges {
		b.committedTracked = satAddInt64(b.committedTracked, cost.committed)
		charge := max(cost.pending, cost.committed)
		used = satAddInt64(used, charge)
		if o == (owner{key, tag}) {
			same = charge
		}
	}
	return used, same, nil
}

func (b *optionalBudget) claimOutput(out *OutputID) func() {
	if out == nil {
		return func() {}
	}
	b.mu.Lock()
	cl := b.claims[*out]
	if cl == nil {
		if b.claims == nil {
			b.claims = make(map[OutputID]*optionalClaim)
		}
		cl = new(optionalClaim)
		b.claims[*out] = cl
	}
	cl.refs++
	b.mu.Unlock()
	cl.Lock()
	return func() {
		cl.Unlock()
		b.mu.Lock()
		if cl.refs--; cl.refs == 0 {
			delete(b.claims, *out)
		}
		b.mu.Unlock()
	}
}

func (c *DiskCache) reserveOptional(key ActionID, size int64, kind optionalCopyKind, out *OutputID) (settle func(bool, int64), admitted bool) {
	if !c.optionalBudgetEnabled() {
		return releaseOptionalNoop, true
	}
	b := c.budget.Load()
	unclaim := sync.OnceFunc(b.claimOutput(out))
	defer func() {
		if !admitted {
			unclaim()
		}
	}()
	b.mu.Lock()
	defer b.mu.Unlock()
	unlock, err := b.lock.Lock()
	if err != nil {
		return releaseOptionalNoop, false
	}
	defer unlock()
	tag := optionalOutputTag(out)
	used, same, err := b.usageLocked(key, tag)
	if err != nil || size > math.MaxInt64-entrySize {
		return releaseOptionalNoop, false
	}
	payload, index := max(size, 0), int64(entrySize)
	if out != nil {
		if info, err := os.Stat(c.fileName(*out, "d")); err == nil && info.Mode().IsRegular() && info.Size() == size {
			payload = 0
		}
		if info, err := os.Stat(c.fileName(key, "a")); err == nil && info.Mode().IsRegular() && info.Size() == entrySize {
			index = 0
		}
	}
	charged, unshared := payload+index, payload
	if same > 0 {
		unshared = 0
	}
	if !b.admitLocked(key, unshared, max(0, charged-same), used) {
		return releaseOptionalNoop, false
	}
	if charged == 0 {
		return func(bool, int64) { unclaim() }, true
	}
	dir := filepath.Join(b.dir, optionalPendingDirName)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return releaseOptionalNoop, false
	}
	f, err := os.CreateTemp(dir, sharedPendingName(key, tag, charged, kind, strconv.Itoa(os.Getpid())+"."))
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
		defer unclaim()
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
		_, err = os.Stat(c.fileName(key, "a"))
		switch {
		case err == nil:
			os.Remove(path)
		case !os.IsNotExist(err):
			return
		default:
			commit := index
			if payload > 0 {
				commit = satAddInt64(index, max(payload, actual))
			}
			if err := os.Rename(path, filepath.Join(dir, sharedPendingName(key, tag, commit, kind, "committed"))); err != nil {
				return
			}
		}
		if _, _, err := b.usageLocked(key, tag); err != nil {
			b.committedTracked = -1
		}
	}, true
}

func (c *DiskCache) reserveOptionalWrite(key ActionID, size int64) (func(bool, int64), bool) {
	return c.reserveOptional(key, size, optionalCopyArchive, nil)
}

func (c *DiskCache) reserveOptionalExecutable(key ActionID, size int64) (func(bool, int64), bool) {
	return c.reserveOptional(key, size, optionalCopyExecutable, nil)
}
