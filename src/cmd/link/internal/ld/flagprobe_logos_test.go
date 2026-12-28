// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"cmd/internal/sys"
)

func TestLogosLinkerFlagSupportedPersistentCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX wrapper test")
	}
	tmp := t.TempDir()
	t.Setenv("GOCACHE", filepath.Join(tmp, "gocache"))
	oldTmp := *flagTmpdir
	*flagTmpdir = filepath.Join(tmp, "linktmp")
	if err := os.MkdirAll(*flagTmpdir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		*flagTmpdir = oldTmp
		createTrivialCOnce = sync.Once{}
	})
	createTrivialCOnce = sync.Once{}

	hitsFile := filepath.Join(tmp, "probe_hits")
	fakeCC := filepath.Join(tmp, "fake-ld-cc")
	script := `#!/bin/sh
echo p >> ` + hitsFile + `
for arg in "$@"; do
  case "$arg" in
    -Qunused-arguments|-Wl,--bad-flag) echo "unrecognized command line option" >&2; exit 1 ;;
  esac
done
exit 0
`
	if err := os.WriteFile(fakeCC, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	okFlags := []string{"-Wl,-z,now", "-Wl,-z,nocopyreloc", "-fuse-ld=lld", "-Wl,--build-id=0x1234", "-no-pie"}
	badFlags := []string{"-Qunused-arguments", "-Wl,--bad-flag"}

	t0 := time.Now()
	for _, f := range okFlags {
		if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", f) {
			t.Fatalf("cold probe %s unexpectedly false", f)
		}
	}
	for _, f := range badFlags {
		if logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", f) {
			t.Fatalf("cold negative probe %s unexpectedly true", f)
		}
	}
	coldDur := time.Since(t0)

	t1 := time.Now()
	for _, f := range okFlags {
		if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", f) {
			t.Fatalf("warm probe %s unexpectedly false", f)
		}
	}
	for _, f := range badFlags {
		if logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", f) {
			t.Fatalf("warm negative probe %s unexpectedly true", f)
		}
	}
	warmDur := time.Since(t1)

	hits, err := os.ReadFile(hitsFile)
	if err != nil {
		t.Fatal(err)
	}
	// 7 cold spawns (5 supported + 2 unsupported), 0 warm spawns => 7 lines ("p\n" * 7 = 14 bytes).
	if len(hits) != 14 {
		t.Fatalf("expected 7 cold spawns + 0 warm spawns (14 bytes), got %d bytes", len(hits))
	}

	// Updating driver mtime must invalidate cached probe results.
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(fakeCC, future, future); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
		t.Fatal("re-probed -no-pie unexpectedly false")
	}
	hits2, err := os.ReadFile(hitsFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits2) != 16 {
		t.Fatalf("expected mtime change to trigger 1 new probe (16 bytes), got %d bytes", len(hits2))
	}
	t.Logf("7-flag (pos+neg) probe latency: cold=%v (7 spawns) -> warm=%v (0 spawns)", coldDur, warmDur)
}
