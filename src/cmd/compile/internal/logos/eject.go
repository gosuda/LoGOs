// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/editmap"
	"cmd/internal/logosowned"
)

func Eject(dir string, files []*syntax.File, src map[*syntax.File][]byte, edits map[*syntax.File][]Edit) error {
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	for _, file := range files {
		data, ok := src[file]
		if !ok {
			continue
		}
		base := file.Pos().FileBase()
		lowered := edits[file]
		headerLines, headerEdits, err := ejectSourceHeader(file, data)
		if err != nil {
			return err
		}
		lowered = append(headerEdits, lowered...)
		var lineEdits []Edit
		if starts := editmap.LineStarts(data); len(starts) > 0 {
			type span struct{ s, e int }
			var covered []span
			for _, e := range lowered {
				s, err := offsetOf(starts, len(data), e.Start)
				if err != nil {
					continue
				}
				t, err := offsetOf(starts, len(data), e.End)
				if err != nil {
					continue
				}
				if t > s {
					covered = append(covered, span{s, t})
				}
			}
			slices.SortFunc(covered, func(a, b span) int { return a.s - b.s })
			baseName := filepath.Base(base.Filename())
			var blocked []span
			scanSegment(data, 0, len(data), func(t tok) bool {
				if t.auto {
					return true
				}
				if t.comment {
					if t.end-t.start >= 2 && data[t.start] == '/' && data[t.start+1] == '*' {
						blocked = append(blocked, span{s: t.start, e: t.end})
					}
					return true
				}
				if t.kind == token.STRING && t.start < t.end && data[t.start] == '`' {
					blocked = append(blocked, span{s: t.start, e: t.end})
				}
				return true
			})
			for line, off := range starts {
				no := line + 1
				if headerLines[no] {
					continue
				}
				in := false
				for _, c := range covered {
					if off >= c.s && off < c.e {
						in = true
						break
					}
					if c.s > off {
						break
					}
				}
				if in {
					continue
				}
				inBlocked := false
				for _, u := range blocked {
					if off > u.s && off < u.e {
						inBlocked = true
						break
					}
					if u.s > off {
						break
					}
				}
				if inBlocked {
					continue
				}
				{
					lineEnd := len(data)
					if line+1 < len(starts) {
						lineEnd = starts[line+1]
					}
					j := off
					for j < lineEnd && (data[j] == ' ' || data[j] == '\t' || data[j] == '\r') {
						j++
					}
					if j >= lineEnd || data[j] == '\n' {
						continue
					}
					if j+1 < lineEnd && data[j] == '/' && data[j+1] == '/' {
						continue
					}
				}
				lineEdits = append(lineEdits, Edit{
					Start: syntax.MakePos(base, uint(no), 1),
					End:   syntax.MakePos(base, uint(no), 1),
					Text:  "//line " + baseName + ":" + strconv.Itoa(no) + ":1\n",
				})
			}
			lowered = append(lineEdits, lowered...)
		}
		out, spans, segments, err := ApplyEditsSegments(data, base, lowered)
		if err != nil {
			return err
		}
		name := filepath.Join(dir, ejectedName(base.Filename()))
		if err := os.WriteFile(name, out, 0o666); err != nil {
			return err
		}
		if err := editmap.Write(name+editmap.Suffix, base.Filename(), len(data), len(out), spans, segments); err != nil {
			return err
		}
	}
	return writeOwnedConstantRequests(dir)
}

func writeOwnedConstantRequests(dir string) error {
	requests, err := OwnedConstantRequests()
	if err != nil {
		return err
	}
	data, err := logosowned.Encode(requests)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".logos-owned-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, logosowned.FileName))
}

func ejectedName(name string) string {
	base := filepath.Base(name)
	return strings.TrimSuffix(base, filepath.Ext(base)) + ".go"
}

func DualUseMessage(name string) string {
	return "union " + name + " is used as a type constraint and as a value type; Go cannot express both"
}

