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

	fakeBFD := filepath.Join(tmp, "fake-ld.bfd")
	fakeGold := filepath.Join(tmp, "fake-ld.gold")
	fakeLLD := filepath.Join(tmp, "fake-ld.lld")
	for _, bin := range []string{fakeBFD, fakeGold, fakeLLD} {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate a Clang driver configured to default to ld.gold even though --print-prog-name=ld returns BFD ld.
	ldLink := filepath.Join(tmp, "ld.selected")
	if err := os.Symlink(fakeGold, ldLink); err != nil {
		t.Fatal(err)
	}

	hitsFile := filepath.Join(tmp, "probe_hits")
	fakeCC := filepath.Join(tmp, "fake-ld-cc")
	script := `#!/bin/sh
is_dry=0
sel="` + ldLink + `"
for arg in "$@"; do
  case "$arg" in
    --print-prog-name=ld) echo "` + fakeBFD + `"; exit 0 ;;
    -fuse-ld=lld) sel="` + fakeLLD + `" ;;
    '-###') is_dry=1 ;;
  esac
done
if [ "$is_dry" = "1" ]; then
  echo ' "` + fakeCC + `" "-cc1" "-x" "c"' >&2
  echo " \"$sel\" -m elf_x86_64" >&2
  exit 0
fi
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

	// Updating the driver's configured default linker fakeGold (even though --print-prog-name=ld points to fakeBFD!)
	// must invalidate cached default probes without touching fakeCC or fakeBFD.
	future2 := future.Add(2 * time.Second)
	if err := os.Chtimes(fakeGold, future2, future2); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
		t.Fatal("re-probed -no-pie after configured default ld.gold update unexpectedly false")
	}
	hits3, err := os.ReadFile(hitsFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits3) != 18 {
		t.Fatalf("expected configured default ld.gold mtime change to trigger 1 new probe (18 bytes), got %d bytes", len(hits3))
	}

	// Updating the -fuse-ld=lld binary (without touching fakeCC or fakeGold!) must invalidate -fuse-ld=lld probes.
	future3 := future2.Add(2 * time.Second)
	if err := os.Chtimes(fakeLLD, future3, future3); err != nil {
		t.Fatal(err)
	}
	if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "lld", "-Wl,--build-id=0x1234") {
		t.Fatal("cold -fuse-ld=lld probe unexpectedly false")
	}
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

	// Switching symlink target ld.selected -> fakeBFD without touching fakeCC must invalidate.
	_ = os.Remove(ldLink)
	if err := os.Symlink(fakeBFD, ldLink); err != nil {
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

func TestLogosLinkerFlagSupportedTargetPrefixedDriverSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX wrapper test")
	}
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCACHE", filepath.Join(tmp, "gocache"))
	t.Setenv("COMPILER_PATH", "")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	oldTmp, oldFlags, oldExt := *flagTmpdir, ldflag, flagExtldflags
	*flagTmpdir = filepath.Join(tmp, "linktmp")
	if err := os.MkdirAll(*flagTmpdir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		*flagTmpdir, ldflag, flagExtldflags = oldTmp, oldFlags, oldExt
		logosDriverProgMemo = sync.Map{}
	})
	ldflag, flagExtldflags = nil, nil
	logosDriverProgMemo = sync.Map{}

	elfLD := filepath.Join(binDir, "x86_64-linux-gnu-ld")
	mingwLD := filepath.Join(binDir, "x86_64-w64-mingw32-ld")
	for _, bin := range []string{elfLD, mingwLD} {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	hitsFile := filepath.Join(tmp, "target_hits")
	sharedClang := filepath.Join(binDir, "clang-17")
	script := `#!/bin/sh
invoked=$(basename "$0")
sel="` + elfLD + `"
is_mingw=0
case "$invoked" in
  x86_64-w64-mingw32-*)
    sel="` + mingwLD + `"
    is_mingw=1
    ;;
esac
for arg in "$@"; do
  case "$arg" in
    '-###')
      echo ' "` + sharedClang + `" "-cc1" "-x" "c"' >&2
      echo " \"$sel\"" >&2
      exit 0
      ;;
  esac
done
printf '%s\n' "$invoked" >> "` + hitsFile + `"
if [ "$is_mingw" = "1" ]; then
  for arg in "$@"; do
    case "$arg" in
      -Wl,--build-id=*)
        echo "x86_64-w64-mingw32-ld: unrecognized option '--build-id=0x1234567890abcdef'" >&2
        exit 1
        ;;
    esac
  done
