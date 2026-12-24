// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"context"
	"fmt"
	"internal/testenv"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/work"
)

func testInputAction(dir string) *work.Action {
	a := &work.Action{Package: new(load.Package)}
	a.Package.Dir, a.Package.Root = dir, dir
	a.Package.ImportPath = "example.org/inputs"
	return a
}

func writeTestInputFile(t testing.TB, name string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(name, []byte(name), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(name, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

type inputObservation struct {
	id    cache.ActionID
	err   error
	trace string
}

func observeTestInputs(t *testing.T, run func() (cache.ActionID, error)) inputObservation {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	stderr, debug := os.Stderr, cache.DebugTest
	os.Stderr, cache.DebugTest = f, true
	defer func() { os.Stderr, cache.DebugTest = stderr, debug }()
	id, runErr := run()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	trace, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return inputObservation{id, runErr, string(trace)}
}

func compareTestInputs(t *testing.T, a *work.Action, body string, wantErr error) cache.ActionID {
	t.Helper()
	ctx := t.Context()
	serial := observeTestInputs(t, func() (cache.ActionID, error) {
		return computeTestInputsIDSerial(ctx, a, []byte(body))
	})
	if serial.err != wantErr || (serial.id == cache.ActionID{}) != (wantErr != nil) {
		t.Fatalf("serial result = %+v, want error %v", serial, wantErr)
	}
	auto := observeTestInputs(t, func() (cache.ActionID, error) {
		return computeTestInputsID(ctx, a, []byte(string(testlogMagic)+body))
	})
	if auto != serial {
		t.Fatalf("automatic result = %+v, want serial %+v", auto, serial)
	}
	parallel := observeTestInputs(t, func() (cache.ActionID, error) {
		return computeTestInputsIDParallel(ctx, a, []byte(body), 3)
	})
	if traceTestInputHashes {
		serial.trace = testCacheTrace(serial.trace)
		parallel.trace = testCacheTrace(parallel.trace)
	}
	if parallel != serial {
		t.Fatalf("parallel result = %+v, want serial %+v", parallel, serial)
	}
	return serial.id
}

func testCacheTrace(trace string) string {
	var out strings.Builder
	for line := range strings.Lines(trace) {
		if strings.HasPrefix(line, "testcache: ") {
			out.WriteString(line)
		}
	}
	return out.String()
}

func TestParallelInputs(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub dir")
	if err := os.Mkdir(sub, 0777); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	writeTestInputFile(t, filepath.Join(dir, "same"), old)
	writeTestInputFile(t, filepath.Join(sub, "same"), old)
	outside := filepath.Join(t.TempDir(), "outside")
	writeTestInputFile(t, outside, time.Now().Add(time.Hour))
	a := testInputAction(dir)
	var log strings.Builder
	for i := range 3 * testInputWindow {
		fmt.Fprintf(&log, "stat missing%d\n", i)
	}
	fmt.Fprintf(&log, "\nopen same\nstat same\nopen same\nopen %s\nchdir %s\nopen same\nstat same\nopen .\nopen missing\nchdir %s\nopen same\n", outside, sub, dir)
	body := log.String()
	id := compareTestInputs(t, a, body, nil)
	writeTestInputFile(t, filepath.Join(sub, "same"), old.Add(-time.Hour))
	if compareTestInputs(t, a, body, nil) == id {
		t.Fatal("changing the second relative input did not invalidate the result")
	}
	a.Package.Root = ""
	compareTestInputs(t, a, body, nil)
}

func TestParallelInputsSymlinks(t *testing.T) {
	testenv.MustHaveSymlink(t)
	dir, other := t.TempDir(), t.TempDir()
	file := filepath.Join(dir, "file")
	writeTestInputFile(t, file, time.Now().Add(-time.Hour))
	alias := filepath.Join(other, "alias")
	for link, target := range map[string]string{alias: file, filepath.Join(dir, "inside"): file, filepath.Join(dir, "dangling"): filepath.Join(other, "missing")} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	compareTestInputs(t, testInputAction(dir), "stat inside\nopen inside\nstat dangling\nopen dangling\nstat "+alias+"\nopen "+alias+"\n", nil)
}

func TestTestInputParentTraversal(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("test requires symlink parent traversal")
	}
	testenv.MustHaveSymlink(t)
	old := time.Now().Add(-time.Hour)

	t.Run("SiblingDanglingSymlink", func(t *testing.T) {
		parent := t.TempDir()
		root := filepath.Join(parent, "root")
		sibling := filepath.Join(parent, "sibling")
		testdata := filepath.Join(root, "testdata")
		for _, dir := range []string{testdata, sibling} {
			if err := os.MkdirAll(dir, 0777); err != nil {
				t.Fatal(err)
			}
		}
		link := filepath.Join(testdata, "link")
		if err := os.Symlink(filepath.Join(testdata, "missing"), link); err != nil {
			t.Fatal(err)
		}
		a := testInputAction(root)
		body := fmt.Sprintf("chdir %s\nstat ../%s/testdata/link\n", sibling, filepath.Base(root))
		id := compareTestInputs(t, a, body, nil)
		if again := compareTestInputs(t, a, body, nil); again != id {
			t.Fatal("dangling sibling symlink ID was not stable")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if compareTestInputs(t, a, body, nil) == id {
			t.Fatal("removing dangling sibling symlink did not change ID")
		}
	})

	t.Run("AliasInside", func(t *testing.T) {
		root := t.TempDir()
		deep := filepath.Join(root, "deep", "sub")
		if err := os.MkdirAll(deep, 0777); err != nil {
			t.Fatal(err)
		}
		flag := filepath.Join(root, "flag")
		writeTestInputFile(t, flag, old)
		alias := filepath.Join(root, "alias")
		if err := os.Symlink(deep, alias); err != nil {
			t.Fatal(err)
		}
		a := testInputAction(root)
		body := "open alias/../../flag\nstat alias/../../flag\n"
		id := compareTestInputs(t, a, body, nil)
		writeTestInputFile(t, flag, old.Add(-time.Hour))
		changed := compareTestInputs(t, a, body, nil)
		if changed == id {
			t.Fatal("changing flag reached via alias inside root did not change ID")
		}
		if err := os.Remove(flag); err != nil {
			t.Fatal(err)
		}
		if compareTestInputs(t, a, body, nil) == changed {
			t.Fatal("removing flag reached via alias inside root did not change ID")
		}
	})

	t.Run("AliasOutside", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		sub := filepath.Join(outside, "sub")
		if err := os.MkdirAll(sub, 0777); err != nil {
			t.Fatal(err)
		}
		flag := filepath.Join(outside, "flag")
		writeTestInputFile(t, flag, old)
		alias := filepath.Join(root, "alias")
		if err := os.Symlink(sub, alias); err != nil {
			t.Fatal(err)
		}
		a := testInputAction(root)
		body := "open alias/../flag\nstat alias/../flag\n"
		id := compareTestInputs(t, a, body, nil)
		writeTestInputFile(t, flag, old.Add(-time.Hour))
		if compareTestInputs(t, a, body, nil) != id {
			t.Fatal("changing outside flag reached via alias affected ID")
		}
		if err := os.Remove(flag); err != nil {
			t.Fatal(err)
		}
		if compareTestInputs(t, a, body, nil) != id {
			t.Fatal("removing outside flag reached via alias affected ID")
		}
	})

	t.Run("DotDotSubstring", func(t *testing.T) {
		parent := t.TempDir()
		root := filepath.Join(parent, "root")
		sibling := filepath.Join(parent, "sibling")
		for _, dir := range []string{root, sibling} {
			if err := os.MkdirAll(dir, 0777); err != nil {
				t.Fatal(err)
			}
		}
		file := filepath.Join(sibling, "..data")
		writeTestInputFile(t, file, old)
		a := testInputAction(root)
		body := fmt.Sprintf("chdir %s\nstat ..data\n", sibling)
		id := compareTestInputs(t, a, body, nil)
		if err := os.WriteFile(file, []byte("..data rewritten with different length"), 0666); err != nil {
			t.Fatal(err)
		}
		if compareTestInputs(t, a, body, nil) != id {
			t.Fatal("rewriting ..data file in sibling affected ID")
		}
	})

	t.Run("AbsoluteSiblingEscape", func(t *testing.T) {
		parent := t.TempDir()
		root := filepath.Join(parent, "root")
		shared := filepath.Join(parent, "shared")
		for _, dir := range []string{root, shared} {
			if err := os.MkdirAll(dir, 0777); err != nil {
				t.Fatal(err)
			}
		}
		flag := filepath.Join(shared, "flag")
		writeTestInputFile(t, flag, old)
		a := testInputAction(root)
		path := root + "/../shared/flag"
		body := "stat " + path + "\nopen " + path + "\n"
		compareTestInputs(t, a, body, errBadTestInputs)
		if err := os.Remove(flag); err != nil {
			t.Fatal(err)
		}
		compareTestInputs(t, a, body, errBadTestInputs)
	})

	t.Run("ParentTraversalPermission", func(t *testing.T) {
		if runtime.GOOS == "windows" || runtime.GOOS == "plan9" || os.Geteuid() == 0 {
			t.Skip("test requires permission enforcement for non-root user")
		}
		root := t.TempDir()
		private := filepath.Join(root, "private")
		if err := os.Mkdir(private, 0777); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(private, 0777) })
		flag := filepath.Join(root, "flag")
		writeTestInputFile(t, flag, old)
		a := testInputAction(root)
		body := "stat private/../flag\nopen private/../flag\n"
		id := compareTestInputs(t, a, body, nil)
		if err := os.Chmod(private, 0000); err != nil {
			t.Fatal(err)
		}
		if compareTestInputs(t, a, body, nil) == id {
			t.Fatal("denying access to private directory did not change ID")
		}
		if err := os.Chmod(private, 0777); err != nil {
			t.Fatal(err)
		}
		if compareTestInputs(t, a, body, nil) != id {
			t.Fatal("restoring access to private directory did not restore ID")
		}
	})
}