type UnionUse int

const (
	UnionConstraintOnly UnionUse = iota
	UnionValueOnly
	UnionDualUse
)

func KeepUnionDecl(m map[*types2.TypeName]UnionUse, obj *types2.TypeName) bool {
	u, ok := m[obj]
	return ok && u != UnionConstraintOnly
}

func HasUnionTerms(iface *types2.Interface) bool {
	return !iface.IsMethodSet()
}

func IsUnionTerm(t types2.Type) bool {
	return t != nil && !types2.IsInterface(t)
}

type unionDecl struct {
	decl  *syntax.TypeDecl
	iface *syntax.InterfaceType
	file  *syntax.File
}

type unionClass struct {
	modes map[*types2.TypeName]UnionUse
	decls map[*types2.TypeName]*unionDecl
}

func ClassifyDeclaredUnions(info *types2.Info, files []*syntax.File) map[*types2.TypeName]UnionUse {
	return classifyUnions(info, files).modes
}

func classifyUnions[Node syntax.Node](info *types2.Info, roots []Node) *unionClass {
	c := &unionClass{
		modes: make(map[*types2.TypeName]UnionUse),
		decls: make(map[*types2.TypeName]*unionDecl),
	}
	if info == nil {
		return c
	}
	unions := make(map[*types2.TypeName]bool)
	var bareEdges [][2]*types2.TypeName
	barePos := make(map[*syntax.Name]bool)
	for _, file := range roots {
		syntax.Inspect(file, func(n syntax.Node) bool {
			td, ok := n.(*syntax.TypeDecl)
			if !ok {
				return true
			}
			obj, ok := info.Defs[td.Name].(*types2.TypeName)
			if !ok || obj == nil {
				return true
			}
			iface, ok := obj.Type().Underlying().(*types2.Interface)
			if !ok || !HasUnionTerms(iface) {
				return true
			}
			it, inline := unwrapParen(td.Type).(*syntax.InterfaceType)
			if td.Alias && !inline {
				return true
			}
			unions[obj] = true
			if inline {
				source, _ := syntax.Node(file).(*syntax.File)
				c.decls[obj] = &unionDecl{decl: td, iface: it, file: source}
			} else if target := unionNameRef(info, td.Type); target != nil && target != obj {
				bareEdges = append(bareEdges, [2]*types2.TypeName{obj, target})
				if name := bareRefName(td.Type); name != nil {
					barePos[name] = true
				}
			}
			return true
		})
	}
	if len(unions) == 0 {
		return c
	}

	constraint := make(map[*types2.TypeName]bool)
	value := make(map[*types2.TypeName]bool)
	var edges [][2]*types2.TypeName
	edges = append(edges, bareEdges...)
	constraintPos := make(map[*syntax.Name]bool)
	embedPos := make(map[*syntax.Name]bool)
	note := func(obj *types2.TypeName, dst map[*types2.TypeName]bool) {
		if obj != nil {
			dst[obj] = true
		}
	}
	noteAll := func(n *syntax.Name, pos map[*syntax.Name]bool, dst map[*types2.TypeName]bool) {
		if n == nil {
			return
		}
		pos[n] = true
		note(resolveUnionRef(info.Uses[n]), dst)
	}
	for _, file := range roots {
		syntax.Inspect(file, func(n syntax.Node) bool {
			var list []*syntax.Field
			switch n := n.(type) {
			case *syntax.TypeDecl:
				list = n.TParamList
			case *syntax.FuncDecl:
				list = n.TParamList
			default:
				return true
			}
			for _, f := range list {
				if f == nil || f.Type == nil {
					continue
				}
				syntax.Inspect(f.Type, func(m syntax.Node) bool {
					if _, ok := m.(*syntax.FuncType); ok {
						return false
					}
					if name, ok := m.(*syntax.Name); ok {
						noteAll(name, constraintPos, constraint)
					}
					return true
				})
			}
			return true
		})
	}
	var walkEmbeddedNames func(e syntax.Expr, mark func(*syntax.Name))
	walkEmbeddedNames = func(e syntax.Expr, mark func(*syntax.Name)) {
		e = unwrapParen(e)
		switch e := e.(type) {
		case *syntax.Name:
			mark(e)
		case *syntax.SelectorExpr:
			mark(e.Sel)
		case *syntax.Operation:
			if e.Op == syntax.Or {
				walkEmbeddedNames(e.X, mark)
				walkEmbeddedNames(e.Y, mark)
			}
		case *syntax.InterfaceType:
			for _, f := range e.MethodList {
				if f != nil && f.Name == nil && f.Type != nil {
					walkEmbeddedNames(f.Type, mark)
				}
			}
		}
	}
	markConstraintName := func(name *syntax.Name) {
		noteAll(name, constraintPos, constraint)
	}
	for _, file := range roots {
		syntax.Inspect(file, func(n syntax.Node) bool {
			td, ok := n.(*syntax.TypeDecl)
			if !ok {
				return true
			}
			it, ok := unwrapParen(td.Type).(*syntax.InterfaceType)
			if !ok {
				return true
			}
			obj, ok := info.Defs[td.Name].(*types2.TypeName)
			if !ok || obj == nil {
				return true
			}
			generic := len(td.TParamList) != 0
			for _, f := range it.MethodList {
				if f == nil || f.Name != nil || f.Type == nil {
					continue
				}
				if generic {
					walkEmbeddedNames(f.Type, markConstraintName)
				} else {
					from := obj
					walkEmbeddedNames(f.Type, func(name *syntax.Name) {
						if name == nil {
							return
						}
						embedPos[name] = true
						if target := resolveUnionRef(info.Uses[name]); target != nil && unions[target] {
							edges = append(edges, [2]*types2.TypeName{from, target})
						}
					})
				}
			}
			return true
		})
	}

	aliasPos := make(map[*syntax.Name]bool)
	for _, file := range roots {
		syntax.Inspect(file, func(n syntax.Node) bool {
			td, ok := n.(*syntax.TypeDecl)
			if !ok || !td.Alias || td.Type == nil {
				return true
			}
			if name := aliasBaseName(td.Type); name != nil {
				aliasPos[name] = true
			}
			return true
		})
	}

	skipped := make(map[syntax.Expr]bool)
	markCase := func(cases syntax.Expr, bound bool) {
		if cases == nil {
			return
		}
		elems := caseElems(cases)
		for _, e := range elems {
			if _, finite := types2.LogosUnionTerms(info.TypeOf(e)); !finite {
				continue
			}
			skipped[e] = true
			if bound && len(elems) == 1 {
				if name := aliasBaseName(e); name != nil {
					note(resolveUnionRef(info.Uses[name]), value)
				}
			}
		}
	}
	for _, file := range roots {
		syntax.Inspect(file, func(n syntax.Node) bool {
			switch s := n.(type) {
			case *syntax.SwitchStmt:
				if guard, ok := s.Tag.(*syntax.TypeSwitchGuard); ok {
					for _, clause := range s.Body {
						markCase(clause.Cases, guard.Lhs != nil)
					}
				}
			case *syntax.SwitchExpr:
				if guard, ok := s.Tag.(*syntax.TypeSwitchGuard); ok {
					for _, arm := range s.Arms {
						markCase(arm.Cases, guard.Lhs != nil)
					}
				}
			case *syntax.ConstSwitchStmt:
				_, _, static := types2.LogosConstSelectedElem(info, s)
				if static {
					skipped[s.Targ] = true
				}
				for _, clause := range s.Cases {
					for _, e := range clause.Elems {
						if !static && types2.LogosConstCaseMembers(info.TypeOf(e.Type)) == nil {
							continue
						}
						skipped[e.Type] = true
					}
				}
			case syntax.Expr:
				if skipped[s] {
					return false
				}
			}
			name, ok := n.(*syntax.Name)
			if !ok || constraintPos[name] || embedPos[name] || barePos[name] || aliasPos[name] {
				return true
			}
			note(resolveUnionRef(info.Uses[name]), value)
			return true
		})
	}

	changed := true
	for changed {
		changed = false
		for _, e := range edges {
			from, to := e[0], e[1]
			if value[from] && !value[to] {
				value[to] = true
				changed = true
			}
			if constraint[from] && !constraint[to] {
				constraint[to] = true
				changed = true
			}
		}
	}
	for obj := range unions {
		switch {
		case value[obj] && constraint[obj]:
			c.modes[obj] = UnionDualUse
		case constraint[obj]:
			c.modes[obj] = UnionConstraintOnly
		default:
			c.modes[obj] = UnionValueOnly
		}
	}
	return c
}

