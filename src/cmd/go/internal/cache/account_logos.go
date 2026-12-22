// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// fileIdentity uniquely identifies a stored file on filesystems that expose
// device and inode numbers.
type fileIdentity struct {
	dev   uint64
	ino   uint64
	valid bool
}

type fileSeenState struct {
	bucket         *UsageCounts
	group          *UsageCounts // &snap.Managed, &snap.Unmanaged, or nil for Control
	protected      bool
	logical        int64
	allocated      int64
	allocSupported bool
}

// errMalformedActionEntry marks an action file that was read from disk but
// contained invalid or incomplete metadata, distinguishing it from filesystem
// I/O or permission errors.
var errMalformedActionEntry = errors.New("malformed action entry")

func malformedActionError(err error) error {
	return fmt.Errorf("%w: %v", errMalformedActionEntry, err)
}

// UsageCounts holds file count, logical byte count, and allocated byte count
// for one cache category. When AllocatedEstimated is true, AllocatedBytes fell
// back to logical file sizes because the platform or filesystem did not report
// block allocation.
type UsageCounts struct {
	Files              int64
	LogicalBytes       int64
	AllocatedBytes     int64
	AllocatedEstimated bool
	estimatedFiles     int64
}

func (u *UsageCounts) add(logical, allocated int64, allocSupported bool) {
	u.Files++
	u.LogicalBytes += logical
	u.AllocatedBytes += allocated
	if !allocSupported {
		u.estimatedFiles++
		u.AllocatedEstimated = true
	}
}

func (u *UsageCounts) sub(logical, allocated int64, allocSupported bool) {
	u.Files--
	u.LogicalBytes -= logical
	u.AllocatedBytes -= allocated
	if !allocSupported && u.estimatedFiles > 0 {
		u.estimatedFiles--
		u.AllocatedEstimated = u.estimatedFiles > 0
	}
}

// DiskUsageSnapshot is a point-in-time, read-only accounting snapshot of a
// local disk cache directory.
//
// Each stored file is counted once across the three disjoint top-level groups:
// Managed (Actions, Payloads, Executables), Unmanaged (Fuzz, Unclassified;
// includes README and lowered Go source files under logos-lowered/ outside the
// hex-shard budget), and Control (trim.txt, testexpire.txt, log.txt, evict.lock,
// evict-state.txt, optional-budget.lock, optional-output-locks/<2-lower-hex>,
// canonical optional-pending/ reservation markers,
// active/lease-<ns>-<pid>-<seq>.lock, canonical reuse/<2-hex>/<64-lower-hex>
// regular files, and logos-lowered/.lock). Unrelated entries under active/,
// reuse/, optional-output-locks/, optional-pending/, or logos-lowered/ are
// classified as Unclassified. Protected is a subset of Managed.
// MissingTargets, UnreferencedPayloads, MisplacedEntries (canonical lowercase
// action/output IDs in the wrong shard), and IncompleteEntries are snapshot
// observations only and must not be treated as proof of safe deletion without
// fresh checks.
type DiskUsageSnapshot struct {
	Root       string
	ScannedAt  time.Time
	Complete   bool
	ScanErrors []string

	Actions      UsageCounts
	Payloads     UsageCounts
	Executables  UsageCounts
	Fuzz         UsageCounts
	Unclassified UsageCounts
	Control      UsageCounts

	Managed   UsageCounts
	Protected UsageCounts
	Unmanaged UsageCounts

	SymlinksSkipped       int64
	HardLinksDeduplicated int64
	MissingTargets        int64
	UnreferencedPayloads  int64
	MisplacedEntries      int64
	IncompleteEntries     int64
}

// CanAuthorizeEviction reports whether this snapshot is complete enough to
// inform cache eviction or admission policies. An incomplete or failed scan
// never authorizes deletion.
func (s *DiskUsageSnapshot) CanAuthorizeEviction() bool {
	return s != nil && s.Complete && len(s.ScanErrors) == 0
}

// ScanOptions configures a read-only cache disk usage scan.
type ScanOptions struct {
	// IsProtected, if non-nil, classifies whether a managed cache file is
	// protected from eviction. Protected files are still counted once inside
	// Managed and additionally tallied in Protected.
	IsProtected func(path string, info fs.FileInfo) bool

	// Now provides the snapshot timestamp. Defaults to time.Now.
	Now func() time.Time
}

