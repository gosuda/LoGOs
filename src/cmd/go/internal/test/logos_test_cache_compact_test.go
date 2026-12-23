// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"context"
	"fmt"
	"internal/testenv"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/work"
)

func compactAction(dir string) *work.Action {
	return &work.Action{Package: &load.Package{PackagePublic: load.PackagePublic{
		Dir:        dir,
		Root:       dir,
		ImportPath: "example.com/pkg",
	}}}
}

func inputsID(t testing.TB, a *work.Action, raw []byte, save *bytes.Buffer) cache.ActionID {
	t.Helper()
	id, err := computeTestInputsID(t.Context(), a, raw, save)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func compactInputs(t testing.TB, a *work.Action, raw []byte) []byte {
	t.Helper()
	inPlace := bytes.Clone(raw)
	saved := bytes.NewBuffer(inPlace[:0])
	id := inputsID(t, a, inPlace, saved)
	if want := inputsID(t, a, raw, nil); id != want {
		t.Fatalf("save ID %x, raw replay ID %x", id, want)
	}
	if got := inputsID(t, a, saved.Bytes(), nil); got != id {
		t.Fatalf("compact replay ID %x, want %x; log:\n%s", got, id, saved)
	}
	return saved.Bytes()
}

func TestComputeTestInputsIDCompact(t *testing.T) {
	testenv.MustHaveSymlink(t)
	a := compactAction(t.TempDir())
	inside := filepath.Join(a.Package.Dir, "input file")
	if err := os.WriteFile(inside, []byte("inside"), 0666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(inside, old, old); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing", "regular", "symlink", "parent symlink"} {
		t.Run(kind, func(t *testing.T) {
			outside := t.TempDir()
			original := filepath.Join(outside, "original")
			if err := os.WriteFile(original, nil, 0666); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(outside, "link")
			path, target := link, inside
			switch kind {
			case "regular":
				if err := os.WriteFile(link, nil, 0666); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(original, link); err != nil {
					t.Fatal(err)
				}
			case "parent symlink":
				if err := os.Symlink(outside, link); err != nil {
					t.Fatal(err)
				}
				path, target = filepath.Join(link, filepath.Base(inside)), a.Package.Dir
			}
			raw := fmt.Appendf(nil, "%sstat %s\nopen %s\n", testlogMagic, filepath.Join(filepath.Dir(path), "sibling"), path)
			saved := compactInputs(t, a, raw)
			if len(saved) >= len(raw) {
				t.Fatalf("distinct file records not compacted: %q", saved)
			}
			before := inputsID(t, a, saved, nil)
			if kind != "missing" {
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			want := inputsID(t, a, raw, nil)
			if got := inputsID(t, a, saved, nil); got != want || got == before {
				t.Fatalf("after retarget: compact %x, raw %x, before %x", got, want, before)
			}
		})
	}
}

func TestComputeTestInputsIDCompactChdir(t *testing.T) {
	a := compactAction(t.TempDir())
	sub := filepath.Join(a.Package.Dir, "sub dir")
	if err := os.Mkdir(sub, 0777); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Appendf(nil, "%sstat input\nchdir %s\nstat input\nopen .\nchdir %s\nstat input\n", testlogMagic, sub, a.Package.Dir)
	saved := compactInputs(t, a, raw)
	before := inputsID(t, a, saved, nil)
	if err := os.WriteFile(filepath.Join(sub, "input"), nil, 0666); err != nil {
		t.Fatal(err)
	}
	if got, want := inputsID(t, a, saved, nil), inputsID(t, a, raw, nil); got != want || got == before {
		t.Fatalf("after directory change: compact %x, raw %x, before %x", got, want, before)
	}
}

func TestCompactSymbolicChdir(t *testing.T) {
	testenv.MustHaveSymlink(t)
	a := compactAction(t.TempDir())
	outside := t.TempDir()
	other := filepath.Join(outside, "other")
	if err := os.Mkdir(other, 0777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(outside, "working")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Package.Dir, "input"), nil, 0666); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Appendf(nil, "%schdir %s\nstat input\nchdir %s\nstat input\n", testlogMagic, link, a.Package.Dir)
	saved := compactInputs(t, a, raw)
	before := inputsID(t, a, saved, nil)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a.Package.Dir, link); err != nil {
		t.Fatal(err)
	}
	if got, want := inputsID(t, a, saved, nil), inputsID(t, a, raw, nil); got != want || got == before {
		t.Fatalf("after symbolic chdir retarget: compact %x, raw %x, before %x", got, want, before)
	}
}