func resolveUnionRef(obj types2.Object) *types2.TypeName {
	tn, ok := obj.(*types2.TypeName)
	if !ok || tn == nil {
		return nil
	}
	for current := tn.Type(); ; {
		switch t := current.(type) {
		case *types2.Named:
			return t.Obj()
		case *types2.Alias:
			tn = t.Obj()
			current = t.Rhs()
		default:
			return tn
		}
	}
}

func bareRefName(e syntax.Expr) *syntax.Name {
	switch e := unwrapParen(e).(type) {
	case *syntax.Name:
		return e
	case *syntax.SelectorExpr:
		return e.Sel
	default:
		return nil
	}
}

func aliasBaseName(e syntax.Expr) *syntax.Name {
	e = unwrapParen(e)
	for {
		ix, ok := e.(*syntax.IndexExpr)
		if !ok {
			break
		}
		e = unwrapParen(ix.X)
	}
	return bareRefName(e)
}

func unionNameRef(info *types2.Info, e syntax.Expr) *types2.TypeName {
	if name := bareRefName(e); name != nil {
		return resolveUnionRef(info.Uses[name])
	}
	return nil
}

func NativeUnionEdits(info *types2.Info, files []*syntax.File, src map[*syntax.File][]byte) map[*syntax.File][]Edit {
	return unionEjectEdits(info, classifyUnions(info, files), src)
}

