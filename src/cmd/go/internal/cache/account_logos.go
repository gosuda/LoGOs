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
	managed        bool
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
}

func (u *UsageCounts) add(logical, allocated int64, allocSupported bool) {
	u.Files++
	u.LogicalBytes += logical
	u.AllocatedBytes += allocated
	if !allocSupported {
		u.AllocatedEstimated = true
	}
}

func (u *UsageCounts) sub(logical, allocated int64) {
	u.Files--
	u.LogicalBytes -= logical
	u.AllocatedBytes -= allocated
}

// DiskUsageSnapshot is a point-in-time, read-only accounting snapshot of a
// local disk cache directory.
//
// Each stored file is counted once. Managed bytes (Actions, Payloads,
// Executables) are kept separate from Protected (a subset of Managed) and
// Unmanaged (Fuzz, Unclassified). MissingTargets, UnreferencedPayloads,
// MisplacedEntries, and IncompleteEntries are snapshot observations only and
// must not be treated as proof of safe deletion without fresh checks.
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

	// ManagedOnly, when true, scans only the 256 hex shard directories and
	// skips fuzz, active leases, reuse markers, and other top-level unmanaged
	// entries.
	ManagedOnly bool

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
	return scanDiskCache(dir, opts, nil)
}

func scanDiskCache(dir string, opts ScanOptions, idx *evictScanIndex) (DiskUsageSnapshot, error) {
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
		if opts.ManagedOnly && !isHexShardName(name) {
			continue
		}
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
			scanHexShard(full, &snap, seenFiles, referencedOutputs, presentOutputs, opts, idx)

		case opts.ManagedOnly:
			continue

		case name == "fuzz" && info.IsDir():
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(&snap, seenFiles, &snap.Fuzz, false, path, fi, opts.IsProtected, nil)
			}, &snap)

		case info.IsDir():
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(&snap, seenFiles, &snap.Unclassified, false, path, fi, opts.IsProtected, nil)
			}, &snap)

		default:
			addUniqueFile(&snap, seenFiles, &snap.Unclassified, false, full, info, opts.IsProtected, nil)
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

func isHexShardName(name string) bool {
	if len(name) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		c := name[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func parseOutputIDName(name string) (OutputID, bool) {
	if !strings.HasSuffix(name, "-d") {
		return OutputID{}, false
	}
	hexPart := strings.TrimSuffix(name, "-d")
	if len(hexPart) != hexSize {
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
	if len(hexPart) != hexSize {
		return ActionID{}, false
	}
	var id ActionID
	if _, err := hex.Decode(id[:], []byte(hexPart)); err != nil {
		return ActionID{}, false
	}
	return id, true
}

// readActionEntryReadOnly parses a v1 action entry file without calling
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
	ent, err := parseActionEntryBytes(entry[:entrySize], expectedID)
	if err != nil {
		return Entry{}, malformedActionError(err)
	}
	return ent, nil
}

func parseActionEntryBytes(entry []byte, expectedID ActionID) (Entry, error) {
	if len(entry) != entrySize {
		return Entry{}, errors.New("invalid entry size")
	}
	if entry[0] != 'v' || entry[1] != '1' || entry[2] != ' ' || entry[3+hexSize] != ' ' || entry[3+hexSize+1+hexSize] != ' ' || entry[3+hexSize+1+hexSize+1+20] != ' ' || entry[entrySize-1] != '\n' {
		return Entry{}, errors.New("invalid header")
	}
	eid, rest := entry[3:3+hexSize], entry[3+hexSize:]
	eout, rest := rest[1:1+hexSize], rest[1+hexSize:]
	esize, rest := rest[1:1+20], rest[1+20:]
	etime := rest[1 : 1+20]

	var buf [HashSize]byte
	if _, err := hex.Decode(buf[:], eid); err != nil {
		return Entry{}, fmt.Errorf("decoding ID: %v", err)
	} else if buf != expectedID {
		return Entry{}, errors.New("mismatched ID")
	}
	if _, err := hex.Decode(buf[:], eout); err != nil {
		return Entry{}, fmt.Errorf("decoding output ID: %v", err)
	}
	i := 0
	for i < len(esize) && esize[i] == ' ' {
		i++
	}
	size, err := strconv.ParseInt(string(esize[i:]), 10, 64)
	if err != nil {
		return Entry{}, fmt.Errorf("parsing size: %v", err)
	} else if size < 0 {
		return Entry{}, errors.New("negative size")
	}
	i = 0
	for i < len(etime) && etime[i] == ' ' {
		i++
	}
	tm, err := strconv.ParseInt(string(etime[i:]), 10, 64)
	if err != nil {
		return Entry{}, fmt.Errorf("parsing timestamp: %v", err)
	} else if tm < 0 {
		return Entry{}, errors.New("negative timestamp")
	}
	return Entry{OutputID: buf, Size: size, Time: time.Unix(0, tm)}, nil
}

func idMatchesShard(firstByte byte, shardName string) bool {
	const hexDigits = "0123456789abcdef"
	return len(shardName) == 2 && shardName[0] == hexDigits[firstByte>>4] && shardName[1] == hexDigits[firstByte&0x0f]
}

func scanHexShard(subdir string, snap *DiskUsageSnapshot, seenFiles map[fileIdentity]fileSeenState, referencedOutputs map[OutputID]int64, presentOutputs map[OutputID]struct{}, opts ScanOptions, idx *evictScanIndex) {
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
				fileID, allocated, allocSupported, protected := addUniqueFile(snap, seenFiles, &snap.Actions, true, full, info, opts.IsProtected, idx)
				ent, err := readActionEntryReadOnly(full, id)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					if errors.Is(err, errMalformedActionEntry) {
						snap.IncompleteEntries++
						if idx != nil {
							idx.malformedActions++
						}
					} else {
						snap.recordError(full, err)
					}
					continue
				}
				referencedOutputs[ent.OutputID]++
				if idx != nil {
					idx.recordAction(evictActionEntry{
						id:             id,
						path:           full,
						outputID:       ent.OutputID,
						size:           ent.Size,
						entryTime:      ent.Time,
						modTime:        info.ModTime(),
						fileID:         fileID,
						allocated:      allocated,
						allocSupported: allocSupported,
						protected:      protected,
					})
				}
				continue
			}
		}

		if outID, ok := parseOutputIDName(name); ok && (info.IsDir() || info.Mode().IsRegular()) {
			if !idMatchesShard(outID[0], shardName) {
				snap.MisplacedEntries++
			} else if info.IsDir() {
				presentOutputs[outID] = struct{}{}
				var innerFiles []evictExecFile
				var dirProtected bool
				validLayout := scanExecutableDirReadOnly(full, func(path string, fi fs.FileInfo) {
					fileID, allocated, allocSupported, prot := addUniqueFile(snap, seenFiles, &snap.Executables, true, path, fi, opts.IsProtected, idx)
					if prot {
						dirProtected = true
					}
					if idx != nil {
						innerFiles = append(innerFiles, evictExecFile{
							path:           path,
							modTime:        fi.ModTime(),
							fileID:         fileID,
							allocated:      allocated,
							allocSupported: allocSupported,
							protected:      prot,
						})
					}
				}, snap)
				if !validLayout {
					snap.IncompleteEntries++
				}
				if idx != nil {
					idx.recordOutput(&evictOutputEntry{
						id:         outID,
						path:       full,
						isDir:      true,
						modTime:    info.ModTime(),
						execFiles:  innerFiles,
						incomplete: !validLayout,
						protected:  dirProtected,
					})
				}
				continue
			} else if info.Mode().IsRegular() {
				presentOutputs[outID] = struct{}{}
				fileID, allocated, allocSupported, protected := addUniqueFile(snap, seenFiles, &snap.Payloads, true, full, info, opts.IsProtected, idx)
				if idx != nil {
					idx.recordOutput(&evictOutputEntry{
						id:             outID,
						path:           full,
						isDir:          false,
						modTime:        info.ModTime(),
						fileID:         fileID,
						allocated:      allocated,
						allocSupported: allocSupported,
						protected:      protected,
					})
				}
				continue
			}
		}

		if opts.ManagedOnly {
			continue
		}
		if info.IsDir() {
			scanTreeReadOnly(full, func(path string, fi fs.FileInfo) {
				addUniqueFile(snap, seenFiles, &snap.Unclassified, false, path, fi, opts.IsProtected, nil)
			}, snap)
			continue
		}
		addUniqueFile(snap, seenFiles, &snap.Unclassified, false, full, info, opts.IsProtected, nil)
	}
}