func TestCompactSymbolicParentChdir(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("test requires symlink parent traversal")
	}
	testenv.MustHaveSymlink(t)
	a := compactAction(t.TempDir())
	outside := t.TempDir()
	target := filepath.Join(outside, "target")
	if err := os.Mkdir(target, 0777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(outside, "working")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Appendf(nil, "%schdir %s/..\n", testlogMagic, link)
	for i := range testInputOmitMin {
		raw = fmt.Appendf(raw, "stat data/fixture/f%05d\n", i)
	}
	saved := compactInputs(t, a, raw)
	if bytes.Contains(saved, []byte("skip ")) {
		t.Fatalf("records below a symbolic parent directory omitted: %q", saved)
	}
	before := inputsID(t, a, saved, nil)
	fixture := filepath.Join(a.Package.Dir, "data", "fixture")
	if err := os.MkdirAll(fixture, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(a.Package.Dir, "data"), link); err != nil {
		t.Fatal(err)
	}
	moved, want := inputsID(t, a, saved, nil), inputsID(t, a, raw, nil)
	if moved != want || moved == before {
		t.Fatalf("after fixture moved into module: compact %x, raw %x, before %x", moved, want, before)
	}
	if err := os.WriteFile(filepath.Join(fixture, "f00000"), []byte("changed"), 0666); err != nil {
		t.Fatal(err)
	}
	if got := inputsID(t, a, saved, nil); got == moved {
		t.Fatal("changing fixture inside module did not change ID")
	}
}

func TestCompactInheritedInputs(t *testing.T) {
	testenv.MustHaveSymlink(t)
	orig, logos, direct := cfg.OrigEnv, cfg.Logos, cfg.DirectLogos
	t.Cleanup(func() { cfg.OrigEnv, cfg.Logos, cfg.DirectLogos = orig, logos, direct })
	a := compactAction(t.TempDir())
	inside := filepath.Join(a.Package.Dir, "input")
	if err := os.WriteFile(inside, []byte("inside"), 0666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(inside, old, old); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	original := filepath.Join(outside, "original")
	if err := os.WriteFile(original, nil, 0666); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(outside, "link")
	if err := os.Symlink(original, link); err != nil {
		t.Fatal(err)
	}
	a.Package.Root = ""
	raw := fmt.Appendf(nil, "%sstat %s\nopen %s\nstat /outside/a\nopen /outside/b\ngetenv COMPACT_ENV\nchdir %s\n", testlogMagic, link, link, a.Package.Dir)
	for _, driver := range []string{"go", "logos"} {
		t.Run(driver, func(t *testing.T) {
			cfg.Logos, cfg.DirectLogos = driver == "logos", driver == "logos"
			a.Package.Root = ""
			cfg.OrigEnv = nil
			saved := compactInputs(t, a, raw)
			if !bytes.Contains(saved, []byte("stat "+link+"\n")) || !bytes.Contains(saved, []byte("open+ "+filepath.Base(link)+"\n")) {
				t.Fatalf("rootless saved log missing link records: %q", saved)
			}
			before := inputsID(t, a, saved, nil)
			for _, key := range []string{"COMPACT_ENV", "GODEBUG", "GOPATH"} {
				cfg.OrigEnv = []string{key + "="}
				got, want := inputsID(t, a, saved, nil), inputsID(t, a, raw, nil)
				if got != want || (got != before) != (key != "GOPATH" || cfg.DirectLogos) {
					t.Errorf("%s set to empty: compact %x, raw %x, before %x", key, got, want, before)
				}
			}
		})
	}
	a.Package.Root = ""
	cfg.OrigEnv = nil
	saved := compactInputs(t, a, raw)
	a.Package.Root = a.Package.Dir
	before := inputsID(t, a, saved, nil)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inside, link); err != nil {
		t.Fatal(err)
	}
	if got, want := inputsID(t, a, saved, nil), inputsID(t, a, raw, nil); got != want || got == before {
		t.Fatalf("after retarget under root: compact %x, raw %x, before %x", got, want, before)
	}
}

