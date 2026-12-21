// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"fmt"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type usageSnapshots struct {
	started   atomic.Uint64
	mu        sync.Mutex
	published uint64
	last      *DiskUsageSnapshot
}

// ScanUsage scans the cache without refreshing entries. Only complete scans
// can replace the last snapshot, in order of scan start, not completion.
func (c *DiskCache) ScanUsage(opts ScanOptions) (DiskUsageSnapshot, error) {
	sequence := c.usage.started.Add(1)
	s, err := ScanDiskCache(c.dir, opts)
	if err != nil || !s.Complete {
		return s, err
	}

	c.usage.mu.Lock()
	if sequence > c.usage.published {
		snapshot := s
		snapshot.ScanErrors = nil
		c.usage.last = &snapshot
		c.usage.published = sequence
	}
	c.usage.mu.Unlock()
	return s, nil
}

// LastUsageSnapshot returns the most recent complete scan, if any.
func (c *DiskCache) LastUsageSnapshot() (DiskUsageSnapshot, bool) {
	c.usage.mu.Lock()
	last := c.usage.last
	c.usage.mu.Unlock()
	if last == nil {
		return DiskUsageSnapshot{}, false
	}
	return *last, true
}

func (c *DiskCache) reportUsage(now, cutoff time.Time) {
	s, err := c.ScanUsage(ScanOptions{
		Now: func() time.Time { return now },
		IsProtected: func(_ string, info fs.FileInfo) bool {
			return !info.ModTime().Before(cutoff)
		},
	})
	fmt.Fprintf(os.Stderr, "cache usage: complete=%t actions=%+v payloads=%+v executables=%+v fuzz=%+v unclassified=%+v managed=%+v protected=%+v unmanaged=%+v missingTargets=%d unreferencedPayloads=%d incompleteEntries=%d symlinksSkipped=%d hardLinksDeduplicated=%d scanErrors=%d\n",
		err == nil && s.Complete, s.Actions, s.Payloads, s.Executables, s.Fuzz, s.Unclassified,
		s.Managed, s.Protected, s.Unmanaged, s.MissingTargets, s.UnreferencedPayloads,
		s.IncompleteEntries, s.SymlinksSkipped, s.HardLinksDeduplicated, len(s.ScanErrors))
}
