// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"internal/testenv"
	"os"
	"testing"
)

type sourceImporter struct {
	types.Importer
	bound *types.Package
}

func (s sourceImporter) Import(path string) (*types.Package, error) {
	if path == s.bound.Path() {
		return s.bound, nil
	}
	return s.Importer.Import(path)
}

func readArchiveMember(archivePath, want string) ([]byte, bool, error) {
	data, err := os.ReadFile(archivePath)
	if err != nil {
		return nil, false, err
	}
	return extractArchiveMember(data, want)
}

func checkSource(t *testing.T, imports types.Importer, src string) *types.Package {
	t.Helper()
	testenv.MustHaveGoBuild(t)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: imports}
	pkg, err := conf.Check("example.com/p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}
