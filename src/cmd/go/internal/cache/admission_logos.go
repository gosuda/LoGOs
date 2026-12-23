// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"encoding/hex"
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
	defaultTrialHistorySlots  = 4096
	maxTrialHistorySlots      = 1 << 20
	maxSmallOptionalBytes     = int64(4 << 20)
	maxSharedOptionalBudgets  = 32
	optionalPendingDirName    = "optional-pending"
	optionalHistoryDirName    = "optional-history"
	optionalBudgetLockName    = "optional-budget.lock"
	optionalOutputLockDirName = "optional-output-locks"
	optionalOutputLockStripes = 256
	optionalPendingTTL        = 45 * time.Second
	unknownOutputTag          = "x"
	optionalOutputFileSuffix  = "-d"
	optionalCommittedToken    = "committed"
)

type optionalCopyKind int

const (
	optionalCopyArchive optionalCopyKind = iota
	optionalCopyExecutable
)

type optionalMeasure func(visit func(path string, size int64)) error

type optionalBudget struct {
	mu               sync.Mutex
	dir              string
	lock             *lockedfile.Mutex
	outputLocks      [optionalOutputLockStripes]lockedfile.Mutex
	limit            int64
	measure          optionalMeasure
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
	for i := range b.outputLocks {
		b.outputLocks[i].Path = filepath.Join(key, optionalOutputLockDirName, fmt.Sprintf("%02x", i))
	}
	optionalBudgetRegistry[key] = b
	return b
}

func (c *DiskCache) attachSharedOptionalBudget() {
	if b := sharedOptionalBudget(c.dir, false); b != nil {
		c.budget.Store(b)
	}
}

func (c *DiskCache) configureOptionalBudgetTrial(limit int64, historySlots int, measure optionalMeasure) bool {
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
	b.measure = measure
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

func (b *optionalBudget) smallOptionalPayload() int64 {
	return min(max(1, b.limit/32), maxSmallOptionalBytes)
}

func (b *optionalBudget) admitLocked(key ActionID, payload, charge, used int64, persistentSeen bool) bool {
	_, seen := b.seen[key]
	if !seen {
		if len(b.seen) == len(b.ring) {
			delete(b.seen, b.ring[b.ringHead])
		}
		b.ring[b.ringHead] = key
		b.ringHead = (b.ringHead + 1) % len(b.ring)
		b.seen[key] = struct{}{}
	}
	return used <= b.limit-charge && (payload <= b.smallOptionalPayload() || seen || persistentSeen)
}

func (b *optionalBudget) optionalHistoryPath(key ActionID) string {
	return filepath.Join(b.dir, optionalHistoryDirName, hex.EncodeToString(key[:]))
}

func (b *optionalBudget) optionalHistorySeen(key ActionID) bool {
	info, err := os.Stat(b.optionalHistoryPath(key))
	return err == nil && info.Mode().IsRegular()
}

// noteOptionalHistory records large writes best-effort. A later command can
// then recognize a repeated artifact after this process's in-memory ring is gone.
func (b *optionalBudget) noteOptionalHistory(key ActionID) {
	slots := len(b.ring)
	if slots == 0 {
		return
	}
	dir := filepath.Join(b.dir, optionalHistoryDirName)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return
	}
	path := b.optionalHistoryPath(key)
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		if err := os.WriteFile(path, nil, 0o666); err != nil {
			return
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= slots {
		return
	}
	type historyFile struct {
		name    string
		modtime time.Time
	}
	files := make([]historyFile, 0, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && info.Mode().IsRegular() {
			files = append(files, historyFile{entry.Name(), info.ModTime()})
		}
	}
	for len(files) > slots {
		oldest := 0
		for i := range files {
			if files[i].modtime.Before(files[oldest].modtime) {
				oldest = i
			}
		}
		os.Remove(filepath.Join(dir, files[oldest].name))
		files = append(files[:oldest], files[oldest+1:]...)
	}
}

func optionalOutputTag(out *OutputID) string {
	if out == nil {
		return unknownOutputTag
	}
	return hex.EncodeToString(out[:])
}

func optionalOutputStripe(out OutputID) int {
	return int(out[0])
}

func (b *optionalBudget) lockOutput(out *OutputID) (func(), error) {
	if out == nil {
		return func() {}, nil
	}
	if err := os.MkdirAll(filepath.Join(b.dir, optionalOutputLockDirName), 0o777); err != nil {
		return nil, err
	}
	return b.outputLocks[optionalOutputStripe(*out)].Lock()
}

func optionalOwnerGone(token string) bool {
	owner, _, _ := strings.Cut(token, ".")
	pid, err := strconv.Atoi(owner)
	if err != nil || pid <= 0 {
		return true
	}
	return optionalProcessGone(pid)
}

func (b *optionalBudget) walkLocked(visit func(path string, size int64)) error {
	return b.walkUsageLocked(func(path string, logical, _ int64) {
		visit(path, logical)
	})
}

func (b *optionalBudget) walkUsageLocked(visit func(path string, logical, allocated int64)) error {
	if b.measure != nil {
		return b.measure(func(path string, size int64) {
			visit(path, size, size)
		})
	}
	return listManagedFiles(b.dir, func(f managedFile) {
		visit(f.path, f.size.logical, f.size.allocated)
	})
}

func optionalOutputFileTag(path string) (string, bool) {
	name := filepath.Base(path)
	if len(name) != hexSize+len(optionalOutputFileSuffix) || !strings.HasSuffix(name, optionalOutputFileSuffix) {
		return "", false
	}
	return name[:hexSize], true
}

type optionalMarker struct {
	key       ActionID
	tag       string
	payload   int64
	index     int64
	kind      optionalCopyKind
	committed bool
}

func (m optionalMarker) name(token string) string {
	return fmt.Sprintf("%x-%s-%d-%d-%d-%s", m.key, m.tag, m.payload, m.index, m.kind, token)
}

func parseOptionalCharge(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid optional charge %q", s)
	}
	return n, nil
}