// ScanUsage performs a read-only accounting scan of c's directory without
// initializing subdirectories, refreshing mtimes, following symlinks, or
// trimming entries. Only a complete snapshot replaces the cached last snapshot.
func (c *DiskCache) ScanUsage(opts ScanOptions) (DiskUsageSnapshot, error) {
	if opts.Now == nil {
		opts.Now = c.now
	}
	snap, err := ScanDiskCache(c.dir, opts)
	if err == nil && snap.Complete {
		copySnap := snap
		c.lastSnapshot.Store(&copySnap)
	}
	return snap, err
}

// LastUsageSnapshot returns the most recent complete usage snapshot recorded
// for c, if any.
func (c *DiskCache) LastUsageSnapshot() (DiskUsageSnapshot, bool) {
	p := c.lastSnapshot.Load()
	if p == nil {
		return DiskUsageSnapshot{}, false
	}
	return *p, true
}

// ScanDiskCache performs a read-only disk usage scan of dir.
//
// It does not create dir or any subdirectories, does not call markUsed or
// os.Chtimes, does not follow symlinks, and does not modify or delete any
// files. A nonexistent root returns an error and leaves the filesystem
// untouched.
func ScanDiskCache(dir string, opts ScanOptions) (DiskUsageSnapshot, error) {
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	snap := DiskUsageSnapshot{
		Root:      dir,
		ScannedAt: now(),
	}

	rootInfo, err := os.Lstat(dir)
	if err != nil {
		snap.recordError(dir, err)
		return snap, err
	}
	if rootInfo.Mode()&fs.ModeSymlink != 0 {
		err := &fs.PathError{Op: "scan", Path: dir, Err: errors.New("cache root is a symlink")}
		snap.SymlinksSkipped++
		snap.recordError(dir, err)
		return snap, err
	}
	if !rootInfo.IsDir() {
		err := &fs.PathError{Op: "scan", Path: dir, Err: errors.New("not a directory")}
		snap.recordError(dir, err)
		return snap, err
	}

	topEntries, err := os.ReadDir(dir)
	if err != nil {
		snap.recordError(dir, err)
		return snap, err
	}

	seenFiles := make(map[fileIdentity]fileSeenState)
	referencedOutputs := make(map[OutputID]int64)
	presentOutputs := make(map[OutputID]struct{})

	for _, de := range topEntries {
		name := de.Name()
		full := filepath.Join(dir, name)
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(full, err)
			}
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}

		switch {
		case isHexShardName(name) && info.IsDir():
			scanHexShard(full, &snap, seenFiles, referencedOutputs, presentOutputs, opts.IsProtected)

		case name == "active" && info.IsDir():
			scanActiveDirReadOnly(full, &snap, seenFiles, opts.IsProtected)

		case name == "reuse" && info.IsDir():
			scanReuseDirReadOnly(full, &snap, seenFiles, opts.IsProtected)

		case name == optionalOutputLockDirName && info.IsDir():
			scanOptionalOutputLocksDirReadOnly(full, &snap, seenFiles, opts.IsProtected)

		case name == optionalPendingDirName && info.IsDir():
			scanOptionalPendingDirReadOnly(full, &snap, seenFiles, opts.IsProtected)

		case name == "logos-lowered" && info.IsDir():
			scanLoweredDirReadOnly(full, &snap, seenFiles, opts.IsProtected)
		case isControlFileName(name) && info.Mode().IsRegular():
			addUniqueFile(&snap, seenFiles, &snap.Control, nil, full, info, opts.IsProtected)

		case name == "fuzz" && info.IsDir():
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(&snap, seenFiles, &snap.Fuzz, &snap.Unmanaged, path, fi, opts.IsProtected)
			}, &snap)

		case info.IsDir():
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(&snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, path, fi, opts.IsProtected)
			}, &snap)

		default:
			addUniqueFile(&snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, full, info, opts.IsProtected)
		}
	}

	for outID, refCount := range referencedOutputs {
		if _, ok := presentOutputs[outID]; !ok {
			snap.MissingTargets += refCount
		}
	}
	for outID := range presentOutputs {
		if _, ok := referencedOutputs[outID]; !ok {
			snap.UnreferencedPayloads++
		}
	}

	snap.Complete = len(snap.ScanErrors) == 0
	return snap, nil
}