func EjectUnionEdits(info *types2.Info, files []*syntax.File, src map[*syntax.File][]byte) (map[*syntax.File][]Edit, error) {
	c := classifyUnions(info, files)
	var dual []string
	for obj, use := range c.modes {
		if use == UnionDualUse {
			dual = append(dual, obj.Name())
		}
	}
	if len(dual) > 0 {
		slices.Sort(dual)
		return nil, errors.New(DualUseMessage(dual[0]))
	}
	return unionEjectEdits(info, c, src), nil
}

type unionImportError struct {
	pos syntax.Pos
	err error
}

func (e *unionImportError) Error() string { return fmt.Sprintf("%v: %v", e.pos, e.err) }
func (e *unionImportError) Unwrap() error { return e.err }

func unionImportEdits(info *types2.Info, src map[*syntax.File][]byte, lowered, union map[*syntax.File][]Edit) (map[*syntax.File][]Edit, error) {
	if len(union) == 0 {
		return nil, nil
	}
	out := make(map[*syntax.File][]Edit)
	for file, erasures := range union {
		data, ok := src[file]
		if !ok {
			continue
		}
		blanks, err := blankErasedImports(info, file, data, lowered[file], erasures)
		if err != nil {
			return nil, err
		}
		if len(blanks) > 0 {
			out[file] = blanks
		}
	}
	return out, nil
}