func readOptionalMarker(dir string, e fs.DirEntry) (m optionalMarker, live bool, err error) {
	parts := strings.SplitN(e.Name(), "-", 6)
	if len(parts) != 6 || len(parts[0]) != hexSize || (parts[1] != unknownOutputTag && len(parts[1]) != hexSize) {
		return m, false, fmt.Errorf("invalid optional reservation %q", e.Name())
	}
	if _, err := hex.Decode(m.key[:], []byte(parts[0])); err != nil {
		return m, false, err
	}
	m.tag = parts[1]
	if m.payload, err = parseOptionalCharge(parts[2]); err != nil {
		return m, false, err
	}
	if m.index, err = parseOptionalCharge(parts[3]); err != nil {
		return m, false, err
	}
	if (m.payload == 0 && m.index == 0) || m.payload > math.MaxInt64-m.index {
		return m, false, fmt.Errorf("invalid optional reservation %q", e.Name())
	}
	m.committed = parts[5] == optionalCommittedToken
	if m.committed {
		return m, true, nil
	}
	info, err := e.Info()
	if err != nil {
		return m, false, err
	}
	if time.Since(info.ModTime()) > optionalPendingTTL && optionalOwnerGone(parts[5]) {
		return m, false, os.Remove(filepath.Join(dir, e.Name()))
	}
	return m, true, nil
}

func (b *optionalBudget) usageLocked(key ActionID, tag string) (used, allocated, same, present int64, err error) {
	dir := filepath.Join(b.dir, optionalPendingDirName)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return 0, 0, 0, 0, err
	}
	type owner struct {
		key ActionID
		tag string
	}
	type charges struct{ pendingPayload, pendingIndex, committedPayload, committedIndex int64 }
	owners := make(map[owner]charges, len(entries))
	stored := make(map[string]int64)
	if tag != unknownOutputTag {
		stored[tag] = 0
	}
	for _, e := range entries {
		m, live, err := readOptionalMarker(dir, e)
		if err != nil {
			return 0, 0, 0, 0, err
		}
		if !live {
			continue
		}
		o := owner{m.key, m.tag}
		c := owners[o]
		if m.committed {
			c.committedPayload = max(c.committedPayload, m.payload)
			c.committedIndex = max(c.committedIndex, m.index)
		} else {
			c.pendingPayload = max(c.pendingPayload, m.payload)
			c.pendingIndex = max(c.pendingIndex, m.index)
		}
		owners[o] = c
		if m.tag != unknownOutputTag {
			stored[m.tag] = 0
		}
	}
	err = b.walkUsageLocked(func(path string, logical, blocks int64) {
		used = satAddInt64(used, logical)
		allocated = satAddInt64(allocated, blocks)
		if t, ok := optionalOutputFileTag(path); ok {
			if _, tracked := stored[t]; tracked {
				stored[t] = logical
			}
		}
	})
	if err != nil {
		return 0, 0, 0, 0, err
	}
	b.committedTracked = used
	for o, c := range owners {
		have := stored[o.tag]
		committed := satAddInt64(max(0, c.committedPayload-have), c.committedIndex)
		pending := satAddInt64(max(0, c.pendingPayload-have), c.pendingIndex)
		b.committedTracked = satAddInt64(b.committedTracked, committed)
		charge := max(pending, committed)
		used = satAddInt64(used, charge)
		if o == (owner{key, tag}) {
			same = charge
		}
	}
	return used, allocated, same, stored[tag], nil
}

