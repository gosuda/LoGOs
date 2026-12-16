// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/editmap"
)

type ctInitKey struct {
	name        string
	blankOffset int
}

type ctInitWriter struct {
	file    *token.File
	bound   string
	origins editmap.Map
	deps    map[ctInitKey][]*types2.Var
	inserts []splice
	decls   strings.Builder
}

func ejectCtInitEdges(info *types2.Info, files []*syntax.File, src map[*syntax.File][]byte, edits map[*syntax.File][]Edit) error {
	byFile := make(map[*syntax.PosBase][]*types2.Var)
	for v := range info.LogosCtInitWitnesses {
		base := v.Pos().FileBase()
		byFile[base] = append(byFile[base], v)
	}
	for _, file := range files {
		base := file.Pos().FileBase()
		vars := byFile[base]
		if len(vars) == 0 {
			continue
		}
		data := src[file]
		starts := editmap.LineStarts(data)
		w := ctInitWriter{deps: make(map[ctInitKey][]*types2.Var, len(vars))}
		for _, name := range []string{"len", "cap"} {
			if vars[0].Pkg().Scope().Lookup(name) == nil && (info.Scopes[file] == nil || info.Scopes[file].Lookup(name) == nil) {
				w.bound = name
				break
			}
		}
		for _, v := range vars {
			key := ctInitKey{name: v.Name()}
			if key.name == "_" {
				key.blankOffset = offAt(starts, v.Pos())
			}
			w.deps[key] = info.LogosCtInitWitnesses[v]
		}
		splices := make([]splice, len(edits[file]))
		for i, e := range edits[file] {
			s, err := resolve(data, starts, base, e)
			if err != nil {
				return err
			}
			splices[i] = s
		}
		out, err := applySplices(data, splices)
		if err != nil {
			return err
		}
		w.origins = editmap.Map{SrcLen: len(data), OutLen: len(out), Segments: segmentsOf(splices, len(out))}
		if err := w.collect(base.Filename(), out); err != nil {
			return err
		}
		edits[file] = editsOf(data, base, w.compose(splices))
	}
	return nil
}

func (w *ctInitWriter) collect(filename string, out []byte) error {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, filename, out, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	w.file = files.File(file.Pos())
	if w.bound == "" {
		for _, imp := range file.Imports {
			if imp.Path.Value != "\"unsafe\"" && imp.Path.Value != "`unsafe`" {
				continue
			}
			switch {
			case imp.Name == nil:
				w.bound = "unsafe.Sizeof"
			case imp.Name.Name == ".":
				w.bound = "Sizeof"
			case imp.Name.Name != "_":
				w.bound = imp.Name.Name + ".Sizeof"
			}
			if w.bound != "" {
				break
			}
		}
	}
	for _, d := range file.Decls {
		if len(w.deps) == 0 {
			break
		}
		decl, ok := d.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR {
			continue
		}
		for _, spec := range decl.Specs {
			if err := w.bind(spec.(*ast.ValueSpec)); err != nil {
				return err
			}
		}
	}
	if len(w.deps) != 0 {
		return fmt.Errorf("unmapped initializer in %s", filename)
	}
	if w.bound == "_logos_init_unsafe.Sizeof" {
		off := w.file.Offset(file.Name.End())
		w.inserts = append([]splice{{start: off, end: off, text: "; import _logos_init_unsafe \"unsafe\""}}, w.inserts...)
	}
	if w.decls.Len() != 0 {
		w.insert(w.file.Size(), w.decls.String())
	}
	return nil
}

func (w *ctInitWriter) bind(spec *ast.ValueSpec) error {
	var shared []*types2.Var
	for i, name := range spec.Names {
		key := ctInitKey{name: name.Name}
		if key.name == "_" {
			off, generated := w.origins.OriginalOffset(w.file.Offset(name.Pos()), editmap.Leading)
			if generated {
				continue
			}
			key.blankOffset = off
		}
		deps := w.deps[key]
		if len(deps) == 0 {
			continue
		}
		delete(w.deps, key)
		if len(spec.Values) <= 1 {
			shared = append(shared, deps...)
			continue
		}
		if err := w.initializer(spec, i, deps); err != nil {
			return err
		}
	}
	if len(shared) != 0 {
		if len(spec.Names) > 1 {
			shared = uniqueInitDeps(shared)
		}
		if len(spec.Values) == 0 {
			return w.zeroType(spec, shared)
		}
		return w.initializer(spec, 0, shared)
	}
	return nil
}

