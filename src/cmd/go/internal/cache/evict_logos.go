// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cmd/go/internal/lockedfile"
)

// tryLockExclusive and chtimesFunc are overridden only in tests to simulate
// unsupported locks or timestamp update errors.
var (
	tryLockExclusive = tryLockFileExclusive
	chtimesFunc      = os.Chtimes
)

const (
	defaultEvictTriggerRatio   = 0.90
	defaultEvictTargetRatio    = 0.75
	defaultOneUseGrace         = 2 * time.Hour
	defaultMixedVersionGrace   = trimInterval // 24h safety window for tools without lease signals
	defaultWriteCheckInterval  = 64 << 20     // 64 MiB between automatic exit checks
	defaultFruitlessBackoffMin = 5 * time.Minute
	defaultFruitlessBackoffMax = 1 * time.Hour
	maxReusedSeenEntries       = 65536
	staleLeaseWallGrace        = 5 * time.Second
	maxEntryReuseSpan          = 30 * 24 * time.Hour
	evictStateFileName         = "evict-state.txt"
	evictLockFileName          = "evict.lock"
	evictActiveDirName         = "active"
	evictReuseDirName          = "reuse"
)

// EvictPolicy configures reuse-aware eviction for a local DiskCache (#431).
//
// SoftBudgetBytes is injected by the caller (for example #449) and is never
// raised automatically to accommodate a single large build. When
// SoftBudgetBytes <= 0, budget-triggered sweeps are disabled and only the
// existing 24h/5d age-based Trim backstop runs.
type EvictPolicy struct {
	SoftBudgetBytes     int64
	TriggerRatio        float64
	TargetRatio         float64
	OneUseGrace         time.Duration // 0 => 2h default, <0 => 0
	MixedVersionGrace   time.Duration // 0 => 24h default, <0 => 0
	WriteCheckInterval  int64         // 0 => 64 MiB default, <0 => 0
	FruitlessBackoffMin time.Duration // 0 => 5m default, <0 => 0
	FruitlessBackoffMax time.Duration // 0 => 1h default, <0 => 0
	IgnoreBackoff       bool

	IsProtected         func(path string, info fs.FileInfo) bool
	DeferOptionalWrites func(reason string)
	DebugLog            func(msg string)
}

func (p EvictPolicy) normalized() EvictPolicy {
	if p.TriggerRatio <= 0 || p.TriggerRatio > 1 {
		p.TriggerRatio = defaultEvictTriggerRatio
	}
	if p.TargetRatio <= 0 {
		p.TargetRatio = defaultEvictTargetRatio
	}
	if p.TargetRatio > p.TriggerRatio {
		p.TargetRatio = p.TriggerRatio
	}
	if p.OneUseGrace == 0 {
		p.OneUseGrace = defaultOneUseGrace
	} else if p.OneUseGrace < 0 {
		p.OneUseGrace = 0
	}
	if p.MixedVersionGrace == 0 {
		p.MixedVersionGrace = defaultMixedVersionGrace
	} else if p.MixedVersionGrace < 0 {
		p.MixedVersionGrace = 0
	}
	if p.WriteCheckInterval == 0 {
		p.WriteCheckInterval = defaultWriteCheckInterval
	} else if p.WriteCheckInterval < 0 {
		p.WriteCheckInterval = 0
	}
	if p.FruitlessBackoffMin == 0 {
		p.FruitlessBackoffMin = defaultFruitlessBackoffMin
	} else if p.FruitlessBackoffMin < 0 {
		p.FruitlessBackoffMin = 0
	}
	if p.FruitlessBackoffMax == 0 {
		p.FruitlessBackoffMax = defaultFruitlessBackoffMax
	} else if p.FruitlessBackoffMax < 0 {
		p.FruitlessBackoffMax = 0
	}
	if p.FruitlessBackoffMax < p.FruitlessBackoffMin {
		p.FruitlessBackoffMax = p.FruitlessBackoffMin
	}
	return p
}

// EvictResult summarizes a single reuse-aware eviction attempt.
type EvictResult struct {
	Triggered            bool
	SkippedReason        string
	ManagedBytesBefore   int64
	ManagedBytesAfter    int64
	ProtectedBytes       int64
	ProtectedShare       float64
	OneUseReclaimedBytes int64
	ReusedReclaimedBytes int64
	ReclaimedActions     int
	ReclaimedOutputs     int
	ReclaimedMarkers     int
	SkippedProtected     int
	SkippedIncomplete    int
	SkippedModified      int
	BackoffUntil         time.Time
}

type evictPersistedState struct {
	lastSweepAt          time.Time
	lastManagedBytes     int64
	lastReclaimedBytes   int64
	pendingWrittenBytes  int64
	consecutiveFruitless int
	backoffUntil         time.Time
	lastProtectedShare   float64
}

type evictState struct {
	enabled  atomic.Bool
	policyMu sync.RWMutex
	policy   EvictPolicy

	sweepMu      sync.Mutex
	putRW        sync.RWMutex
	writtenBytes atomic.Int64

	reusedMu   sync.RWMutex
	reusedSeen map[OutputID]struct{}

	leaseMu      sync.Mutex
	activeLeases map[*ActiveLease]time.Time
	leaseSeq     atomic.Uint64

	lastResultMu  sync.RWMutex
	lastResult    EvictResult
	hasLastResult bool
}

