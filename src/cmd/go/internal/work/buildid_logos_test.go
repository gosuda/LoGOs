// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"internal/bisect"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/internal/buildid"

	"golang.org/x/telemetry/counter/countertest"
)

func runCacheReasonChild(t *testing.T, run string) []byte {
	t.Helper()
	return runCacheReasonChildIn(t, run, t.TempDir())
}

func runCacheReasonChildIn(t *testing.T, run, dir string, env ...string) []byte {
	t.Helper()
	cmd := testenv.Command(t, testenv.Executable(t), "-test.run="+run)
	cmd.Env = append(cmd.Environ(), "GO_TEST_LOGOS_CACHE_CHILD=1",
		"GOROOT="+testenv.GOROOT(t), "GOENV=off", "GOCACHE="+dir, "GOCACHEPROG=")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cache decision subprocess: %v\n%s", err, out)
	}
	return out
}

func runCacheReasonTest(t *testing.T) {
	t.Helper()
	name, subtest, _ := strings.Cut(t.Name(), "/")
	runCacheReasonChild(t, "^"+name+"$/^"+subtest+"$")
}

func cacheVerifyStack(t *testing.T) string {
	t.Helper()
	t.Setenv("GODEBUG", "gocacheverify=1#vy")
	out := runCacheReasonChild(t, "^$")
	var id uint64
	found := false
	for line := range strings.Lines(string(out)) {
		short, h, ok := bisect.CutMarker(line)
		if !ok || !strings.Contains(short, "cmd/go/internal/cache.initEnv(") {
			continue
		}
		if found && h != id {
			t.Fatalf("cache.initEnv reported under stacks %#x and %#x\n%s", id, h, out)
		}
		id, found = h, true
	}
	if !found {
		t.Fatalf("no gocacheverify stack report names cmd/go/internal/cache.initEnv\n%s", out)
	}
	return fmt.Sprintf("x%016x", id)
}

func warmCacheReasonAction(t *testing.T, id cache.ActionID) string {
	t.Helper()
	buildID := buildid.HashToString(id) + "/cached-package"
	archive := "!<arch>\n__.PKGDEF\ngo object " + cfg.Goos + " " + cfg.Goarch + "\nbuild id \"" + buildID + "\"\n"
	if err := cache.PutBytes(cache.Default(), id, []byte(archive)); err != nil {
		t.Fatal(err)
	}
	return buildID
}

func TestUseCacheBypassReasons(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	for _, exp := range []struct {
		name, value string
		present     bool
	}{
		{"absent", "", false},
		{"empty", "", true},
		{"named", "logosarena", true},
	} {
		t.Run(exp.name, func(t *testing.T) {
			if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") == "1" {
				if got, ok := os.LookupEnv("GOEXPERIMENT"); got != exp.value || ok != exp.present {
					t.Fatalf("GOEXPERIMENT = (%q, %v), want (%q, %v)", got, ok, exp.value, exp.present)
				}
				testWarmCacheBypass(t)
				return
			}

			t.Setenv("GODEBUG", "")
			t.Setenv("GOEXPERIMENT", exp.value)
			if !exp.present {
				if err := os.Unsetenv("GOEXPERIMENT"); err != nil {
					t.Fatal(err)
				}
			}
			runCacheReasonTest(t)
		})
	}
}