func (c *DiskCache) reserveOptional(key ActionID, size int64, kind optionalCopyKind, out *OutputID) (settle func(bool, int64), admitted bool) {
	if !c.optionalBudgetEnabled() {
		return releaseOptionalNoop, true
	}
	if size > math.MaxInt64-entrySize {
		return releaseOptionalNoop, false
	}
	b := c.budget.Load()
	unlockOutput, err := b.lockOutput(out)
	if err != nil {
		return releaseOptionalNoop, false
	}
	r, admitted := c.admitOptional(b, optionalMarker{key: key, tag: optionalOutputTag(out), payload: max(size, 0), index: entrySize, kind: kind})
	if !admitted {
		unlockOutput()
		return releaseOptionalNoop, false
	}
	var settled atomic.Bool
	return func(committed bool, actual int64) {
		if !settled.CompareAndSwap(false, true) {
			return
		}
		defer unlockOutput()
		c.settleOptional(b, r, committed, actual)
	}, true
}

type optionalReservation struct {
	marker optionalMarker
	path   string
}

func (c *DiskCache) admitOptional(b *optionalBudget, m optionalMarker) (optionalReservation, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	unlock, err := b.lock.Lock()
	if err != nil {
		return optionalReservation{}, false
	}
	defer unlock()
	used, allocated, same, present, err := b.usageLocked(m.key, m.tag)
	if err != nil {
		return optionalReservation{}, false
	}
	c.noteFootprint(allocated)
	missing := m.payload
	if m.tag != unknownOutputTag {
		if missing = max(0, m.payload-present); missing == 0 {
			m.payload = 0
		}
		if info, err := os.Stat(c.fileName(m.key, "a")); err == nil && info.Mode().IsRegular() && info.Size() == entrySize {
			m.index = 0
		}
	}
	charged, unshared := missing+m.index, m.payload
	if same > 0 {
		unshared = 0
	}
	large := unshared > b.smallOptionalPayload()
	persistentSeen := large && b.optionalHistorySeen(m.key)
	if !b.admitLocked(m.key, unshared, max(0, charged-same), used, persistentSeen) {
		if large {
			b.noteOptionalHistory(m.key)
		}
		return optionalReservation{}, false
	}
	if large {
		b.noteOptionalHistory(m.key)
	}
	r := optionalReservation{marker: m}
	if charged > 0 {
		if r.path, err = b.createPendingMarker(m); err != nil {
			return optionalReservation{}, false
		}
	}
	b.pending++
	return r, true
}

func (b *optionalBudget) createPendingMarker(m optionalMarker) (string, error) {
	dir := filepath.Join(b.dir, optionalPendingDirName)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, m.name(strconv.Itoa(os.Getpid())+"."))
	if err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (c *DiskCache) settleOptional(b *optionalBudget, r optionalReservation, committed bool, actual int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pending--
	if r.path == "" {
		return
	}
	unlock, err := b.lock.Lock()
	if err != nil {
		return
	}
	defer unlock()
	if !committed {
		os.Remove(r.path)
		return
	}
	if err := c.recordOptionalCommitLocked(b, r, actual); err != nil {
		return
	}
	if _, _, _, _, err := b.usageLocked(r.marker.key, r.marker.tag); err != nil {
		b.committedTracked = -1
	}
}

func (c *DiskCache) recordOptionalCommitLocked(b *optionalBudget, r optionalReservation, actual int64) error {
	_, err := os.Stat(c.fileName(r.marker.key, "a"))
	if err == nil {
		return os.Remove(r.path)
	}
	if !os.IsNotExist(err) {
		return err
	}
	m := r.marker
	if m.payload > 0 {
		m.payload = min(max(m.payload, actual), math.MaxInt64-m.index)
	}
	return os.Rename(r.path, filepath.Join(b.dir, optionalPendingDirName, m.name(optionalCommittedToken)))
}

func (c *DiskCache) reserveOptionalWrite(key ActionID, size int64) (func(bool, int64), bool) {
	return c.reserveOptional(key, size, optionalCopyArchive, nil)
}

func (c *DiskCache) reserveOptionalExecutable(key ActionID, size int64) (func(bool, int64), bool) {
	return c.reserveOptional(key, size, optionalCopyExecutable, nil)
}