// ActiveLease marks an in-flight command using c so concurrent sweeps protect
// cache entries that may have been read or written since the command started.
type ActiveLease struct {
	cache     *DiskCache
	startedAt time.Time
	path      string
	file      *os.File
	once      sync.Once
}

// Close releases the active command lease and removes its lease file.
func (l *ActiveLease) Close() error {
	if l == nil {
		return nil
	}
	var closeErr error
	l.once.Do(func() {
		l.cache.evict.leaseMu.Lock()
		delete(l.cache.evict.activeLeases, l)
		l.cache.evict.leaseMu.Unlock()

		if l.file != nil {
			_ = unlockFile(l.file)
			closeErr = l.file.Close()
		}
		if l.path != "" {
			if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) && closeErr == nil {
				closeErr = err
			}
		}
	})
	return closeErr
}

// BeginActiveLease records a live command lease anchored at c.now().
// Callers must invoke Close when the command (or export consumer) finishes.
func (c *DiskCache) BeginActiveLease() *ActiveLease {
	startedAt := c.now()
	lease := &ActiveLease{
		cache:     c,
		startedAt: startedAt,
	}

	c.evict.leaseMu.Lock()
	if c.evict.activeLeases == nil {
		c.evict.activeLeases = make(map[*ActiveLease]time.Time)
	}
	c.evict.activeLeases[lease] = startedAt
	c.evict.leaseMu.Unlock()

	activeDir := filepath.Join(c.dir, evictActiveDirName)
	if err := os.MkdirAll(activeDir, 0o777); err == nil {
		seq := c.evict.leaseSeq.Add(1)
		name := fmt.Sprintf("lease-%d-%d-%d.lock", startedAt.UnixNano(), os.Getpid(), seq)
		path := filepath.Join(activeDir, name)
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			locked, lockErr := tryLockFileExclusive(f)
			if locked {
				lease.path = path
				lease.file = f
			} else if errors.Is(lockErr, errors.ErrUnsupported) {
				// Keep in-process tracking only; remove the unlocked file so
				// other processes do not mistake it for a dead lock.
				_ = f.Close()
				_ = os.Remove(path)
			} else {
				_ = f.Close()
				_ = os.Remove(path)
			}
		}
	}
	return lease
}

// SetEvictPolicy sets the budget-triggered eviction policy invoked by Trim.
func (c *DiskCache) SetEvictPolicy(policy EvictPolicy) {
	enabled := policy.SoftBudgetBytes > 0
	c.evict.policyMu.Lock()
	c.evict.policy = policy
	c.evict.policyMu.Unlock()
	c.evict.enabled.Store(enabled)
	if enabled {
		// Pre-create evict.lock so concurrent Put calls in this or other
		// processes coordinate immediately before the first Evict sweep.
		lockPath := filepath.Join(c.dir, evictLockFileName)
		if f, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o666); err == nil {
			_ = f.Close()
		}
	}
}

// LastEvictResult returns the most recent Evict result recorded for c, if any.
func (c *DiskCache) LastEvictResult() (EvictResult, bool) {
	c.evict.lastResultMu.RLock()
	defer c.evict.lastResultMu.RUnlock()
	if !c.evict.hasLastResult {
		return EvictResult{}, false
	}
	return c.evict.lastResult, true
}

func (c *DiskCache) recordEvictResult(res EvictResult) {
	c.evict.lastResultMu.Lock()
	c.evict.lastResult = res
	c.evict.hasLastResult = true
	c.evict.lastResultMu.Unlock()
}

func (c *DiskCache) recordEvictWrite(size int64) {
	if size > 0 {
		c.evict.writtenBytes.Add(size)
	}
}

// acquirePutLock holds an in-process and cross-process shared lock across
// cache lookups, output reuse/creation, and action index publication so Evict
// cannot delete an existing output while Get or Put is using it. Writers join
// the lock even when eviction is disabled locally so another process starting
// its first Evict sweep cannot race with an already-running writer.
func (c *DiskCache) acquirePutLock() func() {
	c.evict.putRW.RLock()
	lockPath := filepath.Join(c.dir, evictLockFileName)
	f, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil && errors.Is(err, fs.ErrPermission) {
		// Allow read-only shared-cache callers to join an existing lock file.
		f, err = os.Open(lockPath)
	}
	if err != nil {
		return c.evict.putRW.RUnlock
	}
	if lockErr := lockFileShared(f); lockErr != nil {
		_ = f.Close()
		return c.evict.putRW.RUnlock
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
		c.evict.putRW.RUnlock()
	}
}

// refreshOutputTime updates path's timestamps to now. It reports missing=true
// when the path no longer exists so copyFile can recreate it, and treats
// permission errors (such as EPERM on a group-writable shared-cache file owned
// by another user) as best-effort no-ops.
func refreshOutputTime(path string, now time.Time) (missing bool, err error) {
	if err := chtimesFunc(path, now, now); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		if errors.Is(err, fs.ErrPermission) {
			return false, nil
		}
		return false, err
	}
	return false, nil
}

// refreshCachedOutput refreshes a verified output and its executable directory.
// A missing path requests a rewrite. An empty output has no bytes left to
// write, so its caller must propagate the miss instead of publishing the ID.
func (c *DiskCache) refreshCachedOutput(name, executableName string, out OutputID) (bool, error) {
	now := c.now()
	missing, err := refreshOutputTime(name, now)
	if err != nil || executableName == "" {
		return !missing && err == nil, err
	}
	dir := c.fileName(out, "d")
	if !missing {
		missing, err = refreshOutputTime(dir, now)
		if err != nil || !missing {
			return err == nil, err
		}
	}
	// The enclosing directory may have vanished along with its child.
	if err := os.Mkdir(dir, 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
		return false, err
	}
	return false, nil
}