func TestParallelInputsInheritedEnvironment(t *testing.T) {
	logos, direct, env := cfg.Logos, cfg.DirectLogos, cfg.OrigEnv
	defer func() { cfg.Logos, cfg.DirectLogos, cfg.OrigEnv = logos, direct, env }()
	cfg.Logos, cfg.DirectLogos = true, true
	cfg.OrigEnv = []string{"GODEBUG=x", "GOPATH=one", "TEST_INPUT=first", "TEST_INPUT=last", "LOGOS_OPT_LEVEL=1"}
	a := testInputAction(t.TempDir())
	body := "getenv TEST_INPUT\ngetenv NOT_SET\ngetenv LOGOS_OPT_LEVEL\n" + strings.Repeat("stat missing\n", testInputWindow)
	id := compareTestInputs(t, a, body, nil)
	cfg.OrigEnv[2], cfg.OrigEnv[4] = "TEST_INPUT=shadowed", "LOGOS_OPT_LEVEL=2"
	if compareTestInputs(t, a, body, nil) != id {
		t.Fatal("shadowed or filtered environment affected input ID")
	}
	for _, i := range []int{0, 1, 3} {
		cfg.OrigEnv[i] += "changed"
		if compareTestInputs(t, a, body, nil) == id {
			t.Fatalf("changing %q did not invalidate input ID", cfg.OrigEnv[i])
		}
		cfg.OrigEnv[i] = strings.TrimSuffix(cfg.OrigEnv[i], "changed")
	}
	cfg.DirectLogos = false
	if compareTestInputs(t, a, body, nil) == id {
		t.Fatal("implicit GOPATH did not affect direct mode")
	}
}

