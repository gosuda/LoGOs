// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"fmt"
	"os"
	"sync"

	"cmd/go/internal/cache"
	"cmd/go/internal/fsys"
	"cmd/internal/buildid"
)

type inputFile struct {
	path string
	hash string
	info os.FileInfo
}

type inputSnapshot struct {
	files   []inputFile
	mu      sync.Mutex
	changed string
}

func (s *inputSnapshot) captureFileInfo() error {
	for i := range s.files {
		input := &s.files[i]
		if input.hash == "" {
			continue
		}
		f, err := os.Open(fsys.Actual(input.path))
		if err != nil {
			return fmt.Errorf("input changed during build: %s: %w", input.path, err)
		}
		// File.Stat captures the identity from the handle even on Windows.
		input.info, err = f.Stat()
		f.Close()
		if err != nil {
			return fmt.Errorf("input changed during build: %s: %w", input.path, err)
		}
	}
	return nil
}

func changedInput(a *Action) string {
	s := a.inputSnapshot
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changed != "" {
		return s.changed
	}
	for i := range s.files {
		input := &s.files[i]
		before := input.info
		if input.hash == "" || before == nil {
			continue
		}
		now, err := os.Stat(fsys.Actual(input.path))
		if err != nil || before.Size() != now.Size() || !before.ModTime().Equal(now.ModTime()) || !os.SameFile(before, now) {
			s.changed = input.path
			return s.changed
		}
	}
	for i := range s.files {
		input := &s.files[i]
		if input.hash == "" {
			continue
		}
		sum, err := cache.ReadFileHash(fsys.Actual(input.path))
		if err != nil || buildid.HashToString(sum) != input.hash {
			s.changed = input.path
			return s.changed
		}
	}
	return ""
}