func (c *DiskCache) refreshEmptyOutput(name, executableName string, out OutputID) error {
	present, err := c.refreshCachedOutput(name, executableName, out)
	if err == nil && !present {
		return os.ErrNotExist
	}
	return err
}

// openMarkerDir skips links and non-directories. Compare the opened directory
// with the one we inspected before using its handle for child operations.
func openMarkerDir(parent *os.Root, name string) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil || !info.IsDir() {
		return nil, err
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := child.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		child.Close()
		return nil, err
	}
	return child, nil
}

func reuseMarkerID(shard, name string) (OutputID, bool) {
	var out OutputID
	if len(name) != hexSize || !strings.HasPrefix(name, shard) || !isLowerHexString(name) {
		return out, false
	}
	_, err := hex.Decode(out[:], []byte(name))
	return out, err == nil
}

func isLowerHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// CleanReuseMarkers removes canonical marker files and empty directories.
// report receives each planned removal in order, including during a dry run.
// Keep the removal itself relative to an open directory, even after reporting.
func CleanReuseMarkers(dir string, dryRun bool, report func(path string, isDir bool)) error {
	cache, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer cache.Close()
	root, err := openMarkerDir(cache, evictReuseDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || root == nil {
		return err
	}
	shards, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		root.Close()
		return err
	}
	var firstErr error
	record := func(err error) {
		if err != nil && !errors.Is(err, fs.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	remove := func(parent *os.Root, name string, isDir bool) bool {
		if report != nil {
			report(filepath.Join(parent.Name(), name), isDir)
		}
		if dryRun {
			return true
		}
		// Do not remove a replacement link or a different kind of entry.
		info, err := parent.Lstat(name)
		if err == nil {
			if (isDir && !info.IsDir()) || (!isDir && !info.Mode().IsRegular()) {
				return false
			}
			err = parent.Remove(name)
			if isDir && errors.Is(err, fs.ErrExist) {
				return false
			}
		}
		record(err)
		return err == nil || errors.Is(err, fs.ErrNotExist)
	}
	empty := true
	for _, sh := range shards {
		if !isHexShardName(sh.Name()) || !sh.IsDir() {
			empty = false
			continue
		}
		shard, err := openMarkerDir(root, sh.Name())
		if err != nil || shard == nil {
			record(err)
			empty = false
			continue
		}
		entries, err := fs.ReadDir(shard.FS(), ".")
		record(err)
		shardEmpty := err == nil
		for _, de := range entries {
			if _, ok := reuseMarkerID(sh.Name(), de.Name()); !ok || !de.Type().IsRegular() {
				shardEmpty = false
				continue
			}
			if !remove(shard, de.Name(), false) {
				shardEmpty = false
			}
		}
		shard.Close()
		if !shardEmpty || !remove(root, sh.Name(), true) {
			empty = false
		}
	}
	root.Close()
	if empty {
		remove(cache, evictReuseDirName, true)
	}
	return firstErr
}

func (c *DiskCache) reuseMarkerPath(out OutputID) string {
	return filepath.Join(c.dir, evictReuseDirName, fmt.Sprintf("%02x", out[0]), fmt.Sprintf("%x", out))
}

func (c *DiskCache) markOutputReused(out OutputID) {
	if !c.evict.enabled.Load() {
		return
	}
	c.evict.reusedMu.RLock()
	_, seen := c.evict.reusedSeen[out]
	c.evict.reusedMu.RUnlock()
	if seen {
		return
	}

	path := c.reuseMarkerPath(out)
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o666)
		if err != nil {
			return
		}
		_ = f.Close()
	}

	c.evict.reusedMu.Lock()
	if c.evict.reusedSeen == nil {
		c.evict.reusedSeen = make(map[OutputID]struct{})
	}
	if len(c.evict.reusedSeen) < maxReusedSeenEntries {
		c.evict.reusedSeen[out] = struct{}{}
	}
	c.evict.reusedMu.Unlock()
}

func (c *DiskCache) hasReuseMarker(out OutputID) bool {
	_, err := os.Stat(c.reuseMarkerPath(out))
	return err == nil
}

func (c *DiskCache) removeReuseMarker(out OutputID) {
	defer c.forgetReuseMarker(out)
	cache, err := os.OpenRoot(c.dir)
	if err != nil {
		return
	}
	defer cache.Close()
	root, err := openMarkerDir(cache, evictReuseDirName)
	if err != nil || root == nil {
		return
	}
	defer root.Close()
	name := hex.EncodeToString(out[:])
	shard, err := openMarkerDir(root, name[:2])
	if err != nil || shard == nil {
		return
	}
	defer shard.Close()
	if info, err := shard.Lstat(name); err == nil && info.Mode().IsRegular() {
		_ = shard.Remove(name)
	}
}

func (c *DiskCache) forgetReuseMarker(out OutputID) {
	c.evict.reusedMu.Lock()
	delete(c.evict.reusedSeen, out)
	c.evict.reusedMu.Unlock()
}

