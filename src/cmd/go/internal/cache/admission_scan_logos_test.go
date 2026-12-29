// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOptionalExecutableOutputIdentity(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// The executable name itself can look like a different cache entry.
	other := OutputID(dummyID(9))
	name := optionalOutputTag(&other) + optionalOutputFileSuffix
	out, size, err := c.PutExecutable(dummyID(3), name, strings.NewReader("tool"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		measure optionalMeasure
	}{
		{"shards", nil},
		{"injected", measuredUniqueFiles(dir)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &optionalBudget{dir: dir, measure: tc.measure}
			for id, want := range map[OutputID]int64{out: size, other: 0} {
				_, exec, _, _, present, _, err := b.usageLocked(ActionID{}, optionalOutputTag(&id))
				if err != nil {
					t.Fatal(err)
				}
				if exec != size || present != want {
					t.Errorf("output %x: executable bytes = %d, present = %d, want %d, %d", id, exec, present, size, want)
				}
			}
		})
	}
}

func TestOptionalMarkerTokenWithHyphens(t *testing.T) {
	m := optionalMarker{key: dummyID(1), tag: unknownOutputTag, payload: 8, index: entrySize, kind: optionalCopyArchive}
	const token = "123.token-with-hyphens"
	got, suffix, err := parseOptionalMarkerName(m.name(token))
	if err != nil || got != m || suffix != token {
		t.Fatalf("parsed marker = %+v, %q, %v, want %+v, %q, nil", got, suffix, err, m, token)
	}
}

func TestRemoveOptionalSightings(t *testing.T) {
	b := &optionalBudget{dir: t.TempDir()}
	dir := filepath.Join(b.dir, optionalPendingDirName)
	if err := os.Mkdir(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	target := optionalMarker{key: dummyID(1), tag: unknownOutputTag, payload: 8, index: entrySize, kind: optionalCopySighting}
	duplicate, other, owner := target, target, target
	duplicate.payload++
	other.key = dummyID(2)
	owner.kind = optionalCopyExecutable
	pending := other
	pending.kind = optionalCopyArchive
	stale := pending.name("stale.1")
	wantRemoved := map[string]bool{
		target.name(optionalCommittedToken):    true,
		duplicate.name(optionalCommittedToken): true,
		other.name(optionalCommittedToken):     false,
		owner.name(optionalCommittedToken):     false,
		target.name(""):                        false, // malformed
		stale:                                  true,
	}
	for name := range wantRemoved {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	// An unrelated expired reservation must still pass through readOptionalMarker.
	old := time.Now().Add(-2 * optionalPendingTTL)
	if err := os.Chtimes(filepath.Join(dir, stale), old, old); err != nil {
		t.Fatal(err)
	}
	b.removeSightingsLocked(target.key)
	for name, removed := range wantRemoved {
		_, err := os.Stat(filepath.Join(dir, name))
		if (removed && !os.IsNotExist(err)) || (!removed && err != nil) {
			t.Errorf("stat %q after cleanup: %v, want removed = %t", name, err, removed)
		}
	}
}

func writeOptionalBenchmarkMarkers(b *testing.B, root string, sightings, owners int) {
	b.Helper()
	dir := filepath.Join(root, optionalPendingDirName)
	if err := os.Mkdir(dir, 0o777); err != nil {
		b.Fatal(err)
	}
	for i := range sightings + owners {
		m := optionalMarker{key: dummyID(i), tag: unknownOutputTag, payload: 8, index: entrySize, kind: optionalCopyArchive}
		if i < sightings {
			m.kind = optionalCopySighting
		}
		if err := os.WriteFile(filepath.Join(dir, m.name(optionalCommittedToken)), nil, 0o666); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRemoveOptionalSightings(b *testing.B) {
	for _, n := range []int{0, 256, 4096} {
		b.Run(fmt.Sprintf("sightings=%d", n), func(b *testing.B) {
			budget := &optionalBudget{dir: b.TempDir()}
			writeOptionalBenchmarkMarkers(b, budget.dir, n, 0)
			// An executable admitted on first sight has no earlier sighting to remove.
			key := ActionID(dummyID(n))
			b.ReportAllocs()
			for b.Loop() {
				budget.removeSightingsLocked(key)
			}
		})
	}
}

func BenchmarkOptionalMarkerUsage(b *testing.B) {
	for _, tc := range []struct{ sightings, owners int }{{0, 1}, {256, 1}, {4096, 1}, {0, 256}} {
		b.Run(fmt.Sprintf("sightings=%d/owners=%d", tc.sightings, tc.owners), func(b *testing.B) {
			// Isolate real marker directory reads from the payload shard walk.
			budget := &optionalBudget{dir: b.TempDir(), measure: func(func(string, int64)) error { return nil }}
			writeOptionalBenchmarkMarkers(b, budget.dir, tc.sightings, tc.owners)
			want := int64(tc.owners) * (8 + entrySize)
			b.ReportAllocs()
			for b.Loop() {
				used, _, _, _, _, sighted, err := budget.usageLocked(ActionID{}, unknownOutputTag)
				if err != nil || used != want || sighted != (tc.sightings > 0) {
					b.Fatalf("used = %d, sighted = %t, err = %v", used, sighted, err)
				}
			}
		})
	}
}
