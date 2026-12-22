// Copyright 2017 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

var coverMerge struct {
	f          *os.File
	sync.Mutex // for f.Write
}

// initCoverProfile initializes the test coverage profile.
// It must be run before any calls to mergeCoverProfile or closeCoverProfile.
// Using this function clears the profile in case it existed from a previous run,
// or in case it doesn't exist and the test is going to fail to create it (or not run).
func initCoverProfile() {
	if testCoverProfile == "" || testC {
		return
	}
	if !filepath.IsAbs(testCoverProfile) {
		testCoverProfile = filepath.Join(testOutputDir.getAbs(), testCoverProfile)
	}

	// No mutex - caller's responsibility to call with no racing goroutines.
	f, err := os.Create(testCoverProfile)
	if err != nil {
		base.Fatalf("%v", err)
	}
	_, err = fmt.Fprintf(f, "mode: %s\n", cfg.BuildCoverMode)
	if err != nil {
		base.Fatalf("%v", err)
	}
	coverMerge.f = f
}

// mergeCoverProfile merges file into the profile stored in testCoverProfile.
// Errors encountered are logged and cause a non-zero exit status.
func mergeCoverProfile(file string) {
	if coverMerge.f == nil {
		return
	}
	coverMerge.Lock()
	defer coverMerge.Unlock()

	expect := fmt.Sprintf("mode: %s\n", cfg.BuildCoverMode)
	buf := make([]byte, len(expect))
	r, err := os.Open(file)
	if err != nil {
		// Test did not create profile, which is OK.
		return
	}
	defer r.Close()

	n, err := io.ReadFull(r, buf)
	if n == 0 {
		return
	}
	if err != nil || string(buf) != expect {
		base.Errorf("test wrote malformed coverage profile %s: header %q, expected %q: %v", file, string(buf), expect, err)
		return
	}
	appendCoverRows(r)
}

func mergeCachedCoverProfile(profile []byte) bool {
	rows, ok := bytes.CutPrefix(profile, []byte("mode: "+cfg.BuildCoverMode+"\n"))
	if !ok {
		return false
	}
	for rest := rows; len(rest) != 0; {
		end := bytes.IndexByte(rest, '\n')
		if end < 0 || !validCoverRow(rest[:end]) {
			return false
		}
		rest = rest[end+1:]
	}
	coverMerge.Lock()
	defer coverMerge.Unlock()
	return appendCoverRows(bytes.NewReader(rows))
}

func validCoverRow(row []byte) bool {
	// Parse from the right: file names may contain spaces and colons.
	for _, sep := range "  .,.:" {
		i := bytes.LastIndexByte(row, byte(sep))
		if i <= 0 {
			return false
		}
		if _, err := strconv.ParseUint(string(row[i+1:]), 10, 32); err != nil {
			return false
		}
		row = row[:i]
	}
	return true
}

// The caller holds coverMerge.Mutex for the entire append and rollback.
func appendCoverRows(rows io.Reader) bool {
	f := coverMerge.f
	offset, seekErr := f.Seek(0, io.SeekCurrent)
	n, err := io.Copy(f, rows)
	if err == nil {
		return true
	}
	base.Errorf("saving coverage profile: %v", err)
	if n != 0 {
		if seekErr != nil {
			base.Fatalf("cannot restore coverage profile offset: %v", seekErr)
		}
		if err := f.Truncate(offset); err != nil {
			base.Fatalf("truncating coverage profile: %v", err)
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			base.Fatalf("restoring coverage profile offset: %v", err)
		}
	}
	return false
}

func closeCoverProfile() {
	if coverMerge.f == nil {
		return
	}
	if err := coverMerge.f.Close(); err != nil {
		base.Errorf("closing coverage profile: %v", err)
	}
}