func (c *DiskCache) evictIfConfigured() {
	c.evict.policyMu.RLock()
	policy := c.evict.policy
	c.evict.policyMu.RUnlock()
	if policy.SoftBudgetBytes <= 0 {
		return
	}
	norm := policy.normalized()
	now := c.now()
	delta := c.evict.writtenBytes.Swap(0)
	var state evictPersistedState
	if delta > 0 {
		var ok bool
		state, ok = c.addPendingEvictWrites(delta)
		if !ok {
			state = c.readEvictState()
			state.pendingWrittenBytes += delta
			c.evict.writtenBytes.Add(delta)
		}
	} else {
		state = c.readEvictState()
	}

	if !norm.IgnoreBackoff && !state.backoffUntil.IsZero() && now.Before(state.backoffUntil) {
		c.recordEvictResult(EvictResult{
			SkippedReason: "backoff",
			BackoffUntil:  state.backoffUntil,
		})
		return
	}
	if norm.WriteCheckInterval > 0 && !state.lastSweepAt.IsZero() && state.pendingWrittenBytes < norm.WriteCheckInterval && now.Sub(state.lastSweepAt) < trimInterval {
		c.recordEvictResult(EvictResult{
			SkippedReason: "write-interval",
			BackoffUntil:  state.backoffUntil,
		})
		return
	}

	_, _ = c.Evict(policy)
}

type evictActionEntry struct {
	id             ActionID
	path           string
	outputID       OutputID
	size           int64
	entryTime      time.Time
	modTime        time.Time
	fileID         fileIdentity
	allocated      int64
	allocSupported bool
	protected      bool
}

type evictExecFile struct {
	path           string
	modTime        time.Time
	fileID         fileIdentity
	allocated      int64
	allocSupported bool
	protected      bool
}

type evictOutputEntry struct {
	id             OutputID
	path           string
	isDir          bool
	modTime        time.Time
	fileID         fileIdentity
	allocated      int64
	allocSupported bool
	execFiles      []evictExecFile
	incomplete     bool
	protected      bool
	actions        []evictActionEntry
}

type evictInodeState struct {
	allocated      int64
	allocSupported bool
	links          int
	protected      bool
}

type evictScanIndex struct {
	actions          []evictActionEntry
	outputs          map[OutputID]*evictOutputEntry
	inodes           map[fileIdentity]*evictInodeState
	malformedActions int
}

func newEvictScanIndex() *evictScanIndex {
	return &evictScanIndex{
		outputs: make(map[OutputID]*evictOutputEntry),
		inodes:  make(map[fileIdentity]*evictInodeState),
	}
}

func (idx *evictScanIndex) recordInodeLink(id fileIdentity, allocated int64, allocSupported, protected bool) {
	if !id.valid {
		return
	}
	st, ok := idx.inodes[id]
	if !ok {
		st = &evictInodeState{
			allocated:      allocated,
			allocSupported: allocSupported,
		}
		idx.inodes[id] = st
	}
	st.links++
	if protected {
		st.protected = true
	}
}

func (idx *evictScanIndex) recordAction(a evictActionEntry) {
	idx.actions = append(idx.actions, a)
}

func (idx *evictScanIndex) recordOutput(o *evictOutputEntry) {
	idx.outputs[o.id] = o
}

func (idx *evictScanIndex) linkActionsToOutputs() (dangling []evictActionEntry) {
	for _, a := range idx.actions {
		if o, ok := idx.outputs[a.outputID]; ok {
			o.actions = append(o.actions, a)
		} else {
			dangling = append(dangling, a)
		}
	}
	return dangling
}

func (idx *evictScanIndex) isInodeProtected(id fileIdentity) bool {
	if !id.valid {
		return false
	}
	if st, ok := idx.inodes[id]; ok {
		return st.protected
	}
	return false
}

func (idx *evictScanIndex) releaseInode(id fileIdentity, fallbackAllocated int64) int64 {
	if !id.valid {
		return fallbackAllocated
	}
	st, ok := idx.inodes[id]
	if !ok {
		return fallbackAllocated
	}
	st.links--
	if st.links <= 0 {
		delete(idx.inodes, id)
		return st.allocated
	}
	return 0
}