func (w *ctInitWriter) zeroType(spec *ast.ValueSpec, deps []*types2.Var) error {
	var length ast.Expr
	ast.Inspect(spec.Type, func(n ast.Node) bool {
		if a, ok := n.(*ast.ArrayType); ok && length == nil {
			length = a.Len
		}
		return length == nil
	})
	if length == nil {
		return fmt.Errorf("no array length for initializer dependencies at %s", w.file.Position(spec.Pos()))
	}
	if w.bound == "" {
		w.bound = "_logos_init_unsafe.Sizeof"
	}
	var zeroShift strings.Builder
	fmt.Fprintf(&zeroShift, ") << (0 * %s([...]interface{}{", w.bound)
	for _, dep := range deps {
		fmt.Fprintf(&zeroShift, "&%s,", dep.Name())
	}
	zeroShift.WriteString("}))")
	w.insert(w.file.Offset(length.Pos()), "(")
	w.insert(w.file.Offset(length.End()), zeroShift.String())
	return nil
}

func uniqueInitDeps(vars []*types2.Var) []*types2.Var {
	seen := make(map[*types2.Var]bool, len(vars))
	out := vars[:0]
	for _, v := range vars {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (w *ctInitWriter) initializer(spec *ast.ValueSpec, index int, deps []*types2.Var) error {
	var typ strings.Builder
	if spec.Type != nil {
		if err := printer.Fprint(&typ, token.NewFileSet(), spec.Type); err != nil {
			return err
		}
	}
	arity := len(spec.Names) - len(spec.Values) + 1
	expr := spec.Values[index]
	argument := initArgument(expr, arity)
	if argument != expr {
		arity = 1
		typ.Reset()
	}
	w.wrap(argument, spec.Names[index], arity, typ.String(), deps)
	return nil
}

func initArgument(expr ast.Expr, arity int) ast.Expr {
	if arity == 2 {
		switch x := ast.Unparen(expr).(type) {
		case *ast.IndexExpr:
			return x.X
		case *ast.TypeAssertExpr:
			return x.X
		case *ast.UnaryExpr:
			return x.X
		}
	}
	return expr
}

func (w *ctInitWriter) wrap(expr ast.Expr, id *ast.Ident, arity int, typ string, deps []*types2.Var) {
	start := w.file.Offset(expr.Pos())
	name := "_logos_init_var_" + id.Name
	if id.Name == "_" {
		name = fmt.Sprintf("_logos_init_blank_%x_%d", filepath.Base(w.file.Name()), start)
	}
	prefix := name
	if typ != "" {
		prefix += "[" + strings.Repeat(typ+",", arity) + "]"
	}
	w.insert(start, prefix+"(")
	w.insert(w.file.Offset(expr.End()), ")")
	types := make([]string, arity)
	params := make([]string, arity)
	args := make([]string, arity)
	for i := range arity {
		types[i] = fmt.Sprintf("_logos_T%d", i)
		args[i] = fmt.Sprintf("_logos_v%d", i)
		params[i] = args[i] + " " + types[i]
	}
	results := strings.Join(types, ", ")
	fmt.Fprintf(&w.decls, "\nfunc %s[%s interface{}](%s) (%s) {\n", name, results, strings.Join(params, ", "), results)
	for _, v := range deps {
		fmt.Fprintf(&w.decls, "_ = &%s; ", v.Name())
	}
	fmt.Fprintf(&w.decls, "return %s\n}\n", strings.Join(args, ", "))
}

func (w *ctInitWriter) insert(off int, text string) {
	w.inserts = append(w.inserts, splice{start: off, end: off, text: text})
}

func (w *ctInitWriter) compose(original []splice) []splice {
	out := make([]splice, 0, len(original)+len(w.inserts))
	shift := 0
	for _, s := range original {
		start := s.start + shift
		end := start + len(s.text)
		for len(w.inserts) != 0 && w.inserts[0].start <= start {
			add := w.inserts[0]
			add.start -= shift
			add.end = add.start
			out = append(out, add)
			w.inserts = w.inserts[1:]
		}
		added := 0
		for len(w.inserts) != 0 && w.inserts[0].start < end {
			add := w.inserts[0]
			k := add.start - start + added
			s.text = s.text[:k] + add.text + s.text[k:]
			s.chunks = insertChunks(s.chunks, nil, k, len(add.text))
			added += len(add.text)
			w.inserts = w.inserts[1:]
		}
		out = append(out, s)
		shift = end - s.end
	}
	for _, add := range w.inserts {
		add.start -= shift
		add.end = add.start
		out = append(out, add)
	}
	return out
}