func TestCompactOmittedDirectory(t *testing.T) {
	testenv.MustHaveSymlink(t)
	a := compactAction(t.TempDir())
	inside := filepath.Join(a.Package.Dir, "input")
	if err := os.WriteFile(inside, []byte("inside"), 0666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(inside, old, old); err != nil {
		t.Fatal(err)
	}
	log := func(dir string) []byte {
		raw := fmt.Appendf(nil, "%sstat input\ngetenv COMPACT_ENV\nstat %s\n", testlogMagic, filepath.Join(dir, filepath.Base(a.Package.Dir)))
		for i := range 2000 {
			raw = fmt.Appendf(raw, "stat %s\n", filepath.Join(dir, fmt.Sprintf("f%05d", i)))
		}
		return raw
	}
	symlink := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	mkdir := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Mkdir(dir, 0777); err != nil {
			t.Fatal(err)
		}
	}
	rejected := func(t *testing.T, saved []byte) {
		t.Helper()
		if id, err := computeTestInputsID(t.Context(), a, saved, nil); err != errTestInputsMoved || id != (cache.ActionID{}) {
			t.Fatalf("replay: ID %x, error %v; want zero ID, %v", id, err, errTestInputsMoved)
		}
	}
	same := func(t *testing.T, raw, saved []byte) {
		t.Helper()
		if got, want := inputsID(t, a, saved, nil), inputsID(t, a, raw, nil); got != want {
			t.Fatalf("compact replay ID %x, raw %x", got, want)
		}
	}
	for _, tc := range []struct {
		name string
		move func(t *testing.T, dir string)
		miss bool
	}{
		{"removed", func(t *testing.T, dir string) {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"symlink outside", func(t *testing.T, dir string) {
			symlink(t, t.TempDir(), filepath.Join(dir, "f00007"))
		}, false},
		{"missing name into root", func(t *testing.T, dir string) {
			symlink(t, inside, filepath.Join(dir, "f00007"))
		}, true},
		{"directory into root", func(t *testing.T, dir string) {
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
			symlink(t, a.Package.Dir, dir)
		}, true},
		{"directory onto root parent", func(t *testing.T, dir string) {
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
			symlink(t, filepath.Dir(a.Package.Dir), dir)
		}, true},
		{"parent into root", func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Dir(dir)); err != nil {
				t.Fatal(err)
			}
			mkdir(t, filepath.Join(a.Package.Dir, filepath.Base(dir)))
			symlink(t, a.Package.Dir, filepath.Dir(dir))
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "parent", "dir")
			mkdir(t, filepath.Dir(dir))
			mkdir(t, dir)
			raw := log(dir)
			saved := compactInputs(t, a, raw)
			const block = 4096
			if len(raw) <= 16*block || len(saved) > block {
				t.Fatalf("saved %d of %d bytes, want one %d-byte block", len(saved), len(raw), block)
			}
			tc.move(t, dir)
			if tc.miss {
				rejected(t, saved)
			} else {
				same(t, raw, saved)
			}
		})
	}
	t.Run("already linked into root", func(t *testing.T) {
		dir := t.TempDir()
		symlink(t, inside, filepath.Join(dir, "f00007"))
		raw := log(dir)
		saved := compactInputs(t, a, raw)
		if !bytes.Contains(saved, []byte("stat+ f00007\n")) {
			t.Fatalf("link record omitted: %q", saved[:min(len(saved), 200)])
		}
		same(t, raw, saved)
	})
}

func setTestInputDirScan(t *testing.T, batch, limit int) {
	t.Helper()
	previousBatch, previousLimit := testInputDirScanBatch, testInputDirScanLimit
	t.Cleanup(func() { testInputDirScanBatch, testInputDirScanLimit = previousBatch, previousLimit })
	testInputDirScanBatch, testInputDirScanLimit = batch, limit
}

type testInputCancelContext struct {
	context.Context
	checks int
}

func (c *testInputCancelContext) Err() error {
	if c.checks <= 0 {
		return context.Canceled
	}
	c.checks--
	return nil
}