// Evict runs a single coordinated reuse-aware eviction sweep over c's managed
// cache shards using policy.SoftBudgetBytes as an injected budget.
func (c *DiskCache) Evict(policy EvictPolicy) (EvictResult, error) {
	if policy.SoftBudgetBytes <= 0 {
		res := EvictResult{SkippedReason: "disabled"}
		c.recordEvictResult(res)
		return res, nil
	}
	policy = policy.normalized()
	now := c.now()

	if !c.evict.sweepMu.TryLock() {
		res := EvictResult{SkippedReason: "lock-busy"}
		c.recordEvictResult(res)
		return res, nil
	}
	defer c.evict.sweepMu.Unlock()

	// Lock ordering: sweepMu -> putRW -> evict.lock -> evict-state.txt.
	c.evict.putRW.Lock()
	defer c.evict.putRW.Unlock()

	lockPath := filepath.Join(c.dir, evictLockFileName)
	lockFile, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o666)
	if err != nil {
		res := EvictResult{SkippedReason: "lock-error"}
		c.recordEvictResult(res)
		return res, err
	}
	locked, lockErr := tryLockExclusive(lockFile)
	if lockErr != nil {
		_ = lockFile.Close()
		reason := "lock-error"
		if errors.Is(lockErr, errors.ErrUnsupported) {
			reason = "lock-unsupported"
		}
		res := EvictResult{SkippedReason: reason}
		c.recordEvictResult(res)
		return res, lockErr
	}
	if !locked {
		_ = lockFile.Close()
		res := EvictResult{SkippedReason: "lock-busy"}
		c.recordEvictResult(res)
		return res, nil
	}
	defer func() {
		_ = unlockFile(lockFile)
		_ = lockFile.Close()
	}()

	state := c.readEvictState()
	if !policy.IgnoreBackoff && !state.backoffUntil.IsZero() && now.Before(state.backoffUntil) {
		res := EvictResult{
			SkippedReason: "backoff",
			BackoffUntil:  state.backoffUntil,
		}
		c.recordEvictResult(res)
		return res, nil
	}

	flushedBefore := state.pendingWrittenBytes
	localDelta := c.evict.writtenBytes.Swap(0)
	triggerBytes := int64(float64(policy.SoftBudgetBytes) * policy.TriggerRatio)
	targetBytes := int64(float64(policy.SoftBudgetBytes) * policy.TargetRatio)
	mixedCutoff := now.Add(-policy.MixedVersionGrace)
	oneUseCutoff := now.Add(-policy.OneUseGrace)

	oldestActive, hasLease := c.oldestActiveLease(time.Now())
	var leaseCutoff time.Time
	if hasLease {
		leaseCutoff = oldestActive.Add(-mtimeInterval)
	}

	isProtected := func(path string, info fs.FileInfo) bool {
		if policy.IsProtected != nil && policy.IsProtected(path, info) {
			return true
		}
		mt := info.ModTime()
		if !mt.Before(mixedCutoff) {
			return true
		}
		if hasLease && !mt.Before(leaseCutoff) {
			return true
		}
		return false
	}

	idx := newEvictScanIndex()
	snap, scanErr := scanDiskCache(c.dir, ScanOptions{
		ManagedOnly: true,
		IsProtected: isProtected,
		Now:         func() time.Time { return now },
	}, idx)

	res := EvictResult{
		ManagedBytesBefore: snap.Managed.AllocatedBytes,
		ManagedBytesAfter:  snap.Managed.AllocatedBytes,
		ProtectedBytes:     snap.Protected.AllocatedBytes,
	}
	if snap.Managed.AllocatedBytes > 0 {
		res.ProtectedShare = float64(snap.Protected.AllocatedBytes) / float64(snap.Managed.AllocatedBytes)
	}

	if scanErr != nil || !snap.CanAuthorizeEviction() {
		if localDelta > 0 {
			c.evict.writtenBytes.Add(localDelta)
		}
		res.SkippedReason = "incomplete-scan"
		c.recordEvictResult(res)
		return res, scanErr
	}

	if snap.Managed.AllocatedBytes < triggerBytes {
		res.SkippedReason = "below-trigger"
		state.lastSweepAt = now
		state.lastManagedBytes = snap.Managed.AllocatedBytes
		state.lastReclaimedBytes = 0
		state.lastProtectedShare = res.ProtectedShare
		state.consecutiveFruitless = 0
		state.backoffUntil = time.Time{}
		_ = c.commitEvictState(state, flushedBefore)
		c.recordEvictResult(res)
		return res, nil
	}

	res.Triggered = true

	// Never delete a payload on the strength of malformed/unreadable indexes.
	if idx.malformedActions > 0 {
		res.SkippedReason = "malformed-entries"
		res.SkippedIncomplete = idx.malformedActions
		c.finishFruitlessSweep(&state, flushedBefore, &res, policy, now)
		return res, nil
	}

	dangling := idx.linkActionsToOutputs()
	estimatedManaged := snap.Managed.AllocatedBytes

	// Reclaim stale dangling action files first (their target -d is already absent).
	slices.SortFunc(dangling, func(a, b evictActionEntry) int {
		if c := a.modTime.Compare(b.modTime); c != 0 {
			return c
		}
		return strings.Compare(hex.EncodeToString(a.id[:]), hex.EncodeToString(b.id[:]))
	})
	for _, a := range dangling {
		if estimatedManaged <= targetBytes {
			break
		}
		if a.protected || idx.isInodeProtected(a.fileID) || !a.modTime.Before(oneUseCutoff) || !a.modTime.Before(mixedCutoff) || (hasLease && !a.modTime.Before(leaseCutoff)) {
			res.SkippedProtected++
			continue
		}
		removed, modified := safeRemoveRegularFile(a.path, a.modTime, mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, true)
		if modified {
			res.SkippedModified++
			continue
		}
		if removed {
			freed := idx.releaseInode(a.fileID, a.allocated)
			res.ReclaimedActions++
			res.OneUseReclaimedBytes += freed
			estimatedManaged -= freed
		}
	}

	type outputCandidate struct {
		entry      *evictOutputEntry
		reused     bool
		oldestTime time.Time
		newestTime time.Time
	}

	var oneUse []outputCandidate
	var reused []outputCandidate

	for _, o := range idx.outputs {
		if o.incomplete {
			res.SkippedIncomplete++
			continue
		}
		if o.protected || idx.isInodeProtected(o.fileID) {
			res.SkippedProtected++
			continue
		}
		if o.isDir {
			if !o.modTime.Before(mixedCutoff) || (hasLease && !o.modTime.Before(leaseCutoff)) {
				res.SkippedProtected++
				continue
			}
			execProtected := false
			for _, ef := range o.execFiles {
				if ef.protected || idx.isInodeProtected(ef.fileID) || !ef.modTime.Before(mixedCutoff) || (hasLease && !ef.modTime.Before(leaseCutoff)) {
					execProtected = true
					break
				}
			}
			if execProtected {
				res.SkippedProtected++
				continue
			}
		}

		// Any referencing action that is protected blocks evicting the output.
		actionProtected := false
		oldest := o.modTime
		newest := o.modTime
		isReused := len(o.actions) >= 2
		for _, a := range o.actions {
			if a.protected || idx.isInodeProtected(a.fileID) {
				actionProtected = true
				break
			}
			if a.modTime.Before(oldest) {
				oldest = a.modTime
			}
			if a.modTime.After(newest) {
				newest = a.modTime
			}
			if !isReused && isActionMtimeReused(a) {
				isReused = true
			}
		}
		if actionProtected {
			res.SkippedProtected++
			continue
		}
		if o.isDir {
			for _, ef := range o.execFiles {
				if ef.modTime.After(newest) {
					newest = ef.modTime
				}
				if ef.modTime.Before(oldest) {
					oldest = ef.modTime
				}
			}
		}
		if !isReused && c.hasReuseMarker(o.id) {
			isReused = true
		}

		cand := outputCandidate{
			entry:      o,
			reused:     isReused,
			oldestTime: oldest,
			newestTime: newest,
		}
		if isReused {
			reused = append(reused, cand)
		} else {
			oneUse = append(oneUse, cand)
		}
	}

	slices.SortFunc(oneUse, func(a, b outputCandidate) int {
		if cmp := a.oldestTime.Compare(b.oldestTime); cmp != 0 {
			return cmp
		}
		return strings.Compare(fmt.Sprintf("%x", a.entry.id), fmt.Sprintf("%x", b.entry.id))
	})
	slices.SortFunc(reused, func(a, b outputCandidate) int {
		if cmp := a.newestTime.Compare(b.newestTime); cmp != 0 {
			return cmp
		}
		return strings.Compare(fmt.Sprintf("%x", a.entry.id), fmt.Sprintf("%x", b.entry.id))
	})

	reclaimCandidate := func(cand outputCandidate, isOneUse bool) {
		o := cand.entry
		if isOneUse {
			if !o.modTime.Before(oneUseCutoff) {
				res.SkippedProtected++
				return
			}
			for _, ef := range o.execFiles {
				if !ef.modTime.Before(oneUseCutoff) {
					res.SkippedProtected++
					return
				}
			}
			for _, a := range o.actions {
				if !a.modTime.Before(oneUseCutoff) {
					res.SkippedProtected++
					return
				}
			}
		}

		// Delete all referencing action entries first so an interrupted sweep
		// never leaves a live action pointing at a deleted payload.
		for _, a := range o.actions {
			removed, modified := safeRemoveRegularFile(a.path, a.modTime, mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, isOneUse)
			if modified {
				res.SkippedModified++
				return
			}
			if removed {
				freed := idx.releaseInode(a.fileID, a.allocated)
				res.ReclaimedActions++
				if isOneUse {
					res.OneUseReclaimedBytes += freed
				} else {
					res.ReusedReclaimedBytes += freed
				}
				estimatedManaged -= freed
			}
		}

		// Remove the payload only after every referencing action is gone.
		if o.isDir {
			removed, modified := safeRemoveExecDir(o, mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, isOneUse)
			if modified {
				res.SkippedModified++
				return
			}
			if removed {
				var freed int64
				for _, ef := range o.execFiles {
					freed += idx.releaseInode(ef.fileID, ef.allocated)
				}
				res.ReclaimedOutputs++
				if isOneUse {
					res.OneUseReclaimedBytes += freed
				} else {
					res.ReusedReclaimedBytes += freed
				}
				estimatedManaged -= freed
				c.removeReuseMarker(o.id)
			}
			return
		}

		removed, modified := safeRemoveRegularFile(o.path, o.modTime, mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, isOneUse)
		if modified {
			res.SkippedModified++
			return
		}
		if removed {
			freed := idx.releaseInode(o.fileID, o.allocated)
			res.ReclaimedOutputs++
			if isOneUse {
				res.OneUseReclaimedBytes += freed
			} else {
				res.ReusedReclaimedBytes += freed
			}
			estimatedManaged -= freed
			c.removeReuseMarker(o.id)
		}
	}

	// Phase 1: Reclaim eligible one-use outputs first.
	for _, cand := range oneUse {
		if estimatedManaged <= targetBytes {
			break
		}
		reclaimCandidate(cand, true)
	}

	// Phase 2: Reclaim stale reused outputs only if still above target.
	for _, cand := range reused {
		if estimatedManaged <= targetBytes {
			break
		}
		reclaimCandidate(cand, false)
	}

	// Clean stale reuse markers whose outputs are no longer present.
	res.ReclaimedMarkers = c.pruneStaleReuseMarkers(idx.outputs, mixedCutoff, leaseCutoff, hasLease)

	if estimatedManaged < 0 {
		estimatedManaged = 0
	}
	res.ManagedBytesAfter = estimatedManaged
	totalReclaimed := res.OneUseReclaimedBytes + res.ReusedReclaimedBytes

	if totalReclaimed == 0 && estimatedManaged >= triggerBytes {
		res.SkippedReason = "no-reclaimable"
		c.finishFruitlessSweep(&state, flushedBefore, &res, policy, now)
		return res, nil
	}

	state.lastSweepAt = now
	state.lastManagedBytes = estimatedManaged
	state.lastReclaimedBytes = totalReclaimed
	state.lastProtectedShare = res.ProtectedShare
	state.consecutiveFruitless = 0
	state.backoffUntil = time.Time{}
	_ = c.commitEvictState(state, flushedBefore)
	c.recordEvictResult(res)
	return res, nil
}

