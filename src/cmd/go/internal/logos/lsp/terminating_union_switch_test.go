// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"go/parser"
	"go/token"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A closed-union type switch whose every arm terminates is terminating in
// Logos, so a function may end with it. Lowered Go has no notion of union
// exhaustiveness, so unless the compiler adds a default clause that panics
// the lowered text does not compile (a missing return). This test lowers
// such a switch and requires the lowered overlay to carry that clause;
// the last arm shares its line with the closing brace, so the overlay
// must still start the generated default on a statement boundary and
// parse as Go.
func TestLoweredTerminatingUnionSwitchHasDefaultPanic(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOPATH", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := `package dialect

type SQLite struct{}
type Postgres struct{}
type MySQL struct{}
type MSSQL struct{}

type Dialect interface {
	SQLite | Postgres | MySQL | MSSQL
}

func Name(d Dialect) string {
	switch d.(type) {
	case SQLite:
		return "sqlite"
	case Postgres:
		return "pg"
	case MySQL:
		return "mysql"
	case MSSQL:
		return "mssql"
	case nil:
		panic("nil dialect") }
}
`
	for name, content := range map[string]string{
		"go.work":                  "go 1.27\n\nuse (\n\t./lmod\n)\n",
		"lmod/go.mod":              "module example.com/lmod\n\ngo 1.27\n",
		"lmod/dialect/dialect.lgo": src,
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	tc := newToolchain(testenv.GoToolPath(t))
	aDir := filepath.Join(root, "lmod", "dialect")
	low, err := tc.Lower(t.Context(), aDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(low.Missing) != 0 || len(low.Files) != 1 {
		t.Fatalf("lowering = %+v, want the one dialect file", low)
	}
	out := string(low.Files[0].Out)
	if !strings.Contains(out, "default:") || !strings.Contains(out, "matched no union member") {
		t.Fatalf("lowered overlay lacks the default panic arm the terminating switch needs:\n%s", out)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "dialect.go", low.Files[0].Out, 0); err != nil {
		t.Fatalf("lowered overlay does not parse as Go: %v\n%s", err, out)
	}
}
