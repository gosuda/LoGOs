// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cmd/go/internal/cfg"
	"cmd/go/internal/modinfo"
	"cmd/go/internal/modload"
	"internal/testenv"
)

func TestLogosTestRoots(t *testing.T) {
	if os.Getenv("GO_LOGOS_TESTROOTS_CHILD") != "1" {
		root := t.TempDir()
		files := map[string]string{
			"go.mod":       "module example.com/m\n\ngo 1.27\n",
			"logos.toml":   "[capabilities]\ntransitive_unsafe = \"deny\"\n",
			"other/go.mod": "module example.com/other\n\ngo 1.27\n",
		}
		for name, source := range files {
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(source), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.run=^TestLogosTestRoots$", "-test.v")
		cmd.Dir = root
		cmd.Env = append(cmd.Environ(),
			"GO_LOGOS_TESTROOTS_CHILD=1", "GO111MODULE=on", "GOWORK=off",
			"GOENV=off", "GOFLAGS=", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("testroots subprocess: %v\n%s", err, out)
		}
		return
	}

	cfg.Logos = true
	ld := modload.NewLoader()
	modload.LoadModFile(ld, t.Context())
	if !ld.MainModules.Contains("example.com/m") {
		t.Fatal("test module was not loaded")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	canon := func(path string) string {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return filepath.Clean(path)
	}
	wantRoot := canon(root)
	mainMod := &modinfo.ModulePublic{Path: "example.com/m", Main: true, Dir: root}

	dep := &Package{PackagePublic: PackagePublic{
		ImportPath: "example.com/dep",
		Dir:        filepath.Join(root, "dep"),
		Imports:    []string{"unsafe"},
	}}

	p := &Package{PackagePublic: PackagePublic{
		ImportPath:   "example.com/m/a",
		Dir:          filepath.Join(root, "a"),
		Module:       mainMod,
		XTestGoFiles: []string{"a_test.go"},
		XTestImports: []string{"example.com/dep"},
	}}
	pxtest := &Package{
		PackagePublic: PackagePublic{
			ImportPath: "example.com/m/a_test",
			Dir:        filepath.Join(root, "a"),
			ForTest:    "example.com/m/a",
			Imports:    []string{"example.com/dep"},
		},
		Internal: PackageInternal{Imports: []*Package{dep}},
	}
	checkLogosTestCapabilities(ld, p, p, pxtest, nil)
	if p.Error != nil {
		t.Errorf("xtest-only unsafe dep: p.Error = %v, want nil", p.Error)
	}
	if pxtest.Error == nil || !strings.Contains(pxtest.Error.Error(), "unauthorized_unsafe") || !strings.Contains(pxtest.Error.Error(), "example.com/m/a") {
		t.Errorf("xtest-only unsafe dep: pxtest.Error = %v, want unauthorized_unsafe denial headed by example.com/m/a", pxtest.Error)
	}

	pOrdinary := &Package{
		PackagePublic: PackagePublic{
			ImportPath:   "example.com/m/a",
			Dir:          filepath.Join(root, "a"),
			Module:       mainMod,
			Imports:      []string{"example.com/dep"},
			XTestGoFiles: []string{"a_test.go"},
			XTestImports: []string{"example.com/dep"},
		},
		Internal: PackageInternal{Imports: []*Package{dep}},
	}
	pxtest.Error = nil
	checkLogosTestCapabilities(ld, pOrdinary, pOrdinary, pxtest, nil)
	if pOrdinary.Error != nil {
		t.Errorf("ordinary-import unsafe dep: p.Error = %v, want nil (already reported at load)", pOrdinary.Error)
	}
	if pxtest.Error != nil {
		t.Errorf("ordinary-import unsafe dep: pxtest.Error = %v, want nil", pxtest.Error)
	}

	allowRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(allowRoot, "logos.toml"), []byte("[capabilities]\ntransitive_unsafe = \"allow\"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	allowMod := &modinfo.ModulePublic{Path: "example.com/allow", Main: true, Dir: allowRoot}
	pAllow := &Package{PackagePublic: PackagePublic{
		ImportPath:   "example.com/allow/a",
		Dir:          filepath.Join(allowRoot, "a"),
		Module:       allowMod,
		XTestGoFiles: []string{"a_test.go"},
		XTestImports: []string{"example.com/dep"},
	}}
	checkLogosTestCapabilities(ld, pAllow, pAllow, pxtest, nil)
	if pAllow.Error != nil {
		t.Errorf("allow policy: p.Error = %v, want nil", pAllow.Error)
	}

	namedDir := filepath.Join(root, "a")
	xtestNamed := &Package{PackagePublic: PackagePublic{
		ImportPath: "command-line-arguments_test",
		Dir:        namedDir,
		ForTest:    "command-line-arguments",
	}}
	if got := logosLinkPolicyRoot(ld, xtestNamed); canon(got) != wantRoot {
		t.Errorf("xtest named root = %q, want %q", got, wantRoot)
	}

	otherCopy := &Package{PackagePublic: PackagePublic{
		ImportPath: "example.com/dep",
		Dir:        filepath.Join(root, "other"),
		ForTest:    "command-line-arguments",
	}}
	pmain := &Package{
		PackagePublic: PackagePublic{ImportPath: "command-line-arguments.test"},
		Internal: PackageInternal{
			TestmainGo: &[]byte{},
			Imports:    []*Package{otherCopy, xtestNamed},
		},
	}
	if got := logosLinkPolicyRoot(ld, pmain); canon(got) != wantRoot {
		t.Errorf("pmain xtest-only root = %q, want %q", got, wantRoot)
	}

	internalNamed := &Package{
		PackagePublic: PackagePublic{
			ImportPath: "command-line-arguments",
			Dir:        namedDir,
			ForTest:    "command-line-arguments",
		},
		Internal: PackageInternal{CmdlineFiles: true},
	}
	pmainInternal := &Package{
		PackagePublic: PackagePublic{ImportPath: "command-line-arguments.test"},
		Internal: PackageInternal{
			TestmainGo: &[]byte{},
			Imports:    []*Package{internalNamed},
		},
	}
	if got := logosLinkPolicyRoot(ld, pmainInternal); canon(got) != wantRoot {
		t.Errorf("pmain internal-test root = %q, want %q", got, wantRoot)
	}
}