func blankErasedImports(info *types2.Info, file *syntax.File, data []byte, lowered, erasures []Edit) ([]Edit, error) {
	starts := editmap.LineStarts(data)
	fileBase := file.Pos().FileBase()
	at := func(e Edit) (splice, error) {
		s, err := resolve(data, starts, fileBase, e)
		if err != nil {
			pos := e.Start
			if !pos.IsKnown() {
				pos = e.End
			}
			return splice{}, &unionImportError{pos, err}
		}
		return s, nil
	}
	unpositioned := func(e Edit) bool { return !e.Start.IsKnown() && !e.End.IsKnown() }
	var erased [][2]int
	for _, e := range erasures {
		if unpositioned(e) {
			continue
		}
		s, err := at(e)
		if err != nil {
			return nil, err
		}
		if e.Text == "" && s.end > s.start {
			erased = append(erased, [2]int{s.start, s.end})
		}
	}
	if slices.ContainsFunc(lowered, unpositioned) {
		lowered = slices.DeleteFunc(slices.Clone(lowered), unpositioned)
	}
	covered := make([][2]int, len(lowered))
	for i, e := range lowered {
		s, err := at(e)
		if err != nil {
			return nil, err
		}
		covered[i] = [2]int{s.start, s.end}
	}
	used := make(map[types2.Object]bool)
	var visit func(syntax.Node) bool
	visit = func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ImportDecl:
			return false
		case *syntax.SelectorExpr:
			syntax.Inspect(n.X, visit)
			return false
		case *syntax.Name:
			off, err := offsetOf(starts, len(data), n.Pos())
			if err != nil || !slices.ContainsFunc(erased, func(s [2]int) bool { return off >= s[0] && off < s[1] }) {
				used[info.Uses[n]] = true
			}
		}
		return true
	}
	syntax.Inspect(file, visit)
	var generated map[string]bool
	generatedUse := func(local string, pos syntax.Pos) (bool, error) {
		if !slices.ContainsFunc(lowered, func(e Edit) bool { return containsIdent(e.Text, local) }) {
			return false, nil
		}
		if generated == nil {
			text, err := ApplyEdits(data, fileBase, lowered)
			if err != nil {
				return false, &unionImportError{pos, fmt.Errorf("applying union import lowering edits: %w", err)}
			}
			f, err := parser.ParseFile(token.NewFileSet(), fileBase.Filename(), text, 0)
			if err != nil {
				return false, &unionImportError{pos, fmt.Errorf("parsing lowered union import source: %w", err)}
			}
			generated = make(map[string]bool)
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil {
						generated[id.Name] = true
					}
				}
				return true
			})
		}
		return generated[local], nil
	}
	var blanks []splice
	for _, decl := range file.DeclList {
		imp, ok := decl.(*syntax.ImportDecl)
		if !ok || imp.Path == nil {
			continue
		}
		var obj types2.Object
		if imp.LocalPkgName != nil {
			obj = info.Defs[imp.LocalPkgName]
		} else {
			obj = info.Implicits[imp]
		}
		pn, ok := obj.(*types2.PkgName)
		if !ok || pn.Name() == "_" {
			continue
		}
		local := pn.Name()
		kept := used[pn]
		if local == "." {
			for obj := range used {
				if obj != nil && obj.Pkg() == pn.Imported() && obj.Parent() == pn.Imported().Scope() {
					kept = true
					break
				}
			}
		} else if !kept {
			var err error
			kept, err = generatedUse(local, imp.Path.Pos())
			if err != nil {
				return nil, err
			}
		}
		if kept {
			continue
		}
		start, err := offsetOf(starts, len(data), imp.Path.Pos())
		if err != nil {
			return nil, &unionImportError{imp.Path.Pos(), err}
		}
		end := start + len(imp.Path.Value)
		if imp.LocalPkgName != nil {
			start, err = offsetOf(starts, len(data), imp.LocalPkgName.Pos())
			if err != nil {
				return nil, &unionImportError{imp.LocalPkgName.Pos(), err}
			}
		}
		if slices.ContainsFunc(covered, func(s [2]int) bool { return s[0] <= end && s[1] >= start }) {
			continue
		}
		if imp.LocalPkgName != nil {
			blanks = append(blanks, splice{start: start, end: start + len(imp.LocalPkgName.Value), text: "_"})
		} else {
			blanks = append(blanks, splice{start: start, end: start, text: "_ "})
		}
	}
	return editsOf(data, fileBase, blanks), nil
}