// scanExecutableDirReadOnly recursively accounts for bytes under an executable
// output directory while validating that its immediate layout matches what
// DiskCache.OutputFile accepts (exactly one regular file child).
func scanExecutableDirReadOnly(root string, visit func(path string, info fs.FileInfo), snap *DiskUsageSnapshot) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			snap.recordError(root, err)
		}
		return false
	}
	immediateCount := 0
	immediateRegular := false
	for _, de := range entries {
		full := filepath.Join(root, de.Name())
		info, err := os.Lstat(full)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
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
	return immediateCount == 1 && immediateRegular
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

func addUniqueFile(snap *DiskUsageSnapshot, seen map[fileIdentity]fileSeenState, bucket *UsageCounts, managed bool, path string, info fs.FileInfo, isProtected func(string, fs.FileInfo) bool, idx *evictScanIndex) (fileIdentity, int64, bool, bool) {
	if !info.Mode().IsRegular() {
		return fileIdentity{}, 0, false, false
	}
	id, allocated, allocSupported := fileStatMeta(info)
	logical := info.Size()
	if id.valid {
		if state, dup := seen[id]; dup {
			snap.HardLinksDeduplicated++
			if managed && !state.managed {
				// Promote an unmanaged-first hard link into the managed bucket
				// so Managed (and Managed - Protected) stay consistent.
				state.bucket.sub(state.logical, state.allocated)
				snap.Unmanaged.sub(state.logical, state.allocated)
				bucket.add(state.logical, state.allocated, state.allocSupported)
				snap.Managed.add(state.logical, state.allocated, state.allocSupported)
				state.bucket = bucket
				state.managed = true
				seen[id] = state
			}
			if managed && !state.protected && isProtected != nil && isProtected(path, info) {
				state.protected = true
				seen[id] = state
				snap.Protected.add(state.logical, state.allocated, state.allocSupported)
			}
			if idx != nil && managed {
				idx.recordInodeLink(id, state.allocated, state.allocSupported, state.protected)
			}
			return id, state.allocated, state.allocSupported, state.protected
		}
	}
	bucket.add(logical, allocated, allocSupported)
	protected := false
	if managed {
		snap.Managed.add(logical, allocated, allocSupported)
		if isProtected != nil && isProtected(path, info) {
			protected = true
			snap.Protected.add(logical, allocated, allocSupported)
		}
		if idx != nil && id.valid {
			idx.recordInodeLink(id, allocated, allocSupported, protected)
		}
	} else {
		snap.Unmanaged.add(logical, allocated, allocSupported)
	}
	if id.valid {
		seen[id] = fileSeenState{
			bucket:         bucket,
			managed:        managed,
			protected:      protected,
			logical:        logical,
			allocated:      allocated,
			allocSupported: allocSupported,
		}
	}
	return id, allocated, allocSupported, protected
}