func (s *DiskUsageSnapshot) recordError(path string, err error) {
	s.ScanErrors = append(s.ScanErrors, fmt.Sprintf("%s: %v", path, err))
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

func isHexShardName(name string) bool {
	return len(name) == 2 && isLowerHexString(name)
}

func idMatchesShard(firstByte byte, shardName string) bool {
	const hexDigits = "0123456789abcdef"
	return len(shardName) == 2 && shardName[0] == hexDigits[firstByte>>4] && shardName[1] == hexDigits[firstByte&0x0f]
}

func isControlFileName(name string) bool {
	switch name {
	case "trim.txt", "testexpire.txt", "log.txt", "evict.lock", "evict-state.txt", optionalBudgetLockName:
		return true
	default:
		return false
	}
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isOptionalPendingFileName(name string) bool {
	parts := strings.SplitN(name, "-", 6)
	if len(parts) != 6 {
		return false
	}
	if len(parts[0]) != hexSize || !isLowerHexString(parts[0]) {
		return false
	}
	if parts[1] != unknownOutputTag && (len(parts[1]) != hexSize || !isLowerHexString(parts[1])) {
		return false
	}
	if !isASCIIDigits(parts[2]) || !isASCIIDigits(parts[3]) {
		return false
	}
	payload, err := parseOptionalCharge(parts[2])
	if err != nil {
		return false
	}
	index, err := parseOptionalCharge(parts[3])
	if err != nil {
		return false
	}
	if (payload == 0 && index == 0) || payload > math.MaxInt64-index {
		return false
	}
	if parts[4] != strconv.Itoa(int(optionalCopyArchive)) && parts[4] != strconv.Itoa(int(optionalCopyExecutable)) {
		return false
	}
	if parts[5] == optionalCommittedToken {
		return true
	}
	pidPart, randPart, ok := strings.Cut(parts[5], ".")
	if !ok || !isASCIIDigits(pidPart) || !isASCIIDigits(randPart) {
		return false
	}
	pid, err := strconv.Atoi(pidPart)
	return err == nil && pid > 0
}

func scanFilteredControlDirReadOnly(root string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, isProtected func(string, fs.FileInfo) bool, match func(name string) bool) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			snap.recordError(root, err)
		}
		return
	}
	for _, de := range entries {
		name := de.Name()
		full := filepath.Join(root, name)
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(full, err)
			}
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}
		if info.IsDir() {
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, path, fi, isProtected)
			}, snap)
			continue
		}
		if info.Mode().IsRegular() && match(name) {
			addUniqueFile(snap, seenFiles, &snap.Control, nil, full, info, isProtected)
			continue
		}
		addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, full, info, isProtected)
	}
}

func scanOptionalOutputLocksDirReadOnly(root string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, isProtected func(string, fs.FileInfo) bool) {
	scanFilteredControlDirReadOnly(root, snap, seenFiles, isProtected, isHexShardName)
}

func scanOptionalPendingDirReadOnly(root string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, isProtected func(string, fs.FileInfo) bool) {
	scanFilteredControlDirReadOnly(root, snap, seenFiles, isProtected, isOptionalPendingFileName)
}

func scanLoweredDirReadOnly(root string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, isProtected func(string, fs.FileInfo) bool) {
	scanFilteredControlDirReadOnly(root, snap, seenFiles, isProtected, func(name string) bool {
		return name == ".lock"
	})
}

func isActiveLeaseFileName(name string) bool {
	mid, ok := strings.CutPrefix(name, "lease-")
	if !ok {
		return false
	}
	mid, ok = strings.CutSuffix(mid, ".lock")
	if !ok {
		return false
	}
	parts := strings.Split(mid, "-")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}

func isReuseMarkerName(shardName, name string) bool {
	if len(name) != hexSize || !isLowerHexString(name) {
		return false
	}
	var out OutputID
	if _, err := hex.Decode(out[:], []byte(name)); err != nil {
		return false
	}
	return idMatchesShard(out[0], shardName)
}

