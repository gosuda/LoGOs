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
	"time"
)

// ScanOptions controls a read-only cache scan. Nil callbacks select no
// protection and the current wall clock.
type ScanOptions struct {
	IsProtected func(path string, info fs.FileInfo) bool
	Now         func() time.Time
}

// DiskUsageSnapshot describes stored files, not the sizes claimed by actions.
// Protected is a subset of Managed. Missing and unreferenced outputs are
// observations, not instructions to remove files.
type DiskUsageSnapshot struct {
	Root       string
	ScannedAt  time.Time
	Complete   bool
	ScanErrors []string

	Actions, Payloads, Executables UsageCounts
	Fuzz, Unclassified             UsageCounts
	Managed, Protected, Unmanaged  UsageCounts

	SymlinksSkipped, HardLinksDeduplicated int64
	MissingTargets, UnreferencedPayloads   int64
	IncompleteEntries                      int64
}

// CanAuthorizeEviction reports whether the scan is complete enough for policy use.
func (s *DiskUsageSnapshot) CanAuthorizeEviction() bool {
	return s.Complete && len(s.ScanErrors) == 0
}

type outputObservation struct {
	refs    int64
	present bool
}

type usageScan struct {
	DiskUsageSnapshot
	opts    ScanOptions
	files   fileInventory
	outputs map[OutputID]outputObservation
	samples []scanSample
}

type scanSample struct {
	path string
	info fs.FileInfo
}

type scanEntry struct {
	path       string
	info       fs.FileInfo
	bucket     *UsageCounts
	shard      string
	id         OutputID
	executable bool
}

// ScanDiskCache measures dir without initializing the cache or marking entries used.
func ScanDiskCache(dir string, opts ScanOptions) (DiskUsageSnapshot, error) {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	s := usageScan{opts: opts, outputs: make(map[OutputID]outputObservation)}
	s.Root, s.ScannedAt = dir, now()
	err := s.scanRoot(dir)
	if err != nil {
		s.ScanErrors = append(s.ScanErrors, err.Error())
	} else {
		for _, out := range s.outputs {
			if !out.present {
				s.MissingTargets += out.refs
			} else if out.refs == 0 {
				s.UnreferencedPayloads++
			}
		}
	}
	s.Complete = len(s.ScanErrors) == 0
	return s.DiskUsageSnapshot, err
}

func (s *usageScan) scanRoot(dir string) error {
	if dir != "" {
		dir = filepath.Clean(dir)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		s.SymlinksSkipped++
	}
	if !info.IsDir() {
		return fmt.Errorf("cache root %s is not a directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := s.walk(root, scanEntry{path: dir, info: info}); err != nil {
		return err
	}
	for _, sample := range s.samples {
		name, err := filepath.Rel(dir, sample.path)
		if err != nil {
			return err
		}
		if err := checkSample(name, sample.info, root.Lstat); err != nil {
			return err
		}
	}
	return checkSample(dir, info, os.Lstat)
}

func checkSample(name string, before fs.FileInfo, stat func(string) (fs.FileInfo, error)) error {
	after, err := stat(name)
	if err != nil {
		return err
	}
	if before.Mode().Type() != after.Mode().Type() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("cache entry %s changed during scan", name)
	}
	return nil
}

func (s *usageScan) walk(dir *os.Root, parent scanEntry) error {
	if err := checkSample(".", parent.info, dir.Stat); err != nil {
		return err
	}
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return err
	}
	var singleRegular bool
	for _, entry := range entries {
		info, err := dir.Lstat(entry.Name())
		if err != nil {
			return err
		}
		singleRegular = len(entries) == 1 && info.Mode().IsRegular()
		child := scanEntry{path: filepath.Join(parent.path, entry.Name()), info: info, bucket: parent.bucket}
		if info.IsDir() || info.Mode().IsRegular() {
			s.samples = append(s.samples, scanSample{path: child.path, info: info})
		}
		if child.bucket == nil {
			s.classify(&child, parent.shard)
		}
		if err := s.visit(dir, child); err != nil {
			return err
		}
	}
	if parent.executable {
		if singleRegular {
			s.recordOutput(parent.id)
		} else {
			s.IncompleteEntries++
		}
	}
	return nil
}

func (s *usageScan) classify(child *scanEntry, shard string) {
	name := child.info.Name()
	child.bucket = &s.Unclassified
	if shard == "" {
		if name == "fuzz" && child.info.IsDir() {
			child.bucket = &s.Fuzz
		}
		if len(name) == 2 && lowerHex(name) {
			child.shard = name
			if child.info.IsDir() {
				child.bucket = nil
			}
		}
		return
	}
	if len(name) != hexSize+2 || name[:2] != shard || !lowerHex(name[:hexSize]) {
		return
	}
	hex.Decode(child.id[:], []byte(name[:hexSize]))
	switch name[hexSize:] {
	case "-a":
		child.bucket = &s.Actions
	case "-d":
		child.bucket = &s.Payloads
		if child.info.IsDir() {
			child.bucket = &s.Executables
			child.executable = true
		}
	}
}

func lowerHex(name string) bool {
	for _, c := range name {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *usageScan) visit(dir *os.Root, child scanEntry) error {
	mode := child.info.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		s.SymlinksSkipped++
		if child.shard != "" || child.bucket == &s.Actions || child.bucket == &s.Payloads || child.bucket == &s.Executables {
			s.ScanErrors = append(s.ScanErrors, "skipping cache symlink "+child.path)
		}
	case mode.IsDir():
		if child.bucket == &s.Actions {
			s.IncompleteEntries++
			child.bucket = &s.Unclassified
		}
		sub, err := dir.OpenRoot(child.info.Name())
		if err != nil {
			return err
		}
		defer sub.Close()
		if err := s.walk(sub, child); err != nil {
			return err
		}
		return checkSample(child.info.Name(), child.info, dir.Lstat)
	case mode.IsRegular():
		return s.regular(dir, child)
	}
	return nil
}

func (s *usageScan) regular(dir *os.Root, child scanEntry) error {
	protected := false
	if s.opts.IsProtected != nil {
		protected = s.opts.IsProtected(child.path, child.info)
		if err := checkSample(child.info.Name(), child.info, dir.Lstat); err != nil {
			return err
		}
	}
	if child.bucket == &s.Actions {
		if err := s.action(dir, child.info, ActionID(child.id)); err != nil {
			return err
		}
	}
	if err := s.files.count(&s.DiskUsageSnapshot, child.bucket, dir, child.info, protected); err != nil {
		return err
	}
	if child.bucket == &s.Payloads {
		s.recordOutput(child.id)
	}
	return nil
}

func (s *usageScan) recordOutput(id OutputID) {
	out := s.outputs[id]
	out.present = true
	s.outputs[id] = out
}

func (s *usageScan) action(dir *os.Root, info fs.FileInfo, id ActionID) error {
	f, err := dir.Open(info.Name())
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, opened) {
		return fmt.Errorf("cache action %s replaced during scan", info.Name())
	}
	entry, readErr := readActionEntry(f, id)
	if err := checkSample(info.Name(), info, dir.Lstat); err != nil {
		return err
	}
	if readErr != nil {
		if _, ok := errors.AsType[*os.PathError](readErr); ok {
			return readErr
		}
		s.IncompleteEntries++
		return nil
	}
	out := s.outputs[entry.OutputID]
	out.refs++
	s.outputs[entry.OutputID] = out
	return nil
}