func TestCompactOmittedDirectoryScanLimit(t *testing.T) {
	setTestInputDirScan(t, 8, 24)
	a := compactAction(t.TempDir())
	for _, tc := range []struct {
		name  string
		files int
		miss  bool
	}{
		{"within limit", testInputDirScanLimit, false},
		{"over limit", testInputDirScanLimit + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "dir")
			if err := os.Mkdir(dir, 0777); err != nil {
				t.Fatal(err)
			}
			for i := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%05d", i)), nil, 0666); err != nil {
					t.Fatal(err)
				}
			}
			raw := bytes.Clone(testlogMagic)
			for i := range testInputOmitMin {
				raw = fmt.Appendf(raw, "stat %s\n", filepath.Join(dir, fmt.Sprintf("f%05d", i)))
			}
			saved := compactInputs(t, a, raw)
			if got, want := bytes.Contains(saved, []byte("skip "+dir+"\n")), !tc.miss; got != want {
				t.Fatalf("skip record present %v, want %v; log:\n%s", got, want, saved)
			}
			_, err := computeTestInputsID(t.Context(), a, fmt.Appendf(nil, "%sskip %s\n", testlogMagic, dir), nil)
			if (err == errTestInputsMoved) != tc.miss {
				t.Fatalf("replay of skip record: %v", err)
			}
		})
	}
}

func TestCompactOmittedDirectoryScanCanceled(t *testing.T) {
	setTestInputDirScan(t, 4, 1024)
	a := compactAction(t.TempDir())
	dir := filepath.Join(t.TempDir(), "dir")
	if err := os.Mkdir(dir, 0777); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Clone(testlogMagic)
	for i := range testInputOmitMin {
		name := filepath.Join(dir, fmt.Sprintf("f%05d", i))
		if err := os.WriteFile(name, nil, 0666); err != nil {
			t.Fatal(err)
		}
		raw = fmt.Appendf(raw, "stat %s\n", name)
	}
	for batches := range testInputOmitMin / testInputDirScanBatch {
		ctx := &testInputCancelContext{Context: t.Context(), checks: batches}
		if skipped, err := testInputDirSkipped(ctx, dir, a.Package.Dir); skipped || err != context.Canceled {
			t.Fatalf("canceled after %d batches: skipped %v, %v", batches, skipped, err)
		}
	}
	saved := bytes.NewBuffer(bytes.Clone(raw))
	ctx := &testInputCancelContext{Context: t.Context(), checks: 1}
	if err := omitSkippedTestInputs(ctx, a.Package.Dir, a.Package.Dir, saved); err != context.Canceled {
		t.Fatalf("canceled save: %v", err)
	}
	if !bytes.Equal(saved.Bytes(), raw) {
		t.Fatalf("canceled save rewrote log:\n%s", saved.Bytes())
	}
}

func TestCompactInputErrors(t *testing.T) {
	a := compactAction(t.TempDir())
	file := filepath.Join(a.Package.Dir, "recent")
	if err := os.WriteFile(file, nil, 0666); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, future, future); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		log  string
		want error
	}{
		{"open recent\nunknown x\n", errFileTooNew},
		{"unknown x\nopen recent\n", errBadTestInputs},
		{"stat+ orphan\n", errBadTestInputs},
		{"stat sub/a\nchdir " + a.Package.Dir + "\nopen+ b\n", errBadTestInputs},
	} {
		for _, save := range []*bytes.Buffer{nil, new(bytes.Buffer)} {
			if id, err := computeTestInputsID(t.Context(), a, []byte(string(testlogMagic)+tc.log), save); err != tc.want || id != (cache.ActionID{}) {
				t.Errorf("%q: ID %x, error %v; want zero ID, %v", tc.log, id, err, tc.want)
			}
		}
	}
}

func BenchmarkComputeTestInputsID(b *testing.B) {
	a := compactAction(b.TempDir())
	outside := b.TempDir()
	raw := bytes.Clone(testlogMagic)
	for i := range 2000 {
		raw = fmt.Appendf(raw, "stat %s\n", filepath.Join(outside, fmt.Sprintf("f%05d.txt", i)))
	}
	saved := compactInputs(b, a, raw)
	for _, tc := range []struct {
		name string
		log  []byte
	}{
		{"distinct-raw", raw},
		{"distinct-compact", saved},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := computeTestInputsID(b.Context(), a, tc.log, nil); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(tc.log)), "bytes/log")
		})
	}
	b.Run("save", func(b *testing.B) {
		var buf bytes.Buffer
		b.ReportAllocs()
		for b.Loop() {
			buf.Reset()
			if _, err := computeTestInputsID(b.Context(), a, raw, &buf); err != nil {
				b.Fatal(err)
			}
		}
	})
}
