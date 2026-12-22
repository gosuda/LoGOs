// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"errors"
	"internal/testenv"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
)

func TestUpdateBuildIDStdoutCache(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	if runtime.Compiler != "gc" {
		t.Skip("requires gc compiler diagnostics")
	}
	if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") != "1" {
		t.Setenv("GODEBUG", os.Getenv("GODEBUG")+",gocacheverify=0")
		runCacheReasonChild(t, "^TestUpdateBuildIDStdoutCache$")
		return
	}

	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()
	b.NeedExport = true
	dir := t.TempDir()
	source := filepath.Join(dir, "f.go")
	target := filepath.Join(dir, "p.a")
	if err := os.WriteFile(source, []byte("package p\nfunc f(x int) int { return x }\n"), 0o666); err != nil {
		t.Fatal(err)
	}

	var replay bytes.Buffer
	newAction := func() *Action {
		a := &Action{Mode: "build", Package: &load.Package{}}
		a.sh = NewShell(b.WorkDir, &load.TextPrinter{Writer: &replay}).WithAction(a)
		return a
	}
	id := cache.ActionID{1}
	stdout := cache.Subkey(id, "stdout")
	for i, diagnostics := range []bool{false, true, false, true} {
		a := newAction()
		cfg.BuildA = true
		if b.useCache(a, id, "", true) {
			t.Fatal("forced build reused the archive")
		}
		cfg.BuildA = false
		args := []string{"tool", "compile", "-p", "p", "-pack", "-o", target, "-buildid", a.buildID}
		if diagnostics {
			args = append(args, "-m")
		}
		out, err := testenv.Command(t, testenv.GoToolPath(t), append(args, source)...).CombinedOutput()
		if err != nil {
			t.Fatalf("compile %d: %v\n%s", i, err, out)
		}
		if diagnostics && !bytes.Contains(out, []byte("can inline f")) || !diagnostics && len(out) != 0 {
			t.Fatalf("compile %d (diagnostics=%t): unexpected output %q", i, diagnostics, out)
		}
		a.output = append(a.output, out...)
		if err := b.updateBuildID(a, target); err != nil {
			t.Fatal(err)
		}
		if !diagnostics {
			if _, err := cache.Default().Get(stdout); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("compile %d: stdout index error = %v, want missing index", i, err)
			}
		}

		replay.Reset()
		hit := newAction()
		if !b.useCache(hit, id, "", true) || hit.buildID != a.buildID {
			t.Fatalf("compile %d: expected cached archive %q, got %q", i, a.buildID, hit.buildID)
		}
		if !bytes.Equal(replay.Bytes(), out) {
			t.Fatalf("compile %d: cache replay = %q, compiler output = %q", i, replay.Bytes(), out)
		}
	}
}