func scanActiveDirReadOnly(root string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, isProtected func(string, fs.FileInfo) bool) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			snap.recordError(root, err)
		}
		return
	}
	for _, de := range entries {
		name := de.Name()
		full := filepath.Join(root, name)
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(full, err)
			}
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}
		if info.IsDir() {
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, path, fi, isProtected)
			}, snap)
			continue
		}
		if info.Mode().IsRegular() && isActiveLeaseFileName(name) {
			addUniqueFile(snap, seenFiles, &snap.Control, nil, full, info, isProtected)
			continue
		}
		addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, full, info, isProtected)
	}
}

func scanReuseDirReadOnly(root string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, isProtected func(string, fs.FileInfo) bool) {
	shards, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			snap.recordError(root, err)
		}
		return
	}
	for _, sh := range shards {
		shardName := sh.Name()
		shardPath := filepath.Join(root, shardName)
		shInfo, err := os.Lstat(shardPath)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(shardPath, err)
			}
			continue
		}
		if shInfo.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}
		if !shInfo.IsDir() {
			addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, shardPath, shInfo, isProtected)
			continue
		}
		if !isHexShardName(shardName) {
			scanTreeReadOnly(shardPath, func(path string, fi fs.FileInfo) {
				addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, path, fi, isProtected)
			}, snap)
			continue
		}
		entries, err := os.ReadDir(shardPath)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(shardPath, err)
			}
			continue
		}
		for _, de := range entries {
			name := de.Name()
			full := filepath.Join(shardPath, name)
			info, err := os.Lstat(full)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					snap.recordError(full, err)
				}
				continue
			}
			if info.Mode()&fs.ModeSymlink != 0 {
				snap.SymlinksSkipped++
				continue
			}
			if info.IsDir() {
				scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
					addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, path, fi, isProtected)
				}, snap)
				continue
			}
			if info.Mode().IsRegular() && isReuseMarkerName(shardName, name) {
				addUniqueFile(snap, seenFiles, &snap.Control, nil, full, info, isProtected)
				continue
			}
			addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, full, info, isProtected)
		}
	}
}

func parseOutputIDName(name string) (OutputID, bool) {
	if !strings.HasSuffix(name, "-d") {
		return OutputID{}, false
	}
	hexPart := strings.TrimSuffix(name, "-d")
	if len(hexPart) != hexSize || !isLowerHexString(hexPart) {
		return OutputID{}, false
	}
	var out OutputID
	if _, err := hex.Decode(out[:], []byte(hexPart)); err != nil {
		return OutputID{}, false
	}
	return out, true
}

func parseActionIDName(name string) (ActionID, bool) {
	if !strings.HasSuffix(name, "-a") {
		return ActionID{}, false
	}
	hexPart := strings.TrimSuffix(name, "-a")
	if len(hexPart) != hexSize || !isLowerHexString(hexPart) {
		return ActionID{}, false
	}
	var id ActionID
	if _, err := hex.Decode(id[:], []byte(hexPart)); err != nil {
		return ActionID{}, false
	}
	return id, true
}

// readActionEntryReadOnly parses a v1 or s1 action entry file without calling
// markUsed or mutating mtime.
func readActionEntryReadOnly(path string, expectedID ActionID) (Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()

	entry := make([]byte, entrySize+1)
	if n, err := io.ReadFull(f, entry); n > entrySize {
		return Entry{}, malformedActionError(errors.New("too long"))
	} else if err != io.ErrUnexpectedEOF {
		if err == io.EOF {
			return Entry{}, malformedActionError(errors.New("file is empty"))
		}
		return Entry{}, err
	} else if n < entrySize {
		return Entry{}, malformedActionError(errors.New("entry file incomplete"))
	}
	parsed, err := parseActionEntryBytes(entry[:entrySize], expectedID)
	if err != nil {
		return Entry{}, malformedActionError(err)
	}
	return parsed.Entry, nil
}

