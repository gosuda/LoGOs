// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cmd/compile/internal/importer"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func ejectParse(t *testing.T, base *syntax.PosBase, src []byte, mode syntax.Mode) *syntax.File {
	t.Helper()
	var errs []error
	file, _ := syntax.Parse(base, bytes.NewReader(src), func(err error) {
		errs = append(errs, err)
	}, nil, mode)
	for _, err := range errs {
		t.Errorf("parse %s: %v", base.Filename(), err)
	}
	if len(errs) > 0 {
		t.FailNow()
	}
	if file == nil {
		t.Fatalf("parse %s: nil file without errors", base.Filename())
	}
	return file
}

func ejectCheck(t *testing.T, file *syntax.File) (*types2.Package, *types2.Info) {
	t.Helper()
	info := &types2.Info{
		Types:      make(map[syntax.Expr]types2.TypeAndValue),
		Instances:  make(map[*syntax.Name]types2.Instance),
		Defs:       make(map[*syntax.Name]types2.Object),
		Uses:       make(map[*syntax.Name]types2.Object),
		Implicits:  make(map[syntax.Node]types2.Object),
		Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
		Scopes:     make(map[syntax.Node]*types2.Scope),
	}
	var errs []error
	conf := &types2.Config{
		Importer: &ejectImporter{pkgs: make(map[string]*types2.Package)},
		Error: func(err error) {
			if types2.LogosWarnOnly(err) {
				return
			}
			errs = append(errs, err)
		},
		Logos:       true,
		LogosUnions: true,
	}
	pkg, _ := conf.Check("main", []*syntax.File{file}, info)
	for _, err := range errs {
		t.Errorf("check: %v", err)
	}
	if len(errs) > 0 {
		t.FailNow()
	}
	return pkg, info
}

func ejectLower(t *testing.T, pkg *types2.Package, info *types2.Info, file *syntax.File, src []byte) []Edit {
	t.Helper()
	_, edits := Lower(pkg, info, []*syntax.File{file}, map[*syntax.File][]byte{file: src})
	return edits[file]
}

type ejectImporter struct {
	pkgs map[string]*types2.Package
}

func (m *ejectImporter) Import(path string) (*types2.Package, error) {
	return m.ImportFrom(path, "", 0)
}

func (m *ejectImporter) ImportFrom(path, srcDir string, mode types2.ImportMode) (*types2.Package, error) {
	return importer.Import(m.pkgs, path, srcDir, nil)
}

func TestEjectUnionComment(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"single", "A | B", "// loGo/s union: A | B"},
		{"multiple", "A | B; B | C", "// loGo/s union: A | B; B | C"},
		{"nested", "interface { A | B }\nB | C", "// loGo/s union: A | B; B | C"},
		{"multiline", "A |\n\tB\nB | C", "// loGo/s union: A |\n// \tB; B | C"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(`package main
type A int
type B int
type C int
func (A) M() {}
func (B) M() {}
func (C) M() {}
type U interface {
` + tc.fields + `
M()
}
func use(u U) { u.M() }
`)
			base := syntax.NewFileBase("union.lgo")
			file := ejectParse(t, base, src, syntax.LogosMode)
			_, info := ejectCheck(t, file)
			edits := unionEjectEdits(info, classifyUnions(info, []*syntax.File{file}), map[*syntax.File][]byte{file: src})
			got, err := ApplyEdits(src, base, edits[file])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(got, []byte("\n"+tc.want+"\n")) {
				t.Fatalf("want %q in:\n%s", tc.want, got)
			}
			ejectParse(t, syntax.NewFileBase("union.go"), got, 0)
		})
	}
}

func TestUnionImportEditErrors(t *testing.T) {
	data := []byte("package p\nimport \"unsafe\"\nvar _ = unsafe.Sizeof(0)\n")
	base := syntax.NewFileBase("union.go")
	file := ejectParse(t, base, data, 0)
	_, info := ejectCheck(t, file)
	start := syntax.MakePos(base, 3, 9)
	end := syntax.MakePos(base, 3, 25)
	erase := Edit{Start: start, End: end}
	reference := Edit{Start: start, End: end, Text: "unsafe.Sizeof(1)"}
	for _, tc := range []struct {
		name    string
		erase   Edit
		lowered []Edit
		want    string
	}{
		{"missing start", Edit{End: end}, nil, "union.go:3:25"},
		{"missing end", Edit{Start: start}, nil, "union.go:3:9"},
		{"overlap", erase, []Edit{reference, {Start: syntax.MakePos(base, 3, 10), End: end, Text: "0"}}, "overlapping edits"},
		{"syntax", erase, []Edit{{Start: start, End: end, Text: "unsafe."}}, "parsing lowered union import source"},
		{"unpositioned", Edit{}, nil, ""},
		{"generated reference", erase, []Edit{reference}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := unionImportEdits(info, map[*syntax.File][]byte{file: data}, map[*syntax.File][]Edit{file: tc.lowered}, map[*syntax.File][]Edit{file: {tc.erase}})
			if len(got) != 0 {
				t.Fatalf("unexpected blank imports: %v", got)
			}
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "union.go:") {
				t.Fatalf("got %v, want positioned error containing %q", err, tc.want)
			}
		})
	}
}

func TestEjectDeferTryJoinBehavior(t *testing.T) {
	testEjectRun(t, "defer_try")
}

func TestEjectNarrowContinuation(t *testing.T) {
	testEjectRun(t, "narrow_continuation")
}

func testEjectRun(t *testing.T, fixture string) {
	t.Helper()
	testenv.MustHaveGoBuild(t)
	ejectTarget(t)
	dir := filepath.Join(testenv.GOROOT(t), "test", "logos", "run")
	name := fixture + ".lgo"
	src, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	base := syntax.NewFileBase(filepath.Join(dir, name))
	file := ejectParse(t, base, src, syntax.LogosMode|syntax.CheckBranches)
	pkg, info := ejectCheck(t, file)
	edits := ejectLower(t, pkg, info, file, src)
	ejected, err := ApplyEdits(src, base, edits)
	if err != nil {
		t.Fatalf("ApplyEdits %s: %v", name, err)
	}
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module ejectjoin\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "main.go"), ejected, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(testenv.GoToolPath(t), "run", ".")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ejected run: %v\n%s", err, out)
	}
	want, err := os.ReadFile(filepath.Join(dir, fixture+".out"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out); got != string(want) {
		t.Fatalf("ejected verdicts differ:\ngot:\n%swant:\n%s", got, want)
	}
}
