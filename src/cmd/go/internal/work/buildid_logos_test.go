// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"fmt"
	"internal/bisect"
	"internal/testenv"
	"os"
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
	cmd := testenv.Command(t, testenv.Executable(t), "-test.run="+run)
	cmd.Env = append(cmd.Environ(), "GO_TEST_LOGOS_CACHE_CHILD=1",
		"GOROOT="+testenv.GOROOT(t), "GOENV=off", "GOCACHE="+t.TempDir(), "GOCACHEPROG=")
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
			id, _, _ := b.buildActionID(check)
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