fi
exit 0
`
	if err := os.WriteFile(sharedClang, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	linuxClang := filepath.Join(binDir, "x86_64-linux-gnu-clang")
	mingwClang := filepath.Join(binDir, "x86_64-w64-mingw32-clang")
	if err := os.Symlink(sharedClang, linuxClang); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sharedClang, mingwClang); err != nil {
		t.Fatal(err)
	}

	const buildIDFlag = "-Wl,--build-id=0x1234567890abcdef"
	if !logosLinkerFlagSupported(sys.ArchAMD64, "x86_64-linux-gnu-clang", "", buildIDFlag) {
		t.Fatal("expected x86_64-linux-gnu-clang to support --build-id")
	}
	if logosLinkerFlagSupported(sys.ArchAMD64, "x86_64-w64-mingw32-clang", "", buildIDFlag) {
		t.Fatal("x86_64-w64-mingw32-clang reused cached true from x86_64-linux-gnu-clang")
	}
	// Warm lookups for both symlinks must hit their respective persistent entries without re-spawning.
	logosDriverProgMemo = sync.Map{}
	if !logosLinkerFlagSupported(sys.ArchAMD64, "x86_64-linux-gnu-clang", "", buildIDFlag) {
		t.Fatal("warm x86_64-linux-gnu-clang unexpectedly false")
	}
	if logosLinkerFlagSupported(sys.ArchAMD64, "x86_64-w64-mingw32-clang", "", buildIDFlag) {
		t.Fatal("warm x86_64-w64-mingw32-clang unexpectedly true")
	}
	rawHits, err := os.ReadFile(hitsFile)
	if err != nil {
		t.Fatal(err)
	}
	wantHits := "x86_64-linux-gnu-clang\nx86_64-w64-mingw32-clang\n"
	if string(rawHits) != wantHits {
		t.Fatalf("probe invocations = %q, want %q", string(rawHits), wantHits)
	}
}

func TestLogosLinkerFlagSupportedEarlierSearchWinner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX wrapper test")
	}
	for _, source := range []string{"-B", "PATH"} {
		t.Run(source, func(t *testing.T) { testLogosEarlierSearchWinner(t, source) })
	}
}

func testLogosEarlierSearchWinner(t *testing.T, source string) {
	tmp, earlier, later := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("GOCACHE", filepath.Join(tmp, "gocache"))
	t.Setenv("COMPILER_PATH", "")
	oldTmp, oldFlags, oldExt := *flagTmpdir, ldflag, flagExtldflags
	t.Cleanup(func() {
		*flagTmpdir, ldflag, flagExtldflags = oldTmp, oldFlags, oldExt
		logosDriverProgMemo = sync.Map{}
	})
	*flagTmpdir, ldflag, flagExtldflags = tmp, nil, nil
	if source == "-B" {
		ldflag = []string{"-B" + earlier}
		t.Setenv("PATH", later)
	} else {
		t.Setenv("PATH", earlier+string(os.PathListSeparator)+later)
	}

	// The driver prints the absolute winner, not the search it used.
	driver := filepath.Join(tmp, "cc")
	hits := filepath.Join(tmp, "hits")
	t.Setenv("PROBE_HITS", hits)
	const script = `#!/bin/sh
sel=$(command -v ld) || exit 2
dry=0
for arg in "$@"; do
  case "$arg" in
    -B*) if [ -x "${arg#-B}/ld" ]; then sel="${arg#-B}/ld"; fi ;;
    --ld-path=*) sel="${arg#--ld-path=}" ;;
    '-###') dry=1 ;;
  esac
done
if [ "$dry" = 1 ]; then
  printf ' "%s" -m elf_x86_64\n' "$sel" >&2
  exit 0
fi
exec "$sel" "$@"
`
	if err := os.WriteFile(driver, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	const accept = "#!/bin/sh\nprintf a >> \"$PROBE_HITS\"\n"
	const reject = "#!/bin/sh\nprintf r >> \"$PROBE_HITS\"\necho \"ld: unrecognized option '--export-dynamic-symbol=main'\" >&2\nexit 1\n"
	oldLD, newLD := filepath.Join(later, "ld"), filepath.Join(earlier, "ld")
	if err := os.WriteFile(oldLD, []byte(accept), 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(flag string, want bool, wantHits string) {
		t.Helper()
		if got := logosLinkerFlagSupported(sys.ArchAMD64, driver, "", flag); got != want {
			t.Fatalf("%s: supported = %v, want %v", flag, got, want)
		}
		if got, err := os.ReadFile(hits); err != nil || string(got) != wantHits {
			t.Fatalf("%s: linker probes = %q, want %q (err=%v)", flag, got, wantHits, err)
		}
	}
	const flag = "-Wl,--export-dynamic-symbol=main"
	check(flag, true, "a")
	check(flag, true, "a")
	check("--ld-path="+oldLD, true, "aa")

	// Leave the previous winner untouched. Both the disk result and
	// the in-process driver selection must notice the new linker.
	if err := os.WriteFile(newLD, []byte(reject), 0o755); err != nil {
		t.Fatal(err)
	}
	check(flag, false, "aar")
	check(flag, false, "aar")
	check("--ld-path="+oldLD, true, "aar")
	if err := os.WriteFile(newLD, []byte(accept), 0o755); err != nil {
		t.Fatal(err)
	}
	check(flag, true, "aara")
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

	fakeLD := filepath.Join(tmp, "fake-ld.bfd")
	if err := os.WriteFile(fakeLD, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	failModeFile := filepath.Join(tmp, "fail_mode")
	fakeCC := filepath.Join(tmp, "transient-cc")
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    '-###')
      echo " \"` + fakeLD + `\" -m elf_x86_64" >&2
      exit 0
      ;;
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
		if err := os.Remove(failModeFile); err != nil {
			t.Fatal(err)
		}
		if !logosLinkerFlagSupported(sys.ArchAMD64, fakeCC, "", "-no-pie") {
			t.Fatalf("transient mode %q poisoned persistent negative cache for -no-pie", mode)
		}
		if err := os.RemoveAll(filepath.Join(tmp, "gocache")); err != nil {
			t.Fatal(err)
		}
	}

	// Verify bypass when underlying linker identity cannot be established from driver link command.
	opaqueHits := filepath.Join(tmp, "opaque_hits")
	opaqueCC := filepath.Join(tmp, "opaque-cc")
	opaqueScript := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    '-###') exit 1 ;;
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