func testWarmCacheBypass(t *testing.T) {
	t.Helper()
	if cfg.ExperimentErr != nil {
		t.Fatal(cfg.ExperimentErr)
	}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()
	b.IsCmdList = true

	cases := []struct {
		name        string
		buildA      bool
		logosEject  bool
		gcflags     []string
		logosNext   bool
		stale       bool
		staleReason string
		wantReason  string
	}{
		{name: "dash-a", buildA: true, wantReason: "build -a flag in use"},
		{name: "eject", logosEject: true, wantReason: "logos eject in use"},
		{name: "eject-flag", gcflags: []string{"-logos.eject=/tmp/out"}, wantReason: "logos eject in use"},
		{name: "next", logosNext: true, wantReason: "logos next in use"},
		{name: "dash-a-wins", buildA: true, logosEject: true, wantReason: "build -a flag in use"},
		{name: "keeps-earlier-stale", logosNext: true, stale: true, staleReason: "earlier reason", wantReason: "earlier reason"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg.BuildA = tc.buildA
			p := &load.Package{
				Standard:    true,
				Stale:       tc.stale,
				StaleReason: tc.staleReason,
			}
			p.Internal.LogosEject = tc.logosEject
			p.Internal.Gcflags = tc.gcflags
			p.Internal.LogosNext = tc.logosNext
			check := &Action{Mode: "check cache", Package: p}
			id, _, _, _, _, err := b.buildActionID(check)
			if err != nil {
				t.Fatal(err)
			}
			buildID := warmCacheReasonAction(t, id)
			a := &Action{Mode: "build", Package: p}
			beforeHit, beforeMiss, beforeRecompile := readCacheCounters(t)
			if _, err := b.checkCacheForBuild(check, a, ""); err != nil {
				t.Fatal(err)
			}
			afterHit, afterMiss, afterRecompile := readCacheCounters(t)
			if got := afterHit - beforeHit; got != 0 {
				t.Errorf("cache hit counter delta = %d, want 0", got)
			}
			if got := afterMiss - beforeMiss; got != 0 {
				t.Errorf("cache miss counter delta = %d, want 0", got)
			}
			if got := afterRecompile - beforeRecompile; got != 0 {
				t.Errorf("stdlib recompile counter delta = %d, want 0", got)
			}
			if a.built != "" || !p.Stale || p.StaleReason != tc.wantReason {
				t.Fatalf("bypass: built = %q, stale = %v, reason = %q; want no output, true, %q", a.built, p.Stale, p.StaleReason, tc.wantReason)
			}

			cfg.BuildA = false
			normal := &Action{Mode: "build", Package: &load.Package{}}
			if !b.useCache(normal, id, "", false) || normal.buildID != buildID || normal.Package.Stale || normal.Package.StaleReason != "" {
				t.Fatalf("cached rebuild: built = %q, build ID = %q, stale = %v, reason = %q; want hit %q without bypass", normal.built, normal.buildID, normal.Package.Stale, normal.Package.StaleReason, buildID)
			}
		})
	}
}

func TestUseCacheVerifyMissSeparated(t *testing.T) {
	child := os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") == "1"
	var cacheStack string
	if !child {
		cacheStack = cacheVerifyStack(t)
	}
	for _, tc := range []struct {
		name, godebug, wantReason string
		warm                      bool
	}{
		{"ordinary-miss", "", "build ID mismatch", false},
		{"verify-forced", "gocacheverify=1", "GODEBUG=gocacheverify=1 in use", true},
		{"verify-at-cache-stack-only", "gocacheverify=1#" + cacheStack, "GODEBUG=gocacheverify=1 in use", true},
		{"verify-except-cache-stack", "gocacheverify=1#-" + cacheStack, "build ID mismatch", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !child {
				t.Setenv("GODEBUG", tc.godebug)
				runCacheReasonTest(t)
				return
			}

			id := cache.ActionID{1}
			if tc.warm {
				warmCacheReasonAction(t, id)
			}
			testCacheMissCounters(t, id, tc.wantReason)
		})
	}
}

func readCacheCounters(t *testing.T) (hits, misses, recompiled uint64) {
	t.Helper()
	hits, err := countertest.ReadCounter(counterCacheHit)
	if err != nil {
		t.Fatalf("read hit counter: %v", err)
	}
	misses, err = countertest.ReadCounter(counterCacheMiss)
	if err != nil {
		t.Fatalf("read miss counter: %v", err)
	}
	recompiled, err = countertest.ReadCounter(stdlibRecompiled)
	if err != nil {
		t.Fatalf("read stdlib recompile counter: %v", err)
	}
	return hits, misses, recompiled
}

func testCacheMissCounters(t *testing.T, id cache.ActionID, wantReason string) {
	t.Helper()
	beforeHit, beforeMiss, beforeRecompile := readCacheCounters(t)
	a := &Action{Mode: "build", Package: &load.Package{Standard: true}}
	if (&Builder{}).useCache(a, id, "", false) || !a.Package.Stale || a.Package.StaleReason != wantReason {
		t.Errorf("cache miss: built = %q, stale = %v, reason = %q; want no output, true, %q", a.built, a.Package.Stale, a.Package.StaleReason, wantReason)
	}
	afterHit, afterMiss, afterRecompile := readCacheCounters(t)
	if got := afterHit - beforeHit; got != 0 {
		t.Errorf("cache hit counter delta = %d, want 0", got)
	}
	if got := afterMiss - beforeMiss; got != 1 {
		t.Errorf("cache miss counter delta = %d, want 1", got)
	}
	if got := afterRecompile - beforeRecompile; got != 1 {
		t.Errorf("stdlib recompile counter delta = %d, want 1", got)
	}
}

func TestRequiredArchiveExport(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	for _, name := range []string{"required-success", "required-write-failure", "optional-success", "optional-write-failure"} {
		t.Run(name, func(t *testing.T) {
			if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") == "1" {
				runRequiredArchiveExportChild(t, name)
				return
			}
			dir := t.TempDir()
			run := "^TestRequiredArchiveExport$/^" + name + "$"
			work := "GO_TEST_ARCHIVE_DIR=" + t.TempDir()
			if strings.HasPrefix(name, "optional-") {
				runCacheReasonChildIn(t, run, dir, work, "GODEBUG=gocacheverify=1", "GO_TEST_ARCHIVE_READ=0")
				runCacheReasonChildIn(t, run, dir, work, "GODEBUG=", "GO_TEST_ARCHIVE_READ=1")
				return
			}
			runCacheReasonChildIn(t, run, dir, work, "GODEBUG=", "GO_TEST_ARCHIVE_READ=0")
		})
	}
}