func unionEjectEdits(info *types2.Info, c *unionClass, src map[*syntax.File][]byte) map[*syntax.File][]Edit {
	out := make(map[*syntax.File][]Edit)
	for obj, use := range c.modes {
		if use != UnionValueOnly {
			continue
		}
		ud, ok := c.decls[obj]
		if !ok {
			continue
		}
		data, ok := src[ud.file]
		if !ok {
			continue
		}
		if _, ok := types2.LogosUnionTerms(obj.Type()); !ok {
			continue
		}
		splices, ok := unionSplices(info, ud, data)
		if !ok {
			continue
		}
		base := ud.file.Pos().FileBase()
		out[ud.file] = append(out[ud.file], editsOf(data, base, splices)...)
	}
	return out
}

func (fl *fileLower) eraseConstForUnions() {
	if base.LogosEject == "" || len(fl.regions) == 0 {
		return
	}
	c := classifyUnions(fl.pkg.info, []*syntax.File{fl.file})
	for obj, d := range c.decls {
		if c.modes[obj] != UnionValueOnly {
			continue
		}
		if fl.regionFor(d.decl.Pos()) == nil {
			continue
		}
		if _, ok := types2.LogosUnionTerms(obj.Type()); !ok {
			continue
		}
		splices, ok := unionSplices(fl.pkg.info, d, fl.src)
		if !ok {
			continue
		}
		for _, sp := range splices {
			fl.appendSplice(sp)
		}
	}
}

func unionSplices(info *types2.Info, ud *unionDecl, data []byte) ([]splice, bool) {
	starts := editmap.LineStarts(data)
	off := func(p syntax.Pos) int {
		return starts[p.Line()-1] + int(p.Col()) - 1
	}
	splices, terms := runtimeInterfaceSplices(info, ud.iface, data, off)
	if len(terms) == 0 {
		return nil, false
	}
	end := stmtEnd(data, off(ud.decl.Pos()))
	for end < len(data) && (data[end] == ' ' || data[end] == '\t') {
		end++
	}
	if end < len(data) && data[end] == ';' {
		end++
	}
	end = extendPastLineComment(data, end)
	comment := "\n// loGo/s union: " + strings.ReplaceAll(strings.Join(terms, "; "), "\n", "\n// ") + "\n"
	return append(splices, splice{start: end, end: end, text: comment}), true
}

func runtimeInterfaceSplices(info *types2.Info, iface *syntax.InterfaceType, data []byte, off func(syntax.Pos) int) ([]splice, []string) {
	closeOff := interfaceClose(data, off(iface.Pos()))
	var splices []splice
	var terms []string
	for i, f := range iface.MethodList {
		if f == nil || f.Name != nil || f.Type == nil {
			continue
		}
		t := info.TypeOf(f.Type)
		if types2.LogosRuntimeInterfaceEmbed(t) != nil {
			if nested, ok := unwrapParen(f.Type).(*syntax.InterfaceType); ok {
				nestedSplices, nestedTerms := runtimeInterfaceSplices(info, nested, data, off)
				splices = append(splices, nestedSplices...)
				terms = append(terms, nestedTerms...)
			}
			continue
		}
		start := off(syntax.StartPos(f.Type))
		limit := closeOff
		if i+1 < len(iface.MethodList) {
			if next := iface.MethodList[i+1]; next != nil && next.Type != nil {
				limit = off(fieldPos(next))
			}
		}
		end := lastTokenEnd(data, start, limit)
		if end <= start {
			return nil, nil
		}
		termEnd := end
		if data[end-1] == ';' {
			termEnd = lastTokenEnd(data, start, end-1)
		}
		terms = append(terms, string(data[start:termEnd]))
		splices = append(splices, splice{start: start, end: end})
	}
	return splices, terms
}

