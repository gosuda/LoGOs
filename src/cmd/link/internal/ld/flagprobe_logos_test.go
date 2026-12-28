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
		logosDriverProgMemo = sync.Map{}
	})
	createTrivialCOnce = sync.Once{}
	logosDriverProgMemo = sync.Map{}

	fakeLD := filepath.Join(tmp, "fake-ld.bfd")
	fakeLLD := filepath.Join(tmp, "fake-ld.lld")
	for _, bin := range []string{fakeLD, fakeLLD} {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ldLink := filepath.Join(tmp, "ld")
	if err := os.Symlink(fakeLD, ldLink); err != nil {
		t.Fatal(err)
	}

	hitsFile := filepath.Join(tmp, "probe_hits")
	fakeCC := filepath.Join(tmp, "fake-ld-cc")
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --print-prog-name=ld) echo "` + ldLink + `"; exit 0 ;;
    --print-prog-name=ld.lld) echo "` + fakeLLD + `"; exit 0 ;;
    --print-prog-name=*) echo ""; exit 0 ;;
  esac
done
echo p >> ` + hitsFile + `
for arg in "$@"; do
  case "$arg" in
    -Qunused-arguments) echo "gcc: error: unrecognized command-line option '-Qunused-arguments'" >&2; exit 1 ;;
    -Wl,--bad-flag) echo "ld: unrecognized option '--bad-flag'" >&2; exit 1 ;;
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
	// 7 cold probe spawns (5 supported + 2 unsupported), 0 warm spawns => 7 lines ("p\n" * 7 = 14 bytes).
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
		t.Fatalf("expected driver mtime change to trigger 1 new probe (16 bytes), got %d bytes", len(hits2))
	}

	// Updating the underlying default linker binary (without touching fakeCC!) must invalidate cached default-ld probes.
	future2 := future.Add(2 * time.Second)
	if err := os.Chtimes(fakeLD, future2, future2); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
		t.Fatal("re-probed -no-pie after underlying ld update unexpectedly false")
	}
	hits3, err := os.ReadFile(hitsFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits3) != 18 {
		t.Fatalf("expected underlying ld mtime change to trigger 1 new probe (18 bytes), got %d bytes", len(hits3))
	}

	// Updating the -fuse-ld=lld binary (without touching fakeCC or fakeLD!) must invalidate -fuse-ld=lld probes.
	future3 := future2.Add(2 * time.Second)
	if err := os.Chtimes(fakeLLD, future3, future3); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "lld", "-Wl,--build-id=0x1234") {
		t.Fatal("cold -fuse-ld=lld probe unexpectedly false")
	}
	// Warm hit before touching fakeLLD again must not spawn.
	hitsBeforeWarm, _ := os.ReadFile(hitsFile)
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "lld", "-Wl,--build-id=0x1234") {
		t.Fatal("warm -fuse-ld=lld probe unexpectedly false")
	}
	hitsAfterWarm, _ := os.ReadFile(hitsFile)
	if len(hitsAfterWarm) != len(hitsBeforeWarm) {
		t.Fatalf("expected 0 warm spawns for -fuse-ld=lld, got %d -> %d", len(hitsBeforeWarm), len(hitsAfterWarm))
	}
	future4 := future3.Add(2 * time.Second)
	if err := os.Chtimes(fakeLLD, future4, future4); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "lld", "-Wl,--build-id=0x1234") {
		t.Fatal("re-probed -fuse-ld=lld after underlying lld update unexpectedly false")
	}
	hitsAfterLLDTouch, _ := os.ReadFile(hitsFile)
	if len(hitsAfterLLDTouch) != len(hitsAfterWarm)+2 {
		t.Fatalf("expected underlying lld mtime change to trigger 1 new probe, got %d -> %d", len(hitsAfterWarm), len(hitsAfterLLDTouch))
	}

	// Switching symlink target ld -> fake-ld.alt (e.g. update-alternatives) without touching fakeCC must invalidate.
	fakeLDAlt := filepath.Join(tmp, "fake-ld.gold")
	if err := os.WriteFile(fakeLDAlt, []byte("#!/bin/sh\n# alt linker\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(ldLink)
	if err := os.Symlink(fakeLDAlt, ldLink); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
		t.Fatal("re-probed -no-pie after ld symlink switch unexpectedly false")
	}
	hitsAfterSymlink, _ := os.ReadFile(hitsFile)
	if len(hitsAfterSymlink) != len(hitsAfterLLDTouch)+2 {
		t.Fatalf("expected ld symlink target switch to trigger 1 new probe, got %d -> %d", len(hitsAfterLLDTouch), len(hitsAfterSymlink))
	}

	t.Logf("7-flag (pos+neg) probe latency: cold=%v (7 spawns) -> warm=%v (0 spawns)", coldDur, warmDur)
}

func TestLogosLinkerFlagSupportedTransientFailuresNotCached(t *testing.T) {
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
		logosDriverProgMemo = sync.Map{}
	})
	createTrivialCOnce = sync.Once{}
	logosDriverProgMemo = sync.Map{}

	fakeLD := filepath.Join(tmp, "fake-ld")
	if err := os.WriteFile(fakeLD, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	failModeFile := filepath.Join(tmp, "fail_mode")
	fakeCC := filepath.Join(tmp, "transient-cc")
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --print-prog-name=ld) echo "` + fakeLD + `"; exit 0 ;;
  esac
done
mode=""
if [ -f "` + failModeFile + `" ]; then
  mode=$(cat "` + failModeFile + `")
fi
case "$mode" in
  enospc)
    echo "ld: final link failed: No space left on device" >&2
    exit 1
    ;;
  otherflag)
    echo "ld: unrecognized option '--bad-extldflag'" >&2
    exit 1
    ;;
  silent)
    exit 1
    ;;
  killed)
    kill -9 $$
    ;;
esac
exit 0
`
	if err := os.WriteFile(fakeCC, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"enospc", "otherflag", "silent", "killed"} {
		if err := os.WriteFile(failModeFile, []byte(mode), 0o644); err != nil {
			t.Fatal(err)
		}
		if logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
			t.Fatalf("expected failure during transient mode %q", mode)
		}
		// Repair transient condition without modifying fakeCC or fakeLD mtimes:
		// -no-pie must immediately succeed because transient/unrelated failures were not cached.
		if err := os.Remove(failModeFile); err != nil {
			t.Fatal(err)
		}
		if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
			t.Fatalf("transient mode %q poisoned persistent negative cache for -no-pie", mode)
		}
		// Clear cache dir before testing next transient failure mode.
		if err := os.RemoveAll(filepath.Join(tmp, "gocache")); err != nil {
			t.Fatal(err)
		}
	}

	// Verify bypass when underlying linker identity cannot be established.
	opaqueHits := filepath.Join(tmp, "opaque_hits")
	opaqueCC := filepath.Join(tmp, "opaque-cc")
	opaqueScript := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --print-prog-name=*) exit 1 ;;
  esac
done
echo x >> "` + opaqueHits + `"
exit 0
`
	if err := os.WriteFile(opaqueCC, []byte(opaqueScript), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if !logosLinkerFlagSupported(sys.ArchAMD64, opaqueCC, "", "-no-pie") {
			t.Fatal("opaqueCC probe unexpectedly false")
		}
	}
	rawHits, err := os.ReadFile(opaqueHits)
	if err != nil || len(rawHits) != 4 {
		t.Fatalf("expected unresolvable underlying linker to bypass persistent caching (2 spawns = 4 bytes), got %d bytes (err=%v)", len(rawHits), err)
	}
}