func TestParallelInputsErrorOrder(t *testing.T) {
	a := testInputAction(t.TempDir())
	first := filepath.Join(a.Package.Dir, "first")
	second := filepath.Join(a.Package.Dir, "second")
	for _, name := range []string{first, second} {
		writeTestInputFile(t, name, time.Now().Add(time.Hour))
	}
	prefix := strings.Repeat("stat missing\n", testInputWindow)
	compareTestInputs(t, a, prefix+"open first\nopen second\nbad\n", errFileTooNew)
	compareTestInputs(t, a, prefix+"open first\nunknown op\n", errFileTooNew)
	compareTestInputs(t, a, prefix+"bad\nopen first\n", errBadTestInputs)
	compareTestInputs(t, a, prefix+"unknown op\nopen first\n", errBadTestInputs)

	inputs := []testInput{{op: "open", name: first}, {op: "open", name: second}}
	inputs[1].resolve(t.Context(), a.Package.Root)
	inputs[0].resolve(t.Context(), a.Package.Root)
	if inputs[1].err != errFileTooNew || inputs[0].err != errFileTooNew {
		t.Fatalf("failed to produce two freshness errors: %+v", inputs)
	}
	got := observeTestInputs(t, func() (cache.ActionID, error) {
		return cache.ActionID{}, writeTestInputs(io.Discard, a.Package.ImportPath, inputs)
	})
	want := fmt.Sprintf("testcache: %s: input file %s: %s\n", a.Package.ImportPath, first, errFileTooNew)
	if got.err != errFileTooNew || got.trace != want {
		t.Fatalf("reverse completion = %+v, want first error %q", got, want)
	}
}

func TestParallelInputsCutoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testInputAction(t.TempDir())
		cutoff := time.Now().Add(-modTimeCutoff)
		writeTestInputFile(t, filepath.Join(a.Package.Dir, "old"), cutoff)
		writeTestInputFile(t, filepath.Join(a.Package.Dir, "recent"), cutoff.Add(modTimeCutoff))
		compareTestInputs(t, a, "open old\n", nil)
		compareTestInputs(t, a, "open recent\n", errFileTooNew)
	})
}

func TestParallelInputsCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testInputAction(t.TempDir())
		log := []byte(strings.Repeat("open missing\n", testInputWindow*3))
		previous := testInputSlots
		defer func() { testInputSlots = previous }()
		testInputSlots = make(chan struct{}, 2)
		testInputSlots <- struct{}{}
		testInputSlots <- struct{}{}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := computeTestInputsID(ctx, a, log); err != context.Canceled {
			t.Fatalf("blocked admission: got %v, want cancellation", err)
		}
		<-testInputSlots
		<-testInputSlots
		id, err := computeTestInputsIDParallel(ctx, a, log, 2)
		if err != context.Canceled || id != (cache.ActionID{}) {
			t.Fatalf("canceled validation = %x, %v", id, err)
		}
		compareTestInputs(t, a, string(log), nil)
		if len(testInputSlots) != 0 {
			t.Fatal("validation did not return its worker slots")
		}
	})
}

func TestParallelInputsSharedSlots(t *testing.T) {
	previous := testInputSlots
	defer func() { testInputSlots = previous }()
	testInputSlots = make(chan struct{}, 3)
	log := []byte(strings.Repeat("stat missing\nopen .\n", testInputWindow*2))
	var wg sync.WaitGroup
	ctx := t.Context()
	for i := range 8 {
		a := testInputAction(t.TempDir())
		a.Package.ImportPath = fmt.Sprintf("example.org/p%d", i)
		want, err := computeTestInputsIDSerial(ctx, a, log)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			got, err := computeTestInputsID(ctx, a, log)
			if got != want || err != nil {
				t.Errorf("%s: got %x, %v, want %x", a.Package.ImportPath, got, err, want)
			}
		})
	}
	wg.Wait()
	if len(testInputSlots) != 0 {
		t.Fatal("concurrent validations did not return their slots")
	}
}

func BenchmarkTestInputValidation(b *testing.B) {
	a := testInputAction(b.TempDir())
	old := time.Now().Add(-time.Hour)
	var log strings.Builder
	for i := range 1024 {
		name := fmt.Sprintf("input-%d", i)
		writeTestInputFile(b, filepath.Join(a.Package.Dir, name), old)
		fmt.Fprintf(&log, "open %s\n", name)
		switch i + 1 {
		case 8, 16, 32, 64, 128, 256, 512, 1024:
			body := []byte(log.String())
			for _, mode := range []string{"serial", "parallel", "auto"} {
				b.Run(fmt.Sprintf("%s/%d", mode, i+1), func(b *testing.B) {
					ctx := b.Context()
					b.ReportAllocs()
					for b.Loop() {
						var err error
						switch mode {
						case "serial":
							_, err = computeTestInputsIDSerial(ctx, a, body)
						case "parallel":
							_, err = computeTestInputsIDParallel(ctx, a, body, cap(testInputSlots))
						case "auto":
							_, err = computeTestInputsID(ctx, a, body)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		}
	}
}
