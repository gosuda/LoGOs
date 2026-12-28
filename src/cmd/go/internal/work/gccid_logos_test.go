// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLogosGccToolIDDiskCacheHitAndInvalidation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell wrapper test")
	}
	tmp := t.TempDir()
	t.Setenv("GOCACHE", filepath.Join(tmp, "gocache"))

	hitsFile := filepath.Join(tmp, "hits")
	fakeCC := filepath.Join(tmp, "fake-cc")
	script := "#!/bin/sh\necho x >> " + hitsFile + "\necho 'gcc version 14.2.0 (LoGOs test)' >&2\nexit 0\n"
	if err := os.WriteFile(fakeCC, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	b1 := NewBuilder(filepath.Join(tmp, "w1"), nil)
	t.Cleanup(func() { b1.Close() })
	id1, exe1, err := b1.gccToolIDArgs([]string{fakeCC, "-m64"}, "c")
	if err != nil {
		t.Fatalf("b1.gccToolIDArgs: %v", err)
	}

	// Fresh Builder in a separate instance/workdir must hit disk cache without spawning fake-cc again.
	b2 := NewBuilder(filepath.Join(tmp, "w2"), nil)
	t.Cleanup(func() { b2.Close() })
	id2, exe2, err := b2.gccToolIDArgs([]string{fakeCC, "-m64"}, "c")
	if err != nil {
		t.Fatalf("b2.gccToolIDArgs: %v", err)
	}
	if id1 != id2 || exe1 != exe2 {
		t.Fatalf("cache mismatch: (%q, %q) vs (%q, %q)", id1, exe1, id2, exe2)
	}
	hits, err := os.ReadFile(hitsFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 { // "x\n" = 1 invocation
		t.Fatalf("expected 1 driver spawn across 2 Builders, got %d bytes (%q)", len(hits), hits)
	}

	// Modifying the compiler binary mtime/content must invalidate the disk cache.
	future := time.Now().Add(2 * time.Second)
	script2 := "#!/bin/sh\necho x >> " + hitsFile + "\necho 'gcc version 15.1.0 (LoGOs test)' >&2\nexit 0\n"
	if err := os.WriteFile(fakeCC, []byte(script2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(fakeCC, future, future); err != nil {
		t.Fatal(err)
	}

	b3 := NewBuilder(filepath.Join(tmp, "w3"), nil)
	t.Cleanup(func() { b3.Close() })
	id3, _, err := b3.gccToolIDArgs([]string{fakeCC, "-m64"}, "c")
	if err != nil {
		t.Fatalf("b3.gccToolIDArgs: %v", err)
	}
	if id3 == id1 {
		t.Fatalf("expected updated compiler ID after binary update, still got %q", id3)
	}
}