func (c *DiskCache) finishFruitlessSweep(state *evictPersistedState, flushedBefore int64, res *EvictResult, policy EvictPolicy, now time.Time) {
	state.lastSweepAt = now
	state.lastManagedBytes = res.ManagedBytesAfter
	state.lastReclaimedBytes = 0
	state.lastProtectedShare = res.ProtectedShare
	state.consecutiveFruitless++

	shift := state.consecutiveFruitless - 1
	if shift > 10 {
		shift = 10
	}
	backoff := policy.FruitlessBackoffMin << shift
	if backoff <= 0 || backoff > policy.FruitlessBackoffMax {
		backoff = policy.FruitlessBackoffMax
	}
	if policy.FruitlessBackoffMin > 0 {
		state.backoffUntil = now.Add(backoff)
		res.BackoffUntil = state.backoffUntil
	} else {
		state.backoffUntil = time.Time{}
		res.BackoffUntil = time.Time{}
	}
	_ = c.commitEvictState(*state, flushedBefore)

	if policy.DebugLog != nil {
		policy.DebugLog(fmt.Sprintf(
			"cache evict: reclaimed 0 bytes (reason=%s managed=%d protected=%d share=%.1f%% budget=%d backoff=%s)",
			res.SkippedReason, res.ManagedBytesAfter, res.ProtectedBytes, res.ProtectedShare*100, policy.SoftBudgetBytes, backoff,
		))
	}
	if policy.DeferOptionalWrites != nil {
		policy.DeferOptionalWrites(res.SkippedReason)
	}
	c.recordEvictResult(*res)
}