func compileExport(t *testing.T, id string) string {
	t.Helper()
	dir := os.Getenv("GO_TEST_ARCHIVE_DIR")
	src, target := filepath.Join(dir, "p.go"), filepath.Join(dir, "p.a")
	if err := os.WriteFile(src, []byte("package p\nconst Answer = 42\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := testenv.Command(t, testenv.GoToolPath(t), "tool", "compile", "-p", "p", "-buildid", id, "-o", target, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	return target
}

func runRequiredArchiveExportChild(t *testing.T, name string) {
	t.Helper()
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()
	b.NeedExport = !strings.HasPrefix(name, "optional-")
	h := cache.NewHash("build")
	fmt.Fprintln(h, name)
	id := cache.ActionID(h.Sum())
	if os.Getenv("GO_TEST_ARCHIVE_READ") == "1" {
		checkArchiveReader(t, b, id)
		return
	}
	a := &Action{Mode: "build", Package: &load.Package{}}
	if b.useCache(a, id, "", false) {
		t.Fatal("unexpected hit in a fresh cache")
	}
	target := compileExport(t, a.buildID)
	index := filepath.Join(os.Getenv("GOCACHE"), fmt.Sprintf("%02x", id[0]), fmt.Sprintf("%x-a", id))
	blocked := strings.HasSuffix(name, "-write-failure")
	if blocked {
		if err := os.Mkdir(index, 0700); err != nil {
			t.Fatal(err)
		}
	}
	err := b.updateBuildID(a, target)
	if b.NeedExport && blocked {
		if pe, ok := errors.AsType[*os.PathError](err); !ok || pe.Path != index {
			t.Fatalf("required export lost the index write error: %v", err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	checkArchiveResult(t, b, a, target)
	if !b.NeedExport {
		if _, err := cache.Default().Get(id); !errors.Is(err, cache.ErrVerifyMode) {
			t.Fatalf("optional cache lookup = %v, want %v", err, cache.ErrVerifyMode)
		}
		cachedArchivePath(t, target)
	}
}

func cachedArchivePath(t *testing.T, target string) string {
	t.Helper()
	workBytes, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	path := cache.Default().OutputFile(cache.OutputID(sha256.Sum256(workBytes)))
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, workBytes) {
		t.Fatalf("cached archive %q does not match %q: %v", path, target, err)
	}
	return path
}

func checkArchiveReader(t *testing.T, b *Builder, id cache.ActionID) {
	t.Helper()
	if _, err := cache.Default().Get(id); errors.Is(err, cache.ErrVerifyMode) {
		t.Fatal("warm reader still in verification mode")
	}
	a := &Action{Mode: "build", Package: &load.Package{}}
	wantHit := !strings.HasSuffix(t.Name(), "-write-failure")
	if hit := b.useCache(a, id, "", false); hit != wantHit {
		t.Fatalf("warm cache hit = %v, want %v", hit, wantHit)
	}
	if wantHit {
		target := filepath.Join(os.Getenv("GO_TEST_ARCHIVE_DIR"), "p.a")
		checkArchiveResult(t, b, a, target)
		if want := cachedArchivePath(t, target); a.built != want {
			t.Fatalf("warm archive = %q, want %q", a.built, want)
		}
	}
}

func checkArchiveResult(t *testing.T, b *Builder, a *Action, target string) {
	t.Helper()
	if got, err := buildid.ReadFile(target); err != nil || got == "" || got != a.buildID {
		t.Fatalf("work archive ID = %q, %v; want %q", got, err, a.buildID)
	}
	if !b.NeedExport || strings.HasSuffix(t.Name(), "-write-failure") {
		if a.Package.Export != "" || a.Package.BuildID != "" {
			t.Fatalf("unexpected export %q, ID %q", a.Package.Export, a.Package.BuildID)
		}
		return
	}
	want, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(a.Package.Export)
	if err != nil || !bytes.Equal(got, want) || a.Package.BuildID != a.buildID {
		t.Fatalf("bad export %q (ID %q): %v", a.Package.Export, a.Package.BuildID, err)
	}
	warm := &Action{Mode: "build", Package: &load.Package{}}
	if !b.useCache(warm, a.actionID, "", false) || warm.built != a.Package.Export || warm.buildID != a.buildID {
		t.Fatalf("warm hit = %q (%q), want %q (%q)", warm.built, warm.buildID, a.Package.Export, a.buildID)
	}
}
