// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// UsageCounts measures distinct regular files, not directory entries.
// AllocatedEstimated reports whether any allocation used logical size instead.
type UsageCounts struct {
	Files              int64
	LogicalBytes       int64
	AllocatedBytes     int64
	AllocatedEstimated bool
}

type fileID struct {
	device uint64
	index  uint64
}

type fileMeasurement struct {
	links     uint64
	logical   int64
	allocated int64
	modified  time.Time
	estimated bool
}

type countedFile struct {
	fileMeasurement
	bucket    *UsageCounts
	protected bool
}

type fileInventory struct {
	linked                                            map[fileID]countedFile
	fuzzEstimates, unknownEstimates, controlEstimates int64
}

func (c *UsageCounts) add(m fileMeasurement) {
	c.Files++
	c.LogicalBytes += m.logical
	c.AllocatedBytes += m.allocated
	c.AllocatedEstimated = c.AllocatedEstimated || m.estimated
}

func (inv *fileInventory) count(s *DiskUsageSnapshot, bucket *UsageCounts, dir *os.Root, info fs.FileInfo, protected bool) error {
	id, m, err := measureFile(dir, info)
	if err != nil {
		return err
	}
	file := countedFile{m, bucket, protected}
	if !file.managed(s) {
		file.protected = false
	}
	if prev, ok := inv.linked[id]; ok {
		if prev.fileMeasurement != m {
			return errors.New("cache file changed between hard links")
		}
		s.HardLinksDeduplicated++
		if file.rank(s) <= prev.rank(s) {
			if file.protected && !prev.protected {
				s.Protected.add(m)
				prev.protected = true
				inv.linked[id] = prev
			}
			return nil
		}
		inv.unchargeNonManaged(s, prev)
	}
	inv.charge(s, file)
	if m.links > 1 {
		if inv.linked == nil {
			inv.linked = make(map[fileID]countedFile)
		}
		inv.linked[id] = file
	}
	return nil
}

func (f countedFile) managed(s *DiskUsageSnapshot) bool {
	return f.bucket == &s.Actions || f.bucket == &s.Payloads || f.bucket == &s.Executables
}

// rank orders top-level accounting groups along Control < Unmanaged < Managed
// so hard-linked aliases promote deterministically regardless of directory order.
func (f countedFile) rank(s *DiskUsageSnapshot) int {
	switch {
	case f.managed(s):
		return 2
	case f.bucket == &s.Control:
		return 0
	default:
		return 1
	}
}

func (inv *fileInventory) charge(s *DiskUsageSnapshot, f countedFile) {
	if f.bucket == &s.Control {
		inv.adjustControl(s, f, 1)
		return
	}
	if !f.managed(s) {
		inv.adjustUnmanaged(s, f, 1)
		return
	}
	f.bucket.add(f.fileMeasurement)
	s.Managed.add(f.fileMeasurement)
	if f.protected {
		s.Protected.add(f.fileMeasurement)
	}
}

func (inv *fileInventory) unchargeNonManaged(s *DiskUsageSnapshot, f countedFile) {
	if f.bucket == &s.Control {
		inv.adjustControl(s, f, -1)
		return
	}
	inv.adjustUnmanaged(s, f, -1)
}

func (inv *fileInventory) adjustControl(s *DiskUsageSnapshot, f countedFile, delta int64) {
	m := f.fileMeasurement
	if m.estimated {
		inv.controlEstimates += delta
	}
	s.Control.Files += delta
	s.Control.LogicalBytes += delta * m.logical
	s.Control.AllocatedBytes += delta * m.allocated
	s.Control.AllocatedEstimated = inv.controlEstimates != 0
}

func (inv *fileInventory) adjustUnmanaged(s *DiskUsageSnapshot, f countedFile, delta int64) {
	bucket, m := f.bucket, f.fileMeasurement
	estimates := &inv.unknownEstimates
	if bucket == &s.Fuzz {
		estimates = &inv.fuzzEstimates
	}
	if m.estimated {
		*estimates += delta
	}
	for _, c := range []*UsageCounts{bucket, &s.Unmanaged} {
		c.Files += delta
		c.LogicalBytes += delta * m.logical
		c.AllocatedBytes += delta * m.allocated
	}
	bucket.AllocatedEstimated = *estimates != 0
	s.Unmanaged.AllocatedEstimated = inv.fuzzEstimates+inv.unknownEstimates != 0
}