func isActionMtimeReused(a evictActionEntry) bool {
	if a.entryTime.IsZero() || !a.modTime.After(a.entryTime) {
		return false
	}
	delta := a.modTime.Sub(a.entryTime)
	return delta >= mtimeInterval && delta <= maxEntryReuseSpan
}

func modTimeEligible(mt, mixedCutoff, oneUseCutoff, leaseCutoff time.Time, hasLease, isOneUse bool) bool {
	if !mt.Before(mixedCutoff) {
		return false
	}
	if isOneUse && !mt.Before(oneUseCutoff) {
		return false
	}
	if hasLease && !mt.Before(leaseCutoff) {
		return false
	}
	return true
}

func safeRemoveRegularFile(path string, scannedModTime, mixedCutoff, oneUseCutoff, leaseCutoff time.Time, hasLease, isOneUse bool) (removed, modified bool) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false
		}
		return false, true
	}
	if !info.Mode().IsRegular() {
		return false, true
	}
	if !info.ModTime().Equal(scannedModTime) {
		return false, true
	}
	if !modTimeEligible(info.ModTime(), mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, isOneUse) {
		return false, true
	}
	if err := os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false
		}
		return false, true
	}
	return true, false
}

func safeRemoveExecDir(o *evictOutputEntry, mixedCutoff, oneUseCutoff, leaseCutoff time.Time, hasLease, isOneUse bool) (removed, modified bool) {
	info, err := os.Lstat(o.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false
		}
		return false, true
	}
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return false, true
	}
	if !info.ModTime().Equal(o.modTime) || !modTimeEligible(info.ModTime(), mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, isOneUse) {
		return false, true
	}
	entries, err := os.ReadDir(o.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false
		}
		return false, true
	}
	if len(entries) != len(o.execFiles) {
		return false, true
	}
	for _, ef := range o.execFiles {
		fi, err := os.Lstat(ef.path)
		if err != nil || !fi.Mode().IsRegular() || !fi.ModTime().Equal(ef.modTime) {
			return false, true
		}
		if !modTimeEligible(fi.ModTime(), mixedCutoff, oneUseCutoff, leaseCutoff, hasLease, isOneUse) {
			return false, true
		}
	}
	if err := os.RemoveAll(o.path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, false
		}
		return false, true
	}
	return true, false
}

func (c *DiskCache) oldestActiveLease(wallNow time.Time) (time.Time, bool) {
	var oldest time.Time
	found := false
	record := func(t time.Time) {
		if !found || t.Before(oldest) {
			oldest = t
			found = true
		}
	}

	c.evict.leaseMu.Lock()
	for _, startedAt := range c.evict.activeLeases {
		record(startedAt)
	}
	c.evict.leaseMu.Unlock()

	activeDir := filepath.Join(c.dir, evictActiveDirName)
	entries, err := os.ReadDir(activeDir)
	if err != nil {
		return oldest, found
	}
	for _, de := range entries {
		startedAt, ok := parseLeaseFileName(de.Name())
		if !ok {
			continue
		}
		path := filepath.Join(activeDir, de.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			// Conservatively treat unreadable lease files as active.
			record(startedAt)
			continue
		}
		locked, lockErr := tryLockFileExclusive(f)
		if lockErr != nil {
			_ = f.Close()
			if wallNow.Sub(info.ModTime()) <= staleLeaseWallGrace {
				record(startedAt)
			}
			continue
		}
		if !locked {
			_ = f.Close()
			record(startedAt)
			continue
		}
		_ = unlockFile(f)
		_ = f.Close()
		if wallNow.Sub(info.ModTime()) > staleLeaseWallGrace {
			_ = os.Remove(path)
		} else {
			record(startedAt)
		}
	}
	return oldest, found
}

