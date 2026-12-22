// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"time"

	"cmd/go/internal/cache"
	"cmd/go/internal/work"
)

// Keep the reference separate from the link ID's own test log: that log
// may still select a valid result for other input values. The versioned
// subkey contains exactly one binary-content test ID, not a result.
func testResultLinkKey(linkID cache.ActionID) cache.ActionID {
	return cache.Subkey(linkID, "test-result-link-v1")
}

func (c *runCache) tryLinkResult(ctx context.Context, store cache.Cache, a *work.Action, id string) bool {
	if c.tryCacheWithID(ctx, store, a, id, &c.id1) {
		return true
	}
	if c.covMetaIncomplete {
		return false
	}
	if c.disableCache {
		return false
	}
	ref, _, err := cache.GetBytes(store, testResultLinkKey(c.id1))
	if err != nil || len(ref) != cache.HashSize {
		return false
	}
	target := cache.ActionID(ref)
	if target == (cache.ActionID{}) || target == c.id1 {
		return false
	}
	if cache.DebugTest {
		fmt.Fprintf(os.Stderr, "testcache: %s: test ID %x links to content test ID %x\n", a.Package.ImportPath, c.id1, target)
	}
	return c.tryCacheResult(ctx, store, a, target)
}

func (c *runCache) tryContentResult(ctx context.Context, store cache.Cache, a *work.Action, id string) {
	if !c.tryCacheWithID(ctx, store, a, id, &c.id2) {
		return
	}
	if c.id1 == (cache.ActionID{}) || c.id1 == c.id2 {
		return
	}
	_, _, err := cache.PutNoVerify(store, testResultLinkKey(c.id1), bytes.NewReader(c.id2[:]))
	if err != nil && cache.DebugTest {
		fmt.Fprintf(os.Stderr, "testcache: %s: cannot record link test ID %x: %v\n", a.Package.ImportPath, c.id1, err)
	}
}

func splitTestTime(output []byte, importPath string) (before, after []byte, ok bool) {
	start := bytes.LastIndexByte(output[:len(output)-1], '\n') + 1
	line, ok := bytes.CutPrefix(output[start:], []byte("ok  \t"))
	if !ok {
		return nil, nil, false
	}
	pkg, rest, ok := bytes.Cut(line, []byte("\t"))
	if !ok || string(pkg) != importPath {
		return nil, nil, false
	}
	end := bytes.IndexAny(rest, "\t \n[")
	if end < 2 || rest[end-1] != 's' {
		return nil, nil, false
	}
	if elapsed, err := time.ParseDuration(string(rest[:end])); err != nil || elapsed < 0 {
		return nil, nil, false
	}
	return output[:len(output)-len(rest)], rest[end:], true
}

func (c *runCache) useCachedCoverage(store cache.Cache, a *work.Action, testID, inputsID cache.ActionID) bool {
	if testCoverProfile == "" && c.covMeta == (cache.ActionID{}) {
		return true
	}
	profile, _, err := cache.GetFile(store, coverProfileAndInputKey(testID, inputsID, c.covMeta))
	if err != nil {
		if cache.DebugTest {
			if testCoverProfile != "" {
				fmt.Fprintf(os.Stderr, "testcache: %s: cached cover profile missing: %v\n", a.Package.ImportPath, err)
			} else {
				fmt.Fprintf(os.Stderr, "testcache: %s: coverage metadata changed, re-running test: %v\n", a.Package.ImportPath, err)
			}
		}
		return false
	}
	if testCoverProfile != "" {
		mergeCoverProfile(profile)
	}
	return true
}
