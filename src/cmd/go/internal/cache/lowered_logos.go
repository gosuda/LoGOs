// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"cmd/go/internal/lockedfile"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (c *DiskCache) trimLowered(cutoff time.Time) {
	root := filepath.Join(c.dir, "logos-lowered")
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return
	}
	lock, err := lockedfile.Edit(filepath.Join(root, ".lock"))
	if err != nil {
		return
	}
	defer lock.Close()
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !isLoweredHash(entry.Name()) {
			continue
		}
		path := filepath.Join(root, entry.Name())
		info, err := entry.Info()
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		files, err := os.ReadDir(path)
		if err != nil {
			continue
		}
		for _, file := range files {
			if !strings.HasSuffix(file.Name(), ".go") && !strings.HasPrefix(file.Name(), ".tmp-") {
				continue
			}
			fileInfo, err := file.Info()
			if err != nil || !fileInfo.Mode().IsRegular() {
				continue
			}
			if !fileInfo.ModTime().Before(cutoff) {
				continue
			}
			os.Remove(filepath.Join(path, file.Name()))
		}
		os.Remove(path)
	}
}

func isLoweredHash(name string) bool {
	if len(name) != 64 {
		return false
	}
	for i := range len(name) {
		b := name[i]
		if ('0' <= b && b <= '9') || ('a' <= b && b <= 'f') {
			continue
		}
		return false
	}
	return true
}