func parseActionEntryBytes(entry []byte, expectedID ActionID) (parsedEntry, error) {
	if len(entry) != entrySize {
		return parsedEntry{}, errors.New("invalid entry size")
	}
	if !((entry[0] == 'v' || entry[0] == 's') && entry[1] == '1') || entry[2] != ' ' || entry[3+hexSize] != ' ' || entry[3+hexSize+1+hexSize] != ' ' || entry[3+hexSize+1+hexSize+1+20] != ' ' || entry[entrySize-1] != '\n' {
		return parsedEntry{}, errors.New("invalid header")
	}
	silent := entry[0] == 's' && entry[1] == '1'
	eid, rest := entry[3:3+hexSize], entry[3+hexSize:]
	eout, rest := rest[1:1+hexSize], rest[1+hexSize:]
	esize, rest := rest[1:1+20], rest[1+20:]
	etime := rest[1 : 1+20]

	var buf [HashSize]byte
	if _, err := hex.Decode(buf[:], eid); err != nil {
		return parsedEntry{}, fmt.Errorf("decoding ID: %v", err)
	} else if buf != expectedID {
		return parsedEntry{}, errors.New("mismatched ID")
	}
	if _, err := hex.Decode(buf[:], eout); err != nil {
		return parsedEntry{}, fmt.Errorf("decoding output ID: %v", err)
	}
	i := 0
	for i < len(esize) && esize[i] == ' ' {
		i++
	}
	size, err := strconv.ParseInt(string(esize[i:]), 10, 64)
	if err != nil {
		return parsedEntry{}, fmt.Errorf("parsing size: %v", err)
	} else if size < 0 {
		return parsedEntry{}, errors.New("negative size")
	}
	i = 0
	for i < len(etime) && etime[i] == ' ' {
		i++
	}
	tm, err := strconv.ParseInt(string(etime[i:]), 10, 64)
	if err != nil {
		return parsedEntry{}, fmt.Errorf("parsing timestamp: %v", err)
	} else if tm < 0 {
		return parsedEntry{}, errors.New("negative timestamp")
	}
	return parsedEntry{Entry: Entry{OutputID: buf, Size: size, Time: time.Unix(0, tm)}, silent: silent}, nil
}

func scanHexShard(subdir string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, referencedOutputs map[OutputID]int64, presentOutputs map[OutputID]struct{}, isProtected func(string, fs.FileInfo) bool) {
	shardName := filepath.Base(subdir)
	entries, err := os.ReadDir(subdir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			snap.recordError(subdir, err)
		}
		return
	}

	for _, de := range entries {
		name := de.Name()
		full := filepath.Join(subdir, name)
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(full, err)
			}
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}

		if id, ok := parseActionIDName(name); ok && info.Mode().IsRegular() {
			if !idMatchesShard(id[0], shardName) {
				snap.MisplacedEntries++
			} else {
				addUniqueFile(snap, seenFiles, &snap.Actions, &snap.Managed, full, info, isProtected)
				ent, err := readActionEntryReadOnly(full, id)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					if errors.Is(err, errMalformedActionEntry) {
						snap.IncompleteEntries++
					} else {
						snap.recordError(full, err)
					}
					continue
				}
				referencedOutputs[ent.OutputID]++
				continue
			}
		}

		if outID, ok := parseOutputIDName(name); ok && (info.IsDir() || info.Mode().IsRegular()) {
			if !idMatchesShard(outID[0], shardName) {
				snap.MisplacedEntries++
			} else if info.IsDir() {
				switch scanExecutableDirReadOnly(full, func(path string, fi fs.FileInfo) {
					addUniqueFile(snap, seenFiles, &snap.Executables, &snap.Managed, path, fi, isProtected)
				}, snap) {
				case execDirValid:
					presentOutputs[outID] = struct{}{}
				case execDirInvalidLayout:
					presentOutputs[outID] = struct{}{}
					snap.IncompleteEntries++
				case execDirError:
					// ScanErrors already marks the snapshot incomplete; avoid
					// claiming the directory present or double-counting IncompleteEntries.
				case execDirMissing:
					// Disappeared during scan; leave out of presentOutputs.
				}
				continue
			} else if info.Mode().IsRegular() {
				presentOutputs[outID] = struct{}{}
				addUniqueFile(snap, seenFiles, &snap.Payloads, &snap.Managed, full, info, isProtected)
				continue
			}
		}

		if info.IsDir() {
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, path, fi, isProtected)
			}, snap)
			continue
		}
		addUniqueFile(snap, seenFiles, &snap.Unclassified, &snap.Unmanaged, full, info, isProtected)
	}
}

type execDirStatus uint8

