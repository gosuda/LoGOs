// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"cmd/go/internal/cache"
	"cmd/go/internal/load"
)

func runLinkActionMandatory(id byte) *Action {
	return makeRunLinkAction(id, true, false)
}

func runLinkActionOptional(id byte) *Action {
	return makeRunLinkAction(id, false, true)
}

func makeRunLinkAction(id byte, mandatory, optional bool) *Action {
	var actionID cache.ActionID
	actionID[0] = id
	actionID[1] = id
	p := &load.Package{ImportPath: "example.com/runprog", Name: "main"}
	p.Internal.ExeName = "runprog"
	return &Action{
		Mode:                    "link",
		Package:                 p,
		CacheExecutable:         mandatory,
		CacheExecutableOptional: optional,
		output:                  []byte{},
		actionID:                actionID,
		cachedExecutable:        "stale-sentinel",
	}
}

func writeRunTarget(t *testing.T, payload []byte) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "runprog")
	if err := os.WriteFile(target, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	return target
}

func assertRunTargetIntact(t *testing.T, target string, payload []byte) {
	t.Helper()
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("live work target removed or unreadable: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("live work target changed: got %d bytes, want %d", len(got), len(payload))
	}
}

func assertCachedExecutableContent(t *testing.T, a *Action, target string, payload []byte) {
	t.Helper()
	cached := a.CachedExecutable()
	if cached == "" || cached == "stale-sentinel" {
		t.Fatalf("CachedExecutable = %q, want a real cache path", cached)
	}
	if cached == target {
		t.Fatalf("CachedExecutable = %q, want a persistent copy distinct from the work target", cached)
	}
	got, err := os.ReadFile(cached)
	if err != nil {
		t.Fatalf("CachedExecutable %q is not a readable file: %v", cached, err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("cached executable content mismatch: got %d bytes, want %d", len(got), len(payload))
	}
}

func TestRunCacheExecutableMandatoryWrite(t *testing.T) {
	dc, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()

	payload := bytes.Repeat([]byte("runprog-linked-"), 512)
	target := writeRunTarget(t, payload)

	a := runLinkActionMandatory(1)
	b.cacheLinkExecutable(a, target, dc)

	assertCachedExecutableContent(t, a, target, payload)
	assertRunTargetIntact(t, target, payload)
}

func TestRunCacheExecutableOptionalAdmitsWrite(t *testing.T) {
	dc, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()

	payload := bytes.Repeat([]byte("runprog-linked-"), 512)
	target := writeRunTarget(t, payload)

	a := runLinkActionOptional(2)
	b.cacheLinkExecutable(a, target, dc)

	assertCachedExecutableContent(t, a, target, payload)

	cachedFile, entry, err := cache.GetFile(dc, a.actionID)
	if err != nil {
		t.Fatalf("cache.GetFile(dc, a.actionID) failed after optional write: %v", err)
	}
	if cachedFile != a.CachedExecutable() {
		t.Fatalf("cache.GetFile(dc, a.actionID) = %q, want %q (a.CachedExecutable())", cachedFile, a.CachedExecutable())
	}
	if sha256.Sum256(payload) != entry.OutputID {
		t.Fatalf("entry.OutputID mismatch: got %x, want %x (sha256 of payload)", entry.OutputID, sha256.Sum256(payload))
	}
	if int64(entry.Size) != int64(len(payload)) {
		t.Fatalf("entry.Size = %d, want %d (len(payload))", entry.Size, len(payload))
	}
	indexed, err := os.ReadFile(cachedFile)
	if err != nil {
		t.Fatalf("indexed cache file is not readable: %v", err)
	}
	if !bytes.Equal(indexed, payload) {
		t.Fatalf("indexed cache file content mismatch: got %d bytes, want %d", len(indexed), len(payload))
	}

	assertRunTargetIntact(t, target, payload)
}

func TestRunCacheExecutableFailedWriteLeavesNoCachedPath(t *testing.T) {
	assertFailedWriteLeavesNoCachedPath(t, runLinkActionOptional(3))
	assertFailedWriteLeavesNoCachedPath(t, runLinkActionMandatory(3))
}

func assertFailedWriteLeavesNoCachedPath(t *testing.T, a *Action) {
	t.Helper()
	dir := t.TempDir()
	dc, err := cache.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}

	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()

	payload := bytes.Repeat([]byte("runprog-linked-"), 512)
	target := writeRunTarget(t, payload)

	b.cacheLinkExecutable(a, target, dc)

	if got := a.CachedExecutable(); got != "" {
		t.Fatalf("%v: failed write returned cached path %q, want empty so the work file runs", a.CacheExecutableOptional, got)
	}
	assertRunTargetIntact(t, target, payload)
}

func TestRunCacheExecutableOptionalTrialGate(t *testing.T) {
	dc, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()

	payload := bytes.Repeat([]byte("runprog-linked-"), 512)
	target := writeRunTarget(t, payload)

	t.Setenv(cache.RunCacheTrialEnv, "16384")

	a := runLinkActionOptional(4)
	b.cacheLinkExecutable(a, target, dc)
	if got := a.CachedExecutable(); got != "" {
		t.Fatalf("first optional call: CachedExecutable() = %q, want empty", got)
	}
	assertRunTargetIntact(t, target, payload)

	b.cacheLinkExecutable(a, target, dc)
	assertCachedExecutableContent(t, a, target, payload)

	mandatory := runLinkActionMandatory(5)
	b.cacheLinkExecutable(mandatory, target, dc)
	assertCachedExecutableContent(t, mandatory, target, payload)
}
