// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"internal/logosfile"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/search"
)

var vetSyntax sync.Map

func vetFactsUnaffected(preal *Package) func(importer *Package) bool {
	if cfg.CmdName != "vet" && cfg.CmdName != "fix" || search.IsStandardImportPath(preal.ImportPath) {
		return nil
	}
	additions := sync.OnceValues(func() (map[string]bool, bool) {
		return vetTestAdditions(preal)
	})
	return func(importer *Package) bool {
		names, ok := additions()
		return ok && !vetMayReference(importer, preal, names)
	}
}

func vetTestAdditions(preal *Package) (map[string]bool, bool) {
	tests, testsParsed := parseVetFiles(preal.Dir, preal.TestGoFiles)
	files, filesParsed := vetFiles(preal)
	if !testsParsed || !filesParsed ||
		slices.ContainsFunc(files, containing(isVariadicInterface)) ||
		slices.ContainsFunc(tests, containing(isVariadicLiteral)) {
		return nil, false
	}
	decls := vetDecls{names: map[string]bool{}, types: map[string]bool{}}
	for _, file := range tests {
		for _, decl := range file.Decls {
			decls.add(decl)
		}
	}
	for _, recv := range decls.receivers {
		if len(recv.List) != 1 || !decls.types[receiverTypeName(recv.List[0].Type)] {
			return nil, false
		}
	}
	for name := range decls.names {
		if doc.IsPredeclared(name) {
			return nil, false
		}
	}
	if slices.ContainsFunc(files, containing(referencing(".", decls.names))) {
		return nil, false
	}
	return decls.names, true
}

type vetDecls struct {
	names     map[string]bool
	types     map[string]bool
	receivers []*ast.FieldList
}

func (d *vetDecls) add(decl ast.Decl) {
	switch decl := decl.(type) {
	case *ast.FuncDecl:
		d.addFunc(decl)
	case *ast.GenDecl:
		for _, spec := range decl.Specs {
			d.addSpec(spec)
		}
	}
}

func (d *vetDecls) addFunc(decl *ast.FuncDecl) {
	switch {
	case decl.Recv != nil:
		d.receivers = append(d.receivers, decl.Recv)
	case decl.Name.Name != "init":
		d.addName(decl.Name)
	}
}

func (d *vetDecls) addSpec(spec ast.Spec) {
	switch spec := spec.(type) {
	case *ast.TypeSpec:
		d.addName(spec.Name)
		if !spec.Assign.IsValid() {
			d.types[spec.Name.Name] = true
		}
	case *ast.ValueSpec:
		for _, name := range spec.Names {
			d.addName(name)
		}
	}
}

func (d *vetDecls) addName(name *ast.Ident) {
	if name.Name != "_" {
		d.names[name.Name] = true
	}
}

func vetMayReference(importer, preal *Package, names map[string]bool) bool {
	paths := map[string]bool{}
	for i, raw := range importer.Internal.RawImports {
		if importer.Imports[i] == preal.ImportPath {
			paths[raw] = true
		}
	}
	files, parsed := vetFiles(importer)
	if !parsed || len(paths) == 0 {
		return true
	}
	return slices.ContainsFunc(files, func(file *ast.File) bool {
		return slices.ContainsFunc(file.Imports, func(spec *ast.ImportSpec) bool {
			path, err := strconv.Unquote(spec.Path.Value)
			return err == nil && paths[path] &&
				containing(referencing(importName(spec, preal), names))(file)
		})
	})
}

func importName(spec *ast.ImportSpec, p *Package) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	return p.Name
}

func referencing(local string, names map[string]bool) func(ast.Node) bool {
	return func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			x, ok := n.X.(*ast.Ident)
			return ok && x.Name == local && names[n.Sel.Name]
		case *ast.Ident:
			return local == "." && names[n.Name]
		}
		return false
	}
}

func containing(match func(ast.Node) bool) func(*ast.File) bool {
	return func(file *ast.File) bool {
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			found = found || match(n)
			return !found
		})
		return found
	}
}

func isVariadicInterface(n ast.Node) bool {
	t, ok := n.(*ast.InterfaceType)
	return ok && slices.ContainsFunc(t.Methods.List, func(method *ast.Field) bool {
		sig, ok := method.Type.(*ast.FuncType)
		return ok && isVariadicSignature(sig)
	})
}

func isVariadicLiteral(n ast.Node) bool {
	lit, ok := n.(*ast.FuncLit)
	return ok && isVariadicSignature(lit.Type)
}

func isVariadicSignature(sig *ast.FuncType) bool {
	params := sig.Params.List
	if len(params) == 0 {
		return false
	}
	_, ok := params[len(params)-1].Type.(*ast.Ellipsis)
	return ok
}

func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.ParenExpr:
		return receiverTypeName(t.X)
	case *ast.IndexExpr:
		return receiverTypeName(t.X)
	case *ast.IndexListExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

func vetFiles(p *Package) ([]*ast.File, bool) {
	parse, _ := vetSyntax.LoadOrStore(p, sync.OnceValues(func() ([]*ast.File, bool) {
		return parseVetFiles(p.Dir, slices.Concat(p.GoFiles, p.CgoFiles))
	}))
	return parse.(func() ([]*ast.File, bool))()
}

func parseVetFiles(dir string, names []string) ([]*ast.File, bool) {
	fset := token.NewFileSet()
	files := make([]*ast.File, 0, len(names))
	for _, name := range names {
		file, ok := parseVetFile(fset, dir, name)
		if !ok {
			return nil, false
		}
		files = append(files, file)
	}
	return files, true
}

func parseVetFile(fset *token.FileSet, dir, name string) (*ast.File, bool) {
	if logosfile.Is(name) {
		return nil, false
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, name)
	}
	src, err := fsys.Open(name)
	if err != nil {
		return nil, false
	}
	defer src.Close()
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	return file, err == nil
}