func ctEjectRuntimeUnionDecls(roots []syntax.Node, info *types2.Info) func() {
	type change struct {
		iface  *syntax.InterfaceType
		fields []*syntax.Field
	}
	var changes []change
	var project func(iface *syntax.InterfaceType)
	project = func(iface *syntax.InterfaceType) {
		if iface == nil {
			return
		}
		var fields []*syntax.Field
		for _, f := range iface.MethodList {
			if f == nil {
				continue
			}
			if f.Name != nil {
				fields = append(fields, f)
				continue
			}
			if f.Type == nil {
				continue
			}
			if types2.LogosRuntimeInterfaceEmbed(info.TypeOf(f.Type)) == nil {
				continue
			}
			fields = append(fields, f)
			if nested, ok := unwrapParen(f.Type).(*syntax.InterfaceType); ok {
				project(nested)
			}
		}
		if len(fields) != len(iface.MethodList) {
			changes = append(changes, change{iface: iface, fields: iface.MethodList})
			iface.MethodList = fields
		}
	}
	modes := classifyUnions(info, roots).modes
	for _, root := range roots {
		if root == nil {
			continue
		}
		syntax.Inspect(root, func(n syntax.Node) bool {
			d, ok := n.(*syntax.TypeDecl)
			if !ok {
				return true
			}
			iface, ok := d.Type.(*syntax.InterfaceType)
			if !ok {
				return true
			}
			obj, ok := info.Defs[d.Name].(*types2.TypeName)
			if !ok || modes[obj] != UnionValueOnly {
				return true
			}
			if _, ok := types2.LogosUnionTerms(obj.Type()); !ok {
				return true
			}
			project(iface)
			return true
		})
	}
	return func() {
		for i := len(changes) - 1; i >= 0; i-- {
			changes[i].iface.MethodList = changes[i].fields
		}
	}
}

func fieldPos(f *syntax.Field) syntax.Pos {
	if f.Name != nil {
		return f.Name.Pos()
	}
	return unionStart(f.Type)
}

func unionStart(e syntax.Expr) syntax.Pos {
	for {
		switch n := e.(type) {
		case *syntax.Operation:
			if n.Op != syntax.Or || n.X == nil {
				return e.Pos()
			}
			e = n.X
		case *syntax.SelectorExpr:
			if n.X == nil {
				return e.Pos()
			}
			e = n.X
		case *syntax.IndexExpr:
			if n.X == nil {
				return e.Pos()
			}
			e = n.X
		default:
			return e.Pos()
		}
	}
}

func interfaceClose(src []byte, from int) int {
	end := len(src)
	depth := 0
	seen := false
	scanSegment(src, from, len(src), func(t tok) bool {
		if t.comment || t.auto {
			return true
		}
		switch t.kind {
		case token.LBRACE:
			depth++
			seen = true
		case token.RBRACE:
			depth--
			if seen && depth == 0 {
				end = t.start
				return false
			}
		}
		return true
	})
	return end
}

func extendPastLineComment(src []byte, end int) int {
	nl := bytes.IndexByte(src[end:], '\n')
	lineEnd := len(src)
	if nl >= 0 {
		lineEnd = end + nl
	}
	seg := src[end:lineEnd]
	head, _, found := bytes.Cut(seg, []byte("//"))
	if !found {
		return end
	}
	if bytes.Contains(head, []byte("\"")) || bytes.Contains(head, []byte("`")) || bytes.Contains(head, []byte("/*")) {
		return end
	}
	return lineEnd
}