func parseLeaseFileName(name string) (time.Time, bool) {
	if !strings.HasPrefix(name, "lease-") || !strings.HasSuffix(name, ".lock") {
		return time.Time{}, false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(name, "lease-"), ".lock")
	parts := strings.Split(body, "-")
	if len(parts) < 3 {
		return time.Time{}, false
	}
	ns, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(0, ns), true
}

func (c *DiskCache) pruneStaleReuseMarkers(present map[OutputID]*evictOutputEntry, mixedCutoff, leaseCutoff time.Time, hasLease bool) int {
	if hasLease && leaseCutoff.Before(mixedCutoff) {
		mixedCutoff = leaseCutoff
	}
	return c.pruneReuseMarkers(mixedCutoff, func(out OutputID) bool {
		_, exists := present[out]
		return !exists
	})
}

// Trim also prunes orphan markers when budget eviction is disabled.
func (c *DiskCache) pruneOrphanReuseMarkers(cutoff time.Time) {
	c.pruneReuseMarkers(cutoff, func(out OutputID) bool {
		_, err := os.Lstat(c.fileName(out, "d"))
		return errors.Is(err, fs.ErrNotExist)
	})
}

func (c *DiskCache) pruneReuseMarkers(cutoff time.Time, orphan func(OutputID) bool) int {
	cache, err := os.OpenRoot(c.dir)
	if err != nil {
		return 0
	}
	defer cache.Close()
	root, err := openMarkerDir(cache, evictReuseDirName)
	if err != nil || root == nil {
		return 0
	}
	defer root.Close()
	shards, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return 0
	}
	removed := 0
	for _, sh := range shards {
		if !isHexShardName(sh.Name()) || !sh.IsDir() {
			continue
		}
		shard, err := openMarkerDir(root, sh.Name())
		if err != nil || shard == nil {
			continue
		}
		entries, err := fs.ReadDir(shard.FS(), ".")
		if err != nil {
			shard.Close()
			continue
		}
		for _, de := range entries {
			out, ok := reuseMarkerID(sh.Name(), de.Name())
			if !ok || !orphan(out) {
				continue
			}
			info, err := shard.Lstat(de.Name())
			if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
				continue
			}
			if shard.Remove(de.Name()) == nil {
				removed++
				c.forgetReuseMarker(out)
			}
		}
		shard.Close()
	}
	return removed
}

func parseEvictState(data []byte) evictPersistedState {
	var st evictPersistedState
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "lastSweepAt":
			if ns, err := strconv.ParseInt(v, 10, 64); err == nil && ns > 0 {
				st.lastSweepAt = time.Unix(0, ns)
			}
		case "lastManagedBytes":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				st.lastManagedBytes = n
			}
		case "lastReclaimedBytes":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				st.lastReclaimedBytes = n
			}
		case "pendingWrittenBytes":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				st.pendingWrittenBytes = n
			}
		case "consecutiveFruitless":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				st.consecutiveFruitless = n
			}
		case "backoffUntil":
			if ns, err := strconv.ParseInt(v, 10, 64); err == nil && ns > 0 {
				st.backoffUntil = time.Unix(0, ns)
			}
		case "lastProtectedShare":
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				st.lastProtectedShare = f
			}
		}
	}
	return st
}

func formatEvictState(st evictPersistedState) []byte {
	var lastSweepNS, backoffNS int64
	if !st.lastSweepAt.IsZero() {
		lastSweepNS = st.lastSweepAt.UnixNano()
	}
	if !st.backoffUntil.IsZero() {
		backoffNS = st.backoffUntil.UnixNano()
	}
	return fmt.Appendf(
		nil,
		"lastSweepAt=%d\nlastManagedBytes=%d\nlastReclaimedBytes=%d\npendingWrittenBytes=%d\nconsecutiveFruitless=%d\nbackoffUntil=%d\nlastProtectedShare=%.6f\n",
		lastSweepNS, st.lastManagedBytes, st.lastReclaimedBytes, st.pendingWrittenBytes, st.consecutiveFruitless, backoffNS, st.lastProtectedShare,
	)
}

func (c *DiskCache) readEvictState() evictPersistedState {
	data, err := lockedfile.Read(filepath.Join(c.dir, evictStateFileName))
	if err != nil {
		data, err = os.ReadFile(filepath.Join(c.dir, evictStateFileName))
		if err != nil {
			return evictPersistedState{}
		}
	}
	return parseEvictState(data)
}

func (c *DiskCache) addPendingEvictWrites(delta int64) (evictPersistedState, bool) {
	var updated evictPersistedState
	err := lockedfile.Transform(filepath.Join(c.dir, evictStateFileName), func(data []byte) ([]byte, error) {
		st := parseEvictState(data)
		st.pendingWrittenBytes += delta
		updated = st
		return formatEvictState(st), nil
	})
	if err != nil {
		return evictPersistedState{}, false
	}
	return updated, true
}

func (c *DiskCache) commitEvictState(st evictPersistedState, flushedBefore int64) error {
	return lockedfile.Transform(filepath.Join(c.dir, evictStateFileName), func(data []byte) ([]byte, error) {
		cur := parseEvictState(data)
		remaining := cur.pendingWrittenBytes - flushedBefore
		if remaining < 0 {
			remaining = 0
		}
		st.pendingWrittenBytes = remaining
		return formatEvictState(st), nil
	})
}