const (
	execDirValid execDirStatus = iota
	execDirInvalidLayout
	execDirMissing
	execDirError
)

// scanExecutableDirReadOnly recursively accounts for bytes under an executable
// output directory while validating that its immediate layout matches what
// DiskCache.OutputFile accepts (exactly one regular file child).
func scanExecutableDirReadOnly(root string, visit func(path string, info fs.FileInfo), snap *DiskUsageSnapshot) execDirStatus {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return execDirMissing
		}
		snap.recordError(root, err)
		return execDirError
	}
	immediateCount := 0
	immediateRegular := false
	hadLstatErr := false
	for _, de := range entries {
		full := filepath.Join(root, de.Name())
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				immediateCount++
				hadLstatErr = true
				snap.recordError(full, err)
			}
			continue
		}
		immediateCount++
		if info.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}
		if info.IsDir() {
			scanTreeReadOnly(full, visit, snap)
			continue
		}
		if info.Mode().IsRegular() {
			immediateRegular = true
			visit(full, info)
		}
	}
	if immediateCount == 0 && len(entries) > 0 && !hadLstatErr {
		return execDirMissing
	}
	if immediateCount == 1 && immediateRegular && !hadLstatErr {
		return execDirValid
	}
	if hadLstatErr && immediateCount == 1 && !immediateRegular {
		// Single child could not be inspected; ScanErrors already marks the
		// snapshot incomplete, so avoid double-counting IncompleteEntries.
		return execDirError
	}
	return execDirInvalidLayout
}

func scanTreeReadOnly(root string, visit func(path string, info fs.FileInfo), snap *DiskUsageSnapshot) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			snap.recordError(root, err)
		}
		return
	}
	for _, de := range entries {
		full := filepath.Join(root, de.Name())
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				snap.recordError(full, err)
			}
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			snap.SymlinksSkipped++
			continue
		}
		if info.IsDir() {
			scanTreeReadOnly(full, visit, snap)
			continue
		}
		if info.Mode().IsRegular() {
			visit(full, info)
		}
	}
}

func groupRank(group *UsageCounts, snap *DiskUsageSnapshot) int {
	switch group {
	case &snap.Managed:
		return 2
	case &snap.Unmanaged:
		return 1
	default:
		return 0
	}
}

func addUniqueFile(snap *DiskUsageSnapshot, seen map[fileIdentity]fileSeenState, bucket, group *UsageCounts, path string, info fs.FileInfo, isProtected func(string, fs.FileInfo) bool) {
	if !info.Mode().IsRegular() {
		return
	}
	managed := group == &snap.Managed
	id, allocated, allocSupported := fileStatMeta(info)
	logical := info.Size()
	if id.valid {
		if state, ok := seen[id]; ok {
			snap.HardLinksDeduplicated++
			if groupRank(group, snap) > groupRank(state.group, snap) {
				// Promote along Control < Unmanaged < Managed so totals stay
				// independent of directory iteration order.
				state.bucket.sub(state.logical, state.allocated, state.allocSupported)
				if state.group != nil {
					state.group.sub(state.logical, state.allocated, state.allocSupported)
				}
				bucket.add(state.logical, state.allocated, state.allocSupported)
				if group != nil {
					group.add(state.logical, state.allocated, state.allocSupported)
				}
				state.bucket = bucket
				state.group = group
				if managed && !state.protected && isProtected != nil && isProtected(path, info) {
					state.protected = true
					snap.Protected.add(state.logical, state.allocated, state.allocSupported)
				}
				seen[id] = state
			} else if managed && !state.protected && isProtected != nil && isProtected(path, info) {
				state.protected = true
				seen[id] = state
				snap.Protected.add(state.logical, state.allocated, state.allocSupported)
			}
			return
		}
	}
	bucket.add(logical, allocated, allocSupported)
	if group != nil {
		group.add(logical, allocated, allocSupported)
	}
	protected := false
	if managed && isProtected != nil && isProtected(path, info) {
		protected = true
		snap.Protected.add(logical, allocated, allocSupported)
	}
	if id.valid {
		seen[id] = fileSeenState{
			bucket:         bucket,
			group:          group,
			protected:      protected,
			logical:        logical,
			allocated:      allocated,
			allocSupported: allocSupported,
		}
	}
}
