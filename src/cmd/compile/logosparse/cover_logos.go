// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logosparse

import (
	"bytes"
	"cmp"
	"fmt"
	"go/constant"
	"go/scanner"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"cmd/compile/internal/syntax"
)

// CoverHooks supplies cmd/cover callbacks to AnnotateCover without exposing
// cmd/compile/internal/syntax outside cmd/compile.
type CoverHooks struct {
	Content       []byte
	PkgPath       string
	PkgName       string
	Mode          string
	Granularity   string
	AtomicPkgName string
	AtomicPkgPath string
	AtomicPrefix  string
	AtomicSelf    bool // atomic mode on sync/atomic itself

	Insert      func(offset int, text string)
	Replace     func(start, end int, text string)
	NewCounter  func(startOff, endOff, numStmt int) string
	PreFunc     func()
	PostFunc    func(fnOff int, funcName string, flit bool, bodyBraceOff int)
	InFuncScope func() bool
}

// CoverFuncExtent describes a function's 1-based line/column extent for cover -func.
type CoverFuncExtent struct {
	Name      string
	StartLine int
	StartCol  int
	EndLine   int
	EndCol    int
}

// FindCoverFuncs parses a LoGOs source file and returns its runtime function extents.
func FindCoverFuncs(name string) ([]CoverFuncExtent, error) {
	parsedFile, err := syntax.ParseFile(name, nil, nil, syntax.LogosMode)
	if err != nil {
		return nil, err
	}
	var funcs []CoverFuncExtent
	syntax.Inspect(parsedFile, func(n syntax.Node) bool {
		switch fn := n.(type) {
		case *syntax.ConstFuncDecl:
			return false
		case *syntax.FuncDecl:
			if fn.Body == nil {
				return false
			}
			start := fn.Pos()
			end := fn.Body.Rbrace
			funcs = append(funcs, CoverFuncExtent{
				Name:      fn.Name.Value,
				StartLine: int(start.Line()),
				StartCol:  int(start.Col()),
				EndLine:   int(end.Line()),
				EndCol:    int(end.Col()) + 1,
			})
		}
		return true
	})
	return funcs, nil
}

// AnnotateCover parses content in LogosMode and emits coverage edits through h.
// If parsing fails, advanced reports whether the LoGOs parser progressed past
// goParseErr's first error position.
func AnnotateCover(name string, h *CoverHooks, emitCounters bool, goParseErr error) (advanced bool, syntaxErr error) {
	var firstErr error
	errh := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}
	astFile, err := syntax.Parse(syntax.NewFileBase(name), bytes.NewReader(h.Content), errh, nil, syntax.CheckBranches|syntax.LogosMode)
	if err != nil || firstErr != nil {
		if firstErr == nil {
			firstErr = err
		}
		return syntaxAdvancedPastGoParser(firstErr, goParseErr), firstErr
	}

	lf := &coverWalker{
		h:          h,
		content:    h.Content,
		masked:     maskLogosForGoScanner(h.Content),
		lineStarts: computeLineStarts(h.Content),
	}

	pkgNameEnd := lf.posOffset(syntax.EndPos(astFile.PkgName))
	if h.Mode == "atomic" && h.PkgPath != "sync/atomic" {
		h.Insert(pkgNameEnd, fmt.Sprintf("; import %s %q", h.AtomicPkgName, h.AtomicPkgPath))
	}
	if h.PkgName == "main" {
		h.Insert(pkgNameEnd, "; import _ \"runtime/coverage\"")
	}

	if emitCounters {
		lf.walkFile(astFile)
	}
	return false, nil
}

func syntaxAdvancedPastGoParser(syntaxErr, goParseErr error) bool {
	se, ok1 := syntaxErr.(syntax.Error)
	errs, ok2 := goParseErr.(scanner.ErrorList)
	if !ok1 || !ok2 || len(errs) == 0 {
		return false
	}
	gp := errs[0].Pos
	if int(se.Pos.Line()) != gp.Line {
		return int(se.Pos.Line()) > gp.Line
	}
	return int(se.Pos.Col()) > gp.Column
}

type coverRange struct {
	posOff int
	endOff int
}

type coverRangeStmts struct {
	coverRange
	numStmt int
}

const coverElseIfMarker = "/*logos:cover-else-if*/"

type coverBindingKind uint8

const (
	coverBindOther coverBindingKind = iota
	coverBindConst
	coverBindType
)

type coverConstSpec struct {
	expr  syntax.Expr
	iota  int
	scope *coverScope
	done  bool
	val   constant.Value
}

type coverTypeBinding struct {
	decl     *syntax.TypeDecl
	scope    *coverScope
	param    bool
	resolved *coverType
}

type coverBinding struct {
	kind      coverBindingKind
	val       constant.Value
	constSpec *coverConstSpec
	typ       *coverTypeBinding
}

type coverScope struct {
	parent   *coverScope
	bindings map[string]coverBinding
}

func newCoverScope(parent *coverScope) *coverScope {
	return &coverScope{parent: parent}
}

func (s *coverScope) bind(name string, b coverBinding) {
	if s == nil || name == "" || name == "_" {
		return
	}
	if s.bindings == nil {
		s.bindings = make(map[string]coverBinding)
	}
	s.bindings[name] = b
}

func (s *coverScope) lookup(name string) (coverBinding, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.bindings[name]; ok {
			return b, true
		}
	}
	return coverBinding{}, false
}

func (s *coverScope) isBound(name string) bool {
	_, ok := s.lookup(name)
	return ok
}

type coverWalker struct {
	h            *CoverHooks
	content      []byte
	masked       []byte
	lineStarts   []int
	seenDefaults map[*syntax.FieldDefault]bool
	scope        *coverScope
	resolving    map[*coverConstSpec]bool
}

func computeLineStarts(src []byte) []int {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func (lf *coverWalker) stmtStartOffset(st syntax.Stmt) int {
	switch n := st.(type) {
	case *syntax.LabeledStmt:
		return lf.posOffset(n.Label.Pos())
	case *syntax.ExprStmt:
		return lf.posOffset(coverExprStartPos(n.X))
	case *syntax.AssignStmt:
		return lf.posOffset(coverExprStartPos(n.Lhs))
	case *syntax.SendStmt:
		return lf.posOffset(coverExprStartPos(n.Chan))
	}
	return lf.posOffset(syntax.StartPos(st))
}

func coverExprStartPos(e syntax.Expr) syntax.Pos {
	switch n := e.(type) {
	case *syntax.CompositeLit:
		if n.Type != nil {
			return coverExprStartPos(n.Type)
		}
	case *syntax.KeyValueExpr:
		return coverExprStartPos(n.Key)
	case *syntax.SelectorExpr:
		return coverExprStartPos(n.X)
	case *syntax.IndexExpr:
		return coverExprStartPos(n.X)
	case *syntax.SliceExpr:
		return coverExprStartPos(n.X)
	case *syntax.AssertExpr:
		return coverExprStartPos(n.X)
	case *syntax.TypeSwitchGuard:
		if n.Lhs != nil {
			return coverExprStartPos(n.Lhs)
		}
		return coverExprStartPos(n.X)
	case *syntax.Operation:
		if n.Y != nil {
			return coverExprStartPos(n.X)
		}
	case *syntax.CallExpr:
		return coverExprStartPos(n.Fun)
	case *syntax.ListExpr:
		if len(n.ElemList) > 0 {
			return coverExprStartPos(n.ElemList[0])
		}
	case *syntax.TryExpr:
		return coverExprStartPos(n.X)
	case *syntax.SpreadExpr:
		return coverExprStartPos(n.X)
	case *syntax.FieldProjExpr:
		return coverExprStartPos(n.X)
	case *syntax.CoalesceExpr:
		return coverExprStartPos(n.X)
	case *syntax.OptSelectExpr:
		return coverExprStartPos(n.X)
	}
	return syntax.StartPos(e)
}

func (lf *coverWalker) posOffset(pos syntax.Pos) int {
	line := int(pos.Line())
	col := int(pos.Col())
	if line < 1 {
		return 0
	}
	if line > len(lf.lineStarts) {
		return len(lf.content)
	}
	off := lf.lineStarts[line-1] + col - 1
	if off < 0 {
		return 0
	}
	if off > len(lf.content) {
		return len(lf.content)
	}
	return off
}

func (lf *coverWalker) walkFile(f *syntax.File) {
	pkgScope := newCoverScope(nil)
	fileScope := newCoverScope(pkgScope)
	lf.initFileScopes(f, pkgScope, fileScope)
	lf.scope = fileScope
	for _, d := range f.DeclList {
		lf.walkDecl(d)
	}
}

func coverImportPkgName(d *syntax.ImportDecl) string {
	if d == nil {
		return ""
	}
	if d.LocalPkgName != nil {
		return d.LocalPkgName.Value
	}
	if d.Path == nil || d.Path.Bad {
		return ""
	}
	path, err := strconv.Unquote(d.Path.Value)
	if err != nil || path == "" {
		return ""
	}
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		path = path[i+1:]
	}
	if !token.IsIdentifier(path) {
		return ""
	}
	return path
}

func coverUnpackListExpr(e syntax.Expr) []syntax.Expr {
	if e == nil {
		return nil
	}
	if list, ok := e.(*syntax.ListExpr); ok {
		return list.ElemList
	}
	return []syntax.Expr{e}
}

func (lf *coverWalker) initFileScopes(f *syntax.File, pkgScope, fileScope *coverScope) {
	var prevGroup *syntax.Group
	var prevValues syntax.Expr
	constIota := 0
	for _, d := range f.DeclList {
		switch n := d.(type) {
		case *syntax.ImportDecl:
			if name := coverImportPkgName(n); name != "" && name != "_" && name != "." {
				fileScope.bind(name, coverBinding{kind: coverBindOther})
			}
		case *syntax.ConstFuncDecl:
			if n.Func != nil && n.Func.Recv == nil && n.Func.Name != nil && n.Func.Name.Value != "_" {
				pkgScope.bind(n.Func.Name.Value, coverBinding{kind: coverBindOther})
			}
		case *syntax.FuncDecl:
			if n.Recv == nil && n.Name != nil && n.Name.Value != "_" {
				pkgScope.bind(n.Name.Value, coverBinding{kind: coverBindOther})
			}
		case *syntax.VarDecl:
			for _, name := range n.NameList {
				if name != nil && name.Value != "_" {
					pkgScope.bind(name.Value, coverBinding{kind: coverBindOther})
				}
			}
		case *syntax.TypeDecl:
			if n.Name != nil && n.Name.Value != "_" {
				pkgScope.bind(n.Name.Value, coverBinding{
					kind: coverBindType,
					typ:  &coverTypeBinding{decl: n, scope: fileScope},
				})
			}
		case *syntax.ConstDecl:
			var vals syntax.Expr
			if n.Group == nil {
				prevGroup = nil
				prevValues = nil
				constIota = 0
				vals = n.Values
			} else {
				if n.Group != prevGroup {
					prevGroup = n.Group
					prevValues = nil
					constIota = 0
				} else {
					constIota++
				}
				if n.Values != nil {
					prevValues = n.Values
				}
				vals = prevValues
			}
			exprs := coverUnpackListExpr(vals)
			for i, name := range n.NameList {
				if name == nil || name.Value == "_" {
					continue
				}
				if i < len(exprs) {
					pkgScope.bind(name.Value, coverBinding{
						kind: coverBindConst,
						constSpec: &coverConstSpec{
							expr:  exprs[i],
							iota:  constIota,
							scope: fileScope,
						},
					})
				} else {
					pkgScope.bind(name.Value, coverBinding{kind: coverBindOther})
				}
			}
		}
	}
}

func (lf *coverWalker) walkTypeDefaults(t syntax.Expr) {
	if t == nil {
		return
	}
	syntax.Inspect(t, func(cur syntax.Node) bool {
		if fd, ok := cur.(*syntax.FieldDefault); ok {
			lf.walkTypeDefaults(fd.Type)
			if !lf.seenDefaults[fd] {
				if lf.seenDefaults == nil {
					lf.seenDefaults = make(map[*syntax.FieldDefault]bool)
				}
				lf.seenDefaults[fd] = true
				lf.walkExpr(fd.Default)
			}
			return false
		}
		return true
	})
}

func (lf *coverWalker) bindFuncDeclScope(n *syntax.FuncDecl) {
	if n.Recv != nil {
		lf.bindRecvTypeParams(n.Recv.Type)
		if n.Recv.Name != nil && n.Recv.Name.Value != "_" {
			lf.scope.bind(n.Recv.Name.Value, coverBinding{kind: coverBindOther})
		}
	}
	for _, tp := range n.TParamList {
		if tp.Name != nil && tp.Name.Value != "_" {
			lf.scope.bind(tp.Name.Value, coverBinding{
				kind: coverBindType,
				typ:  &coverTypeBinding{param: true},
			})
		}
	}
	lf.bindFuncTypeScope(n.Type)
}

func (lf *coverWalker) bindRecvTypeParams(t syntax.Expr) {
	for {
		switch x := t.(type) {
		case *syntax.ParenExpr:
			t = x.X
		case *syntax.ConstType:
			t = x.Elem
		case *syntax.Operation:
			if x.Op == syntax.Mul && x.Y == nil {
				t = x.X
				continue
			}
			return
		case *syntax.IndexExpr:
			for _, elem := range coverUnpackListExpr(x.Index) {
				if id, ok := syntax.Unparen(elem).(*syntax.Name); ok && id.Value != "_" {
					lf.scope.bind(id.Value, coverBinding{
						kind: coverBindType,
						typ:  &coverTypeBinding{param: true},
					})
				}
			}
			return
		default:
			return
		}
	}
}

func (lf *coverWalker) bindFuncTypeScope(ft *syntax.FuncType) {
	if ft == nil {
		return
	}
	for _, p := range ft.ParamList {
		if p.Name != nil && p.Name.Value != "_" {
			lf.scope.bind(p.Name.Value, coverBinding{kind: coverBindOther})
		}
	}
	for _, r := range ft.ResultList {
		if r.Name != nil && r.Name.Value != "_" {
			lf.scope.bind(r.Name.Value, coverBinding{kind: coverBindOther})
		}
	}
}

func (lf *coverWalker) bindLhsNames(lhs syntax.Expr) {
	if lf.scope == nil {
		return
	}
	for _, elem := range coverUnpackListExpr(lhs) {
		if id, ok := elem.(*syntax.Name); ok && id.Value != "_" {
			lf.scope.bind(id.Value, coverBinding{kind: coverBindOther})
		}
	}
}

func (lf *coverWalker) walkDecl(d syntax.Decl) {
	switch n := d.(type) {
	case *syntax.ConstFuncDecl:
		return
	case *syntax.FuncDecl:
		if n.Name.Value == "_" || n.Body == nil {
			return
		}
		fname := n.Name.Value
		if lf.h.AtomicSelf && (fname == "AddUint32" || fname == "StoreUint32") {
			return
		}
		lf.walkTypeDefaults(n.Type)
		if n.Recv != nil && n.Recv.Type != nil {
			if rname, star := logosRecvTypeName(n.Recv.Type); rname != "" {
				fname = star + rname + "." + fname
			}
		}
		walkBody := true
		if lf.h.PreFunc != nil {
			lf.h.PreFunc()
			if lf.h.Granularity == "perfunc" {
				walkBody = false
			}
		}
		if walkBody {
			saved := lf.scope
			lf.scope = newCoverScope(saved)
			lf.bindFuncDeclScope(n)
			lf.walkBlock(n.Body)
			lf.scope = saved
		}
		if lf.h.PostFunc != nil {
			lf.h.PostFunc(lf.posOffset(n.Pos()), fname, false, lf.posOffset(n.Body.Pos()))
		}
	case *syntax.VarDecl:
		lf.walkTypeDefaults(n.Type)
		if n.Values != nil {
			lf.walkExpr(n.Values)
		}
	case *syntax.ConstDecl:
		lf.walkTypeDefaults(n.Type)
		if n.Values != nil {
			lf.walkExpr(n.Values)
		}
	case *syntax.TypeDecl:
		lf.walkTypeDefaults(n.Type)
	}
}

func (lf *coverWalker) walkLocalDecls(list []syntax.Decl) {
	var prevGroup *syntax.Group
	var prevValues syntax.Expr
	constIota := 0
	for _, d := range list {
		switch n := d.(type) {
		case *syntax.ConstDecl:
			lf.walkTypeDefaults(n.Type)
			if n.Values != nil {
				lf.walkExpr(n.Values)
			}
			var vals syntax.Expr
			if n.Group == nil {
				prevGroup = nil
				prevValues = nil
				constIota = 0
				vals = n.Values
			} else {
				if n.Group != prevGroup {
					prevGroup = n.Group
					prevValues = nil
					constIota = 0
				} else {
					constIota++
				}
				if n.Values != nil {
					prevValues = n.Values
				}
				vals = prevValues
			}
			exprs := coverUnpackListExpr(vals)
			evaluated := make([]coverBinding, len(n.NameList))
			for i := range n.NameList {
				if i < len(exprs) {
					if v, ok := lf.constValueInScope(exprs[i], lf.scope, constIota); ok {
						evaluated[i] = coverBinding{kind: coverBindConst, val: v}
						continue
					}
				}
				evaluated[i] = coverBinding{kind: coverBindOther}
			}
			for i, name := range n.NameList {
				if name != nil && name.Value != "_" {
					lf.scope.bind(name.Value, evaluated[i])
				}
			}
		case *syntax.VarDecl:
			lf.walkTypeDefaults(n.Type)
			if n.Values != nil {
				lf.walkExpr(n.Values)
			}
			for _, name := range n.NameList {
				if name != nil && name.Value != "_" {
					lf.scope.bind(name.Value, coverBinding{kind: coverBindOther})
				}
			}
		case *syntax.TypeDecl:
			lf.walkTypeDefaults(n.Type)
			if n.Name != nil && n.Name.Value != "_" {
				prior := lf.scope
				next := newCoverScope(prior)
				tb := &coverTypeBinding{decl: n, scope: prior}
				if !n.Alias {
					tb.scope = next
				}
				next.bind(n.Name.Value, coverBinding{kind: coverBindType, typ: tb})
				lf.scope = next
			}
		default:
			lf.walkDecl(d)
		}
	}
}

func logosRecvTypeName(t syntax.Expr) (name, star string) {
	for {
		switch x := t.(type) {
		case *syntax.ParenExpr:
			t = x.X
		case *syntax.ConstType:
			t = x.Elem
		case *syntax.Operation:
			if x.Op == syntax.Mul && x.Y == nil {
				star = "*"
				t = x.X
				continue
			}
			return "", ""
		case *syntax.IndexExpr:
			t = x.X
		case *syntax.Name:
			return x.Value, star
		default:
			return "", ""
		}
	}
}

func (lf *coverWalker) walkBlock(b *syntax.BlockStmt) {
	if b == nil {
		return
	}
	saved := lf.scope
	lf.scope = newCoverScope(saved)
	defer func() { lf.scope = saved }()
	lbraceOff := lf.posOffset(b.Pos())
	rbraceEndOff := lf.posOffset(b.Rbrace) + 1
	lf.addCounters(lbraceOff, lbraceOff+1, rbraceEndOff, b.List, true)
	for _, s := range b.List {
		lf.walkStmt(s)
	}
}

func (lf *coverWalker) walkStmt(s syntax.Stmt) {
	if s == nil {
		return
	}
	switch n := s.(type) {
	case *syntax.BlockStmt:
		lf.walkBlock(n)
	case *syntax.LabeledStmt:
		lf.walkStmt(n.Stmt)
	case *syntax.ExprStmt:
		lf.walkExpr(n.X)
	case *syntax.SendStmt:
		lf.walkExpr(n.Chan)
		lf.walkExpr(n.Value)
	case *syntax.DeclStmt:
		lf.walkLocalDecls(n.DeclList)
	case *syntax.AssignStmt:
		lf.walkExpr(n.Lhs)
		if n.Rhs != nil {
			lf.walkExpr(n.Rhs)
		}
		if n.Op == syntax.Def {
			lf.bindLhsNames(n.Lhs)
		}
	case *syntax.CallStmt:
		lf.walkExpr(n.Call)
	case *syntax.ReturnStmt:
		if n.Results != nil {
			lf.walkExpr(n.Results)
		}
	case *syntax.ErrdeferStmt:
		lf.walkExpr(n.Call)
	case *syntax.ScopeDeferStmt:
		lf.walkExpr(n.Call)
	case *syntax.YieldStmt:
		if n.Value != nil {
			lf.walkExpr(n.Value)
		}
	case *syntax.IfStmt:
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		defer func() { lf.scope = saved }()
		if n.Init != nil {
			lf.walkStmt(n.Init)
		}
		lf.walkExpr(n.Cond)
		lf.walkBlock(n.Then)
		if n.Else == nil {
			return
		}
		switch stmt := n.Else.(type) {
		case *syntax.IfStmt:
			elseOffset := lf.findText(lf.posOffset(n.Then.Rbrace)+1, "else")
			if elseOffset < 0 {
				panic("lost else")
			}
			elseEnd := lf.stmtEndOffset(stmt)
			lf.h.Insert(elseOffset+4, coverElseIfMarker+"{")
			lf.h.Insert(elseEnd, "}")
			lf.addCounters(elseOffset+4, elseOffset+4, elseEnd, []syntax.Stmt{stmt}, true)
			lf.walkStmt(stmt)
		case *syntax.BlockStmt:
			lf.walkBlock(stmt)
		default:
			panic("unexpected node type in if else")
		}
	case *syntax.ConstIfStmt:
		lf.walkExpr(n.Cond)
		if live, known := lf.constBool(n.Cond); known {
			if live {
				lf.walkBlock(n.Then)
			} else if n.Else != nil {
				lf.walkStmt(n.Else)
			}
		} else {
			lf.walkBlock(n.Then)
			if n.Else != nil {
				lf.walkStmt(n.Else)
			}
		}
	case *syntax.ForStmt:
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		defer func() { lf.scope = saved }()
		if n.Init != nil {
			lf.walkSimpleOrRange(n.Init)
		}
		if n.Cond != nil {
			lf.walkExpr(n.Cond)
		}
		if n.Post != nil {
			lf.walkStmt(n.Post)
		}
		lf.walkBlock(n.Body)
	case *syntax.ConstForStmt:
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		defer func() { lf.scope = saved }()
		lf.walkExpr(n.Range)
		if n.Index != nil && n.Index.Value != "_" {
			lf.scope.bind(n.Index.Value, coverBinding{kind: coverBindOther})
		}
		if n.Field != nil && n.Field.Value != "_" {
			lf.scope.bind(n.Field.Value, coverBinding{kind: coverBindOther})
		}
		lf.walkBlock(n.Body)
	case *syntax.SwitchStmt:
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		defer func() { lf.scope = saved }()
		if n.Init != nil {
			lf.walkStmt(n.Init)
		}
		if n.Tag != nil {
			lf.walkSwitchTag(n.Tag)
		}
		if len(n.Body) == 0 {
			return
		}
		switchScope := lf.scope
		for _, clause := range n.Body {
			if clause.Cases != nil {
				lf.walkExpr(clause.Cases)
			}
			colonAfter := lf.posOffset(clause.Colon) + 1
			clauseEnd := colonAfter
			if len(clause.Body) > 0 {
				clauseEnd = lf.stmtEndOffset(clause.Body[len(clause.Body)-1])
			}
			lf.addCounters(colonAfter, colonAfter, clauseEnd, clause.Body, false)
			lf.scope = newCoverScope(switchScope)
			if tsg, ok := n.Tag.(*syntax.TypeSwitchGuard); ok && tsg.Lhs != nil && tsg.Lhs.Value != "_" {
				lf.scope.bind(tsg.Lhs.Value, coverBinding{kind: coverBindOther})
			}
			for _, st := range clause.Body {
				lf.walkStmt(st)
			}
			lf.scope = switchScope
		}
	case *syntax.ConstSwitchStmt:
		lf.walkSwitchTag(n.Targ)
		if len(n.Cases) == 0 {
			return
		}
		live := lf.liveConstSwitchCases(n)
		saved := lf.scope
		defer func() { lf.scope = saved }()
		for _, clause := range live {
			colonAfter := lf.posOffset(clause.Colon) + 1
			clauseEnd := colonAfter
			if len(clause.Body) > 0 {
				clauseEnd = lf.stmtEndOffset(clause.Body[len(clause.Body)-1])
			}
			lf.addCounters(colonAfter, colonAfter, clauseEnd, clause.Body, false)
			lf.scope = newCoverScope(saved)
			for _, st := range clause.Body {
				lf.walkStmt(st)
			}
		}
	case *syntax.SelectStmt:
		if len(n.Body) == 0 {
			return
		}
		saved := lf.scope
		defer func() { lf.scope = saved }()
		for _, clause := range n.Body {
			lf.scope = newCoverScope(saved)
			if clause.Comm != nil {
				lf.walkStmt(clause.Comm)
			}
			colonAfter := lf.posOffset(clause.Colon) + 1
			clauseEnd := colonAfter
			if len(clause.Body) > 0 {
				clauseEnd = lf.stmtEndOffset(clause.Body[len(clause.Body)-1])
			}
			lf.addCounters(colonAfter, colonAfter, clauseEnd, clause.Body, false)
			for _, st := range clause.Body {
				lf.walkStmt(st)
			}
		}
	case *syntax.GroupStmt:
		if n.Ctx != nil {
			lf.walkExpr(n.Ctx)
		}
		if n.Limit != nil {
			lf.walkExpr(n.Limit)
		}
		lf.walkBlock(n.Body)
	case *syntax.GroupChild:
		lf.walkBlock(n.Body)
	}
}

func (lf *coverWalker) walkSimpleOrRange(s syntax.SimpleStmt) {
	if rc, ok := s.(*syntax.RangeClause); ok {
		if rc.Lhs != nil {
			lf.walkExpr(rc.Lhs)
		}
		lf.walkExpr(rc.X)
		if rc.Def && rc.Lhs != nil {
			lf.bindLhsNames(rc.Lhs)
		}
		return
	}
	lf.walkStmt(s)
}

func (lf *coverWalker) walkSwitchTag(e syntax.Expr) {
	if tsg, ok := e.(*syntax.TypeSwitchGuard); ok {
		lf.walkExpr(tsg.X)
		return
	}
	lf.walkExpr(e)
}

func (lf *coverWalker) walkExpr(e syntax.Expr) {
	if e == nil {
		return
	}
	switch n := e.(type) {
	case *syntax.FuncLit:
		lf.walkTypeDefaults(n.Type)
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		lf.bindFuncTypeScope(n.Type)
		lf.walkFuncLitOrBlockLambda(n.Pos(), n.Body)
		lf.scope = saved
	case *syntax.LambdaExpr:
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		for _, p := range n.Params {
			if p != nil && p.Value != "_" {
				lf.scope.bind(p.Value, coverBinding{kind: coverBindOther})
			}
		}
		if body, ok := n.Body.(*syntax.BlockStmt); ok {
			lf.walkFuncLitOrBlockLambda(n.Pos(), body)
		} else if expr, ok := n.Body.(syntax.Expr); ok {
			lf.walkExpr(expr)
		}
		lf.scope = saved
	case *syntax.CompositeLit:
		lf.walkTypeDefaults(n.Type)
		for _, el := range n.ElemList {
			lf.walkExpr(el)
		}
	case *syntax.KeyValueExpr:
		lf.walkExpr(n.Key)
		lf.walkExpr(n.Value)
	case *syntax.ParenExpr:
		lf.walkExpr(n.X)
	case *syntax.SelectorExpr:
		lf.walkExpr(n.X)
	case *syntax.IndexExpr:
		lf.walkExpr(n.X)
		lf.walkExpr(n.Index)
	case *syntax.SliceExpr:
		lf.walkExpr(n.X)
		for _, ix := range n.Index {
			if ix != nil {
				lf.walkExpr(ix)
			}
		}
	case *syntax.AssertExpr:
		lf.walkExpr(n.X)
		lf.walkTypeDefaults(n.Type)
	case *syntax.Operation:
		lf.walkExpr(n.X)
		if n.Y != nil {
			lf.walkExpr(n.Y)
		}
	case *syntax.CallExpr:
		lf.walkExpr(n.Fun)
		for _, arg := range n.ArgList {
			lf.walkExpr(arg)
		}
	case *syntax.ListExpr:
		for _, el := range n.ElemList {
			lf.walkExpr(el)
		}
	case *syntax.TryExpr:
		lf.walkExpr(n.X)
	case *syntax.SpreadExpr:
		lf.walkExpr(n.X)
	case *syntax.InterpExpr:
		for _, ex := range n.Exprs {
			lf.walkExpr(ex)
		}
	case *syntax.CoalesceExpr:
		lf.walkExpr(n.X)
		lf.walkExpr(n.Y)
	case *syntax.OptSelectExpr:
		lf.walkExpr(n.X)
	case *syntax.FieldProjExpr:
		lf.walkExpr(n.X)
	case *syntax.TupleLit:
		for _, el := range n.Elems {
			lf.walkExpr(el)
		}
	case *syntax.SwitchExpr:
		saved := lf.scope
		lf.scope = newCoverScope(saved)
		defer func() { lf.scope = saved }()
		if n.Init != nil {
			lf.walkStmt(n.Init)
		}
		if n.Tag != nil {
			lf.walkSwitchTag(n.Tag)
		}
		switchScope := lf.scope
		for _, arm := range n.Arms {
			if arm.Cases != nil {
				lf.walkExpr(arm.Cases)
			}
			lf.scope = newCoverScope(switchScope)
			if tsg, ok := n.Tag.(*syntax.TypeSwitchGuard); ok && tsg.Lhs != nil && tsg.Lhs.Value != "_" {
				lf.scope.bind(tsg.Lhs.Value, coverBinding{kind: coverBindOther})
			}
			lf.walkExpr(arm.Body)
			lf.scope = switchScope
		}
	case *syntax.ArrayType:
		if n.Len != nil {
			lf.walkExpr(n.Len)
		}
		lf.walkTypeDefaults(n.Elem)
	case *syntax.StructType, *syntax.SliceType, *syntax.DotsType, *syntax.MapType,
		*syntax.ChanType, *syntax.FuncType, *syntax.InterfaceType, *syntax.OptionType,
		*syntax.ConstType, *syntax.TupleType, *syntax.PropertyType, *syntax.AssertedStruct,
		*syntax.FieldDefault:
		lf.walkTypeDefaults(n)
	}
}

func (lf *coverWalker) walkFuncLitOrBlockLambda(pos syntax.Pos, body *syntax.BlockStmt) {
	if body == nil {
		return
	}
	if lf.h.InFuncScope != nil && lf.h.InFuncScope() {
		lf.walkBlock(body)
		return
	}
	fname := fmt.Sprintf("func.L%d.C%d", pos.Line(), pos.Col())
	if lf.h.PreFunc != nil {
		lf.h.PreFunc()
	}
	if lf.h.Granularity != "perfunc" {
		lf.walkBlock(body)
	}
	if lf.h.PostFunc != nil {
		lf.h.PostFunc(lf.posOffset(pos), fname, true, lf.posOffset(body.Pos()))
	}
}

func (lf *coverWalker) addCounters(posOff, insertOff, blockEndOff int, list []syntax.Stmt, extendToClosingBrace bool) {
	if len(list) == 0 {
		r := lf.codeRanges(insertOff, blockEndOff)[0]
		lf.h.Insert(r.posOff, lf.h.NewCounter(r.posOff, r.endOff, 0)+";")
		return
	}
	list = append([]syntax.Stmt(nil), list...)
	for {
		var last int
		endOff := blockEndOff
		for last = 0; last < len(list); last++ {
			stmt := list[last]
			endOff = lf.statementBoundaryOffset(stmt)
			if lf.endsBasicBlock(stmt) {
				if label, isLabel := stmt.(*syntax.LabeledStmt); isLabel && !lf.isControl(label.Stmt) {
					empty := &syntax.EmptyStmt{}
					empty.SetPos(syntax.StartPos(label.Stmt))
					newLabel := *label
					newLabel.Stmt = empty
					endOff = lf.stmtStartOffset(label)
					list[last] = &newLabel
					list = append(list, nil)
					copy(list[last+1:], list[last:])
					list[last+1] = label.Stmt
				}
				last++
				extendToClosingBrace = false
				break
			}
		}
		if extendToClosingBrace {
			endOff = blockEndOff
		}
		if posOff != endOff {
			ranges := lf.codeRanges(posOff, endOff)
			for i, r := range lf.mergeRangesWithinStatements(ranges, list[:last]) {
				ins := r.posOff
				if i == 0 {
					ins = insertOff
				}
				lf.h.Insert(ins, lf.h.NewCounter(r.posOff, r.endOff, r.numStmt)+";")
			}
		}
		list = list[last:]
		if len(list) == 0 {
			break
		}
		posOff = lf.stmtStartOffset(list[0])
		insertOff = posOff
	}
}

func (lf *coverWalker) codeRanges(startOffset, endOffset int) []coverRange {
	if endOffset < startOffset {
		endOffset = startOffset
	}
	src := lf.masked[startOffset:endOffset]
	scanFile := token.NewFileSet().AddFile("", -1, len(src))

	var s scanner.Scanner
	s.Init(scanFile, src, func(token.Position, string) {}, 0)

	var ranges []coverRange
	var codeStart int
	prevEndLine := 0

	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.LBRACE || tok == token.RBRACE {
			continue
		}
		if tok == token.SEMICOLON && lit == "\n" {
			continue
		}

		startLine := scanFile.PositionFor(pos, false).Line
		endLine := startLine
		if tok == token.STRING {
			endLine = scanFile.PositionFor(pos+token.Pos(len(lit)), false).Line
		}

		if prevEndLine == 0 {
			codeStart = startOffset + scanFile.Offset(pos)
		} else if startLine > prevEndLine+1 {
			codeEnd := startOffset + scanFile.Offset(scanFile.LineStart(prevEndLine+1))
			ranges = append(ranges, coverRange{posOff: codeStart, endOff: codeEnd})
			codeStart = startOffset + scanFile.Offset(pos)
		}

		if endLine > prevEndLine {
			prevEndLine = endLine
		}
	}

	if prevEndLine > 0 {
		if prevEndLine < scanFile.LineCount() {
			codeEnd := startOffset + scanFile.Offset(scanFile.LineStart(prevEndLine+1))
			ranges = append(ranges, coverRange{posOff: codeStart, endOff: codeEnd})
		} else {
			ranges = append(ranges, coverRange{posOff: codeStart, endOff: endOffset})
		}
	}
	if len(ranges) == 0 {
		return []coverRange{{posOff: startOffset, endOff: startOffset}}
	}
	return ranges
}

func (lf *coverWalker) insideStatement(off int, stmts []syntax.Stmt) bool {
	i, _ := slices.BinarySearchFunc(stmts, off, func(s syntax.Stmt, p int) int {
		return cmp.Compare(lf.stmtStartOffset(s), p)
	})
	return i > 0 && off < lf.stmtEndOffset(stmts[i-1])
}

func (lf *coverWalker) mergeRangesWithinStatements(ranges []coverRange, stmts []syntax.Stmt) []coverRangeStmts {
	merged := make([]coverRangeStmts, 0, len(ranges))
	for _, r := range ranges {
		first, _ := slices.BinarySearchFunc(stmts, r.posOff, func(s syntax.Stmt, p int) int {
			return cmp.Compare(lf.stmtStartOffset(s), p)
		})
		last, _ := slices.BinarySearchFunc(stmts, r.endOff, func(s syntax.Stmt, p int) int {
			return cmp.Compare(lf.stmtStartOffset(s), p)
		})
		numStmt := last - first

		if len(merged) > 0 && lf.insideStatement(r.posOff, stmts) {
			prev := &merged[len(merged)-1]
			prev.endOff = r.endOff
			prev.numStmt += numStmt
		} else {
			merged = append(merged, coverRangeStmts{coverRange: r, numStmt: numStmt})
		}
	}
	return merged
}

func (lf *coverWalker) statementBoundaryOffset(s syntax.Stmt) int {
	switch s := s.(type) {
	case *syntax.BlockStmt:
		return lf.posOffset(s.Pos())
	case *syntax.GroupStmt:
		return lf.posOffset(s.Body.Pos())
	case *syntax.GroupChild:
		return lf.posOffset(s.Body.Pos())
	case *syntax.IfStmt:
		if found, pos := hasLogosBlockLiteral(s.Init); found {
			return lf.posOffset(pos)
		}
		if found, pos := hasLogosBlockLiteral(s.Cond); found {
			return lf.posOffset(pos)
		}
		return lf.posOffset(s.Then.Pos())
	case *syntax.ConstIfStmt:
		return lf.posOffset(s.Then.Pos())
	case *syntax.ForStmt:
		if rc, ok := s.Init.(*syntax.RangeClause); ok {
			if found, pos := hasLogosBlockLiteral(rc.X); found {
				return lf.posOffset(pos)
			}
			return lf.posOffset(s.Body.Pos())
		}
		if found, pos := hasLogosBlockLiteral(s.Init); found {
			return lf.posOffset(pos)
		}
		if found, pos := hasLogosBlockLiteral(s.Cond); found {
			return lf.posOffset(pos)
		}
		if found, pos := hasLogosBlockLiteral(s.Post); found {
			return lf.posOffset(pos)
		}
		return lf.posOffset(s.Body.Pos())
	case *syntax.ConstForStmt:
		if found, pos := hasLogosBlockLiteral(s.Range); found {
			return lf.posOffset(pos)
		}
		return lf.posOffset(s.Body.Pos())
	case *syntax.LabeledStmt:
		return lf.statementBoundaryOffset(s.Stmt)
	case *syntax.SwitchStmt:
		if found, pos := hasLogosBlockLiteral(s.Init); found {
			return lf.posOffset(pos)
		}
		if found, pos := hasLogosBlockLiteral(s.Tag); found {
			return lf.posOffset(pos)
		}
		return lf.findText(lf.posOffset(s.Pos()), "{")
	case *syntax.ConstSwitchStmt:
		return lf.posOffset(s.Lbrace)
	case *syntax.SelectStmt:
		return lf.findText(lf.posOffset(s.Pos()), "{")
	}
	if found, pos := hasLogosBlockLiteral(s); found {
		return lf.posOffset(pos)
	}
	return lf.stmtEndOffset(s)
}

func (lf *coverWalker) stmtEndOffset(s syntax.Stmt) int {
	switch n := s.(type) {
	case *syntax.EmptyStmt:
		return lf.posOffset(n.Pos())
	case *syntax.BlockStmt, *syntax.IfStmt, *syntax.ForStmt, *syntax.SwitchStmt, *syntax.SelectStmt,
		*syntax.GroupStmt, *syntax.GroupChild, *syntax.ConstForStmt:
		return lf.posOffset(syntax.EndPos(n)) + 1
	case *syntax.ConstIfStmt, *syntax.ConstSwitchStmt:
		return lf.posOffset(syntax.EndPos(n))
	case *syntax.LabeledStmt:
		return lf.stmtEndOffset(n.Stmt)
	default:
		startOff := lf.stmtStartOffset(s)
		endOff := lf.scanStmtEnd(startOff)
		if astEnd := lf.posOffset(syntax.EndPos(s)); astEnd > endOff {
			endOff = astEnd
		}
		return endOff
	}
}

func (lf *coverWalker) scanStmtEnd(startOff int) int {
	if startOff >= len(lf.masked) {
		return len(lf.masked)
	}
	seg := lf.masked[startOff:]
	scanFile := token.NewFileSet().AddFile("", -1, len(seg))
	var s scanner.Scanner
	s.Init(scanFile, seg, func(token.Position, string) {}, 0)

	parenDepth, brackDepth, braceDepth := 0, 0, 0
	lastTokEnd := startOff
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return lastTokEnd
		}
		off := scanFile.Offset(pos)
		switch tok {
		case token.LPAREN:
			parenDepth++
			lastTokEnd = startOff + off + 1
		case token.RPAREN:
			if parenDepth > 0 {
				parenDepth--
			}
			lastTokEnd = startOff + off + 1
		case token.LBRACK:
			brackDepth++
			lastTokEnd = startOff + off + 1
		case token.RBRACK:
			if brackDepth > 0 {
				brackDepth--
			}
			lastTokEnd = startOff + off + 1
		case token.LBRACE:
			braceDepth++
			lastTokEnd = startOff + off + 1
		case token.RBRACE:
			if braceDepth == 0 && parenDepth == 0 && brackDepth == 0 {
				return lastTokEnd
			}
			if braceDepth > 0 {
				braceDepth--
			}
			lastTokEnd = startOff + off + 1
		case token.SEMICOLON:
			if parenDepth == 0 && brackDepth == 0 && braceDepth == 0 {
				return lastTokEnd
			}
			if lit != "\n" {
				lastTokEnd = startOff + off + 1
			}
		default:
			lastTokEnd = startOff + coverTokenEnd(seg, off, tok, lit)
		}
	}
}

func coverTokenEnd(seg []byte, off int, kind token.Token, lit string) int {
	switch {
	case kind == token.STRING && len(lit) > 0 && lit[0] == '`':
		if i := bytes.IndexByte(seg[off+1:], '`'); i >= 0 {
			return off + 1 + i + 1
		}
		return len(seg)
	case lit != "":
		return off + len(lit)
	default:
		s := kind.String()
		if off+len(s) <= len(seg) {
			return off + len(s)
		}
		return off + 1
	}
}

func (lf *coverWalker) endsBasicBlock(s syntax.Stmt) bool {
	switch s := s.(type) {
	case *syntax.BlockStmt, *syntax.BranchStmt, *syntax.ForStmt, *syntax.IfStmt,
		*syntax.LabeledStmt, *syntax.SwitchStmt, *syntax.SelectStmt,
		*syntax.GroupStmt, *syntax.GroupChild, *syntax.ConstIfStmt,
		*syntax.ConstForStmt, *syntax.ConstSwitchStmt, *syntax.YieldStmt:
		return true
	case *syntax.ExprStmt:
		if call, ok := s.X.(*syntax.CallExpr); ok {
			if ident, ok := call.Fun.(*syntax.Name); ok && ident.Value == "panic" && len(call.ArgList) == 1 {
				return true
			}
		}
	}
	if hasImmediateTryExpr(s) {
		return true
	}
	found, _ := hasLogosBlockLiteral(s)
	return found
}

func (lf *coverWalker) isControl(s syntax.Stmt) bool {
	switch s.(type) {
	case *syntax.ForStmt, *syntax.SwitchStmt, *syntax.SelectStmt, *syntax.ConstForStmt, *syntax.ConstSwitchStmt:
		return true
	}
	return false
}

func hasLogosBlockLiteral(n syntax.Node) (bool, syntax.Pos) {
	if n == nil {
		return false, syntax.Pos{}
	}
	var found bool
	var pos syntax.Pos
	syntax.Inspect(n, func(cur syntax.Node) bool {
		if found || cur == nil {
			return false
		}
		switch fn := cur.(type) {
		case *syntax.FuncLit:
			if fn.Body != nil {
				found = true
				pos = fn.Body.Pos()
				return false
			}
		case *syntax.LambdaExpr:
			if body, ok := fn.Body.(*syntax.BlockStmt); ok && body != nil {
				found = true
				pos = body.Pos()
				return false
			}
		}
		return true
	})
	return found, pos
}

func hasImmediateTryExpr(s syntax.Stmt) bool {
	switch n := s.(type) {
	case nil:
		return false
	case *syntax.CallStmt:
		return hasImmediateTryInDeferredCall(n.Call)
	case *syntax.ErrdeferStmt:
		return hasImmediateTryInDeferredCall(n.Call)
	case *syntax.ScopeDeferStmt:
		return hasImmediateTryInDeferredCall(n.Call)
	}
	return hasImmediateTryNode(s)
}

func hasImmediateTryInDeferredCall(e syntax.Expr) bool {
	for {
		t, ok := syntax.Unparen(e).(*syntax.TryExpr)
		if !ok {
			break
		}
		e = t.X
	}
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return false
	}
	if hasImmediateTryNode(call.Fun) {
		return true
	}
	for _, arg := range call.ArgList {
		if hasImmediateTryNode(arg) {
			return true
		}
	}
	return false
}

func hasImmediateTryNode(n syntax.Node) bool {
	found := false
	syntax.Inspect(n, func(cur syntax.Node) bool {
		if found || cur == nil {
			return false
		}
		switch cur := cur.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr, *syntax.GroupStmt, *syntax.GroupChild:
			return false
		case *syntax.CallExpr:
			if coverChainCallTry(cur) {
				found = true
				return false
			}
		case *syntax.TryExpr:
			found = true
			return false
		}
		return true
	})
	return found
}

func coverChainCallTry(call *syntax.CallExpr) bool {
	sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
	if !ok || sel.Sel == nil || !coverChainMethod(sel.Sel.Value) {
		return false
	}
	for _, arg := range call.ArgList {
		if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok && coverLambdaTry(lam) {
			return true
		}
	}
	return false
}

func coverChainMethod(name string) bool {
	switch name {
	case "filter", "map", "find", "any", "all", "sortBy", "first", "last", "get", "take", "drop", "sum", "count":
		return true
	}
	return false
}

func coverLambdaTry(lam *syntax.LambdaExpr) bool {
	if block, ok := lam.Body.(*syntax.BlockStmt); ok {
		found := false
		syntax.Inspect(block, func(cur syntax.Node) bool {
			if found || cur == nil {
				return false
			}
			switch cur.(type) {
			case *syntax.FuncLit, *syntax.LambdaExpr:
				return false
			case *syntax.TryExpr:
				found = true
				return false
			}
			return true
		})
		return found
	}
	if body, ok := lam.Body.(syntax.Expr); ok {
		_, ok = syntax.Unparen(body).(*syntax.TryExpr)
		return ok
	}
	return false
}

func (lf *coverWalker) findText(startOff int, text string) int {
	b := []byte(text)
	s := lf.masked
	for i := startOff; i < len(s); {
		if bytes.HasPrefix(s[i:], b) {
			return i
		}
		switch s[i] {
		case '"', '\'', '`':
			i = coverGoLitEnd(s, i)
		case '/':
			if i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '*') {
				i = coverCommentEnd(s, i)
			} else {
				i++
			}
		default:
			i++
		}
	}
	return -1
}

func maskLogosForGoScanner(seg []byte) []byte {
	var out []byte
	ensureCopy := func() {
		if out == nil {
			out = append([]byte(nil), seg...)
		}
	}
	for i := 0; i < len(seg); i++ {
		if i+1 < len(seg) && seg[i] == '$' && (seg[i+1] == '"' || seg[i+1] == '`') {
			end := coverInterpLitEnd(seg, i+1)
			ensureCopy()
			maskCoverInterpLiteral(out, seg, i, end)
			i = end - 1
			continue
		}
		if i+1 < len(seg) && seg[i] == '?' && seg[i+1] == '?' {
			ensureCopy()
			out[i] = '|'
			out[i+1] = '|'
			i++
			continue
		}
		switch seg[i] {
		case '"', '\'', '`':
			i = coverGoLitEnd(seg, i) - 1
		case '/':
			if i+1 < len(seg) && (seg[i+1] == '/' || seg[i+1] == '*') {
				i = coverCommentEnd(seg, i) - 1
			}
		}
	}
	if out == nil {
		return seg
	}
	return out
}

func maskCoverInterpLiteral(out, seg []byte, start, end int) {
	if end-start < 3 || seg[end-1] != seg[start+1] {
		for i := start; i < end; i++ {
			maskCoverByte(out, i)
		}
		return
	}
	quoted := seg[start+1]
	out[start] = '('
	maskCoverByte(out, start+1)
	out[end-1] = ')'
	if start+2 >= end-1 {
		return
	}
	for i := start + 2; i < end-1; {
		if quoted != '`' && seg[i] == '\\' {
			maskCoverByte(out, i)
			i++
			if i < end-1 {
				maskCoverByte(out, i)
				i++
			}
			continue
		}
		if seg[i] == '{' && i+1 < end-1 && seg[i+1] == '{' {
			maskCoverByte(out, i)
			maskCoverByte(out, i+1)
			i += 2
			continue
		}
		if seg[i] == '}' && i+1 < end-1 && seg[i+1] == '}' {
			maskCoverByte(out, i)
			maskCoverByte(out, i+1)
			i += 2
			continue
		}
		if seg[i] != '{' {
			maskCoverByte(out, i)
			i++
			continue
		}
		exprEnd := coverInterpExprEnd(seg, i, end)
		if exprEnd <= i+1 {
			maskCoverByte(out, i)
			i++
			continue
		}
		out[i] = '('
		out[exprEnd-1] = ')'
		copy(out[i+1:exprEnd-1], maskLogosForGoScanner(seg[i+1:exprEnd-1]))
		i = exprEnd
	}
}

func coverInterpExprEnd(seg []byte, open, limit int) int {
	depth := 1
	for i := open + 1; i < limit; {
		if i+1 < limit && seg[i] == '$' && (seg[i+1] == '"' || seg[i+1] == '`') {
			i = coverInterpLitEnd(seg, i+1)
			continue
		}
		switch seg[i] {
		case '"', '\'', '`':
			i = coverGoLitEnd(seg, i)
		case '/':
			if i+1 < limit && (seg[i+1] == '/' || seg[i+1] == '*') {
				i = coverCommentEnd(seg, i)
			} else {
				i++
			}
		case '{':
			depth++
			i++
		case '}':
			depth--
			i++
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return -1
}

func maskCoverByte(out []byte, off int) {
	if out[off] != '\n' {
		out[off] = ' '
	}
}

func coverInterpLitEnd(seg []byte, off int) int {
	q := seg[off]
	depth := 0
	for i := off + 1; i < len(seg); {
		switch c := seg[i]; {
		case depth == 0 && c == '\\' && q != '`':
			i += 2
		case depth == 0 && c == q:
			return i + 1
		case depth == 0 && c == '{' && i+1 < len(seg) && seg[i+1] == '{':
			i += 2
		case depth == 0 && c == '}':
			i++
			if i < len(seg) && seg[i] == '}' {
				i++
			}
		case c == '{':
			depth++
			i++
		case depth > 0 && c == '}':
			depth--
			i++
		case depth > 0 && (c == '"' || c == '\'' || c == '`'):
			i = coverGoLitEnd(seg, i)
		case depth > 0 && c == '/':
			i = coverCommentEnd(seg, i)
		default:
			i++
		}
	}
	return len(seg)
}

func coverCommentEnd(seg []byte, off int) int {
	if off+1 >= len(seg) {
		return off + 1
	}
	switch seg[off+1] {
	case '/':
		for i := off + 2; i < len(seg); i++ {
			if seg[i] == '\n' {
				return i
			}
		}
		return len(seg)
	case '*':
		for i := off + 2; i+1 < len(seg); i++ {
			if seg[i] == '*' && seg[i+1] == '/' {
				return i + 2
			}
		}
		return len(seg)
	default:
		return off + 1
	}
}

func coverGoLitEnd(seg []byte, off int) int {
	q := seg[off]
	for i := off + 1; i < len(seg); {
		switch c := seg[i]; {
		case c == '\\' && q != '`':
			i += 2
		case c == q:
			return i + 1
		default:
			i++
		}
	}
	return len(seg)
}

func (lf *coverWalker) constBool(e syntax.Expr) (bool, bool) {
	v, ok := lf.constValueInScope(e, lf.scope, -1)
	if !ok || v.Kind() != constant.Bool {
		return false, false
	}
	return constant.BoolVal(v), true
}

func (lf *coverWalker) resolveConstBinding(b coverBinding) (constant.Value, bool) {
	if b.val != nil {
		return b.val, true
	}
	spec := b.constSpec
	if spec == nil {
		return nil, false
	}
	if spec.done {
		return spec.val, spec.val != nil
	}
	if lf.resolving[spec] {
		return nil, false
	}
	if lf.resolving == nil {
		lf.resolving = make(map[*coverConstSpec]bool)
	}
	lf.resolving[spec] = true
	val, ok := lf.constValueInScope(spec.expr, spec.scope, spec.iota)
	delete(lf.resolving, spec)
	spec.done = true
	if ok {
		spec.val = val
	}
	return spec.val, ok
}

func (lf *coverWalker) constValueInScope(e syntax.Expr, scope *coverScope, iotaVal int) (value constant.Value, ok bool) {
	defer func() {
		if recover() != nil {
			value = nil
			ok = false
		}
	}()
	switch n := e.(type) {
	case *syntax.Name:
		if scope != nil {
			if b, found := scope.lookup(n.Value); found {
				if b.kind == coverBindConst {
					return lf.resolveConstBinding(b)
				}
				return nil, false
			}
		}
		switch n.Value {
		case "true":
			return constant.MakeBool(true), true
		case "false":
			return constant.MakeBool(false), true
		case "iota":
			if iotaVal >= 0 {
				return constant.MakeInt64(int64(iotaVal)), true
			}
		}
	case *syntax.BasicLit:
		if n.Bad {
			return nil, false
		}
		var kind token.Token
		switch n.Kind {
		case syntax.IntLit:
			kind = token.INT
		case syntax.FloatLit:
			kind = token.FLOAT
		case syntax.ImagLit:
			kind = token.IMAG
		case syntax.RuneLit:
			kind = token.CHAR
		case syntax.StringLit:
			kind = token.STRING
		default:
			return nil, false
		}
		value := constant.MakeFromLiteral(n.Value, kind, 0)
		return value, value != nil && value.Kind() != constant.Unknown
	case *syntax.ParenExpr:
		return lf.constValueInScope(n.X, scope, iotaVal)
	case *syntax.CallExpr:
		if len(n.ArgList) == 1 && !n.HasDots {
			if id, ok := syntax.Unparen(n.Fun).(*syntax.Name); ok && id.Value == "bool" {
				if scope == nil || !scope.isBound("bool") {
					arg, ok := lf.constValueInScope(n.ArgList[0], scope, iotaVal)
					if ok && arg.Kind() == constant.Bool {
						return arg, true
					}
				}
			}
		}
	case *syntax.Operation:
		op, ok := coverConstToken(n.Op)
		if !ok {
			return nil, false
		}
		x, ok := lf.constValueInScope(n.X, scope, iotaVal)
		if !ok {
			return nil, false
		}
		if n.Y == nil {
			value := constant.UnaryOp(op, x, 0)
			return value, value != nil && value.Kind() != constant.Unknown
		}
		if n.Op == syntax.AndAnd || n.Op == syntax.OrOr {
			if x.Kind() != constant.Bool {
				return nil, false
			}
			xbool := constant.BoolVal(x)
			if n.Op == syntax.AndAnd && !xbool {
				return constant.MakeBool(false), true
			}
			if n.Op == syntax.OrOr && xbool {
				return constant.MakeBool(true), true
			}
		}
		y, ok := lf.constValueInScope(n.Y, scope, iotaVal)
		if !ok {
			return nil, false
		}
		switch n.Op {
		case syntax.Eql, syntax.Neq, syntax.Lss, syntax.Leq, syntax.Gtr, syntax.Geq:
			return constant.MakeBool(constant.Compare(x, op, y)), true
		case syntax.Shl, syntax.Shr:
			shift, ok := constant.Uint64Val(y)
			if !ok || uint64(uint(shift)) != shift {
				return nil, false
			}
			value := constant.Shift(x, op, uint(shift))
			return value, value != nil && value.Kind() != constant.Unknown
		}
		if (n.Op == syntax.Div || n.Op == syntax.Rem) && constant.Sign(y) == 0 {
			return nil, false
		}
		if n.Op == syntax.Div && x.Kind() == constant.Int && y.Kind() == constant.Int {
			op = token.QUO_ASSIGN
		}
		value := constant.BinaryOp(x, op, y)
		return value, value != nil && value.Kind() != constant.Unknown
	}
	return nil, false
}

func coverConstToken(op syntax.Operator) (token.Token, bool) {
	switch op {
	case syntax.Not:
		return token.NOT, true
	case syntax.OrOr:
		return token.LOR, true
	case syntax.AndAnd:
		return token.LAND, true
	case syntax.Eql:
		return token.EQL, true
	case syntax.Neq:
		return token.NEQ, true
	case syntax.Lss:
		return token.LSS, true
	case syntax.Leq:
		return token.LEQ, true
	case syntax.Gtr:
		return token.GTR, true
	case syntax.Geq:
		return token.GEQ, true
	case syntax.Add:
		return token.ADD, true
	case syntax.Sub:
		return token.SUB, true
	case syntax.Or:
		return token.OR, true
	case syntax.Xor:
		return token.XOR, true
	case syntax.Mul:
		return token.MUL, true
	case syntax.Div:
		return token.QUO, true
	case syntax.Rem:
		return token.REM, true
	case syntax.And:
		return token.AND, true
	case syntax.AndNot:
		return token.AND_NOT, true
	case syntax.Shl:
		return token.SHL, true
	case syntax.Shr:
		return token.SHR, true
	}
	return token.ILLEGAL, false
}

type coverTypeKind uint8

const (
	coverTypeBasic coverTypeKind = iota
	coverTypeNamed
	coverTypePtr
	coverTypeSlice
	coverTypeArray
	coverTypeMap
	coverTypeChan
	coverTypeFunc
	coverTypeStruct
	coverTypeEmptyIface
	coverTypeUnionIface
	coverTypeMethodIface
	coverTypeComparable
	coverTypeOption
	coverTypeConst
)

type coverStructField struct {
	name     string
	typ      *coverType
	tag      string
	embedded bool
}

type coverUnionTerm struct {
	typ   *coverType
	tilde bool
}

type coverType struct {
	kind     coverTypeKind
	basic    string
	decl     *syntax.TypeDecl
	args     []*coverType
	under    *coverType
	elem     *coverType
	key      *coverType
	arrayLen int64
	chanDir  syntax.ChanDir
	params   []*coverType
	results  []*coverType
	variadic bool
	fields   []coverStructField
	terms    []coverUnionTerm
	isError  bool
}

func (t *coverType) underlying() *coverType {
	if t != nil && t.kind == coverTypeNamed {
		return t.under
	}
	return t
}

func (t *coverType) isInterface() bool {
	u := t.underlying()
	if u == nil {
		return false
	}
	switch u.kind {
	case coverTypeEmptyIface, coverTypeUnionIface, coverTypeMethodIface, coverTypeComparable:
		return true
	}
	return false
}

func (t *coverType) cannotHaveMethods() bool {
	if t == nil {
		return false
	}
	switch t.kind {
	case coverTypeBasic, coverTypePtr, coverTypeSlice, coverTypeArray,
		coverTypeMap, coverTypeChan, coverTypeFunc, coverTypeOption:
		return true
	case coverTypeStruct:
		for _, f := range t.fields {
			if f.embedded {
				return false
			}
		}
		return true
	}
	return false
}

func universeCoverType(name string) (*coverType, bool) {
	switch name {
	case "byte":
		return &coverType{kind: coverTypeBasic, basic: "uint8"}, true
	case "rune":
		return &coverType{kind: coverTypeBasic, basic: "int32"}, true
	case "bool", "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "complex64", "complex128", "string":
		return &coverType{kind: coverTypeBasic, basic: name}, true
	case "any":
		return &coverType{kind: coverTypeEmptyIface}, true
	case "comparable":
		return &coverType{kind: coverTypeComparable}, true
	case "error":
		return &coverType{kind: coverTypeMethodIface, isError: true}, true
	}
	return nil, false
}

type coverNamedEntry struct {
	decl     *syntax.TypeDecl
	args     []*coverType
	instance *coverType
	done     bool
	valid    bool
}

type coverTypeResolver struct {
	lf           *coverWalker
	named        []coverNamedEntry
	visitingDecl map[*syntax.TypeDecl]int
}

func (lf *coverWalker) liveConstSwitchCases(s *syntax.ConstSwitchStmt) []*syntax.ConstSwitchCase {
	r := &coverTypeResolver{lf: lf}
	tag, ok := r.resolve(s.Targ, lf.scope)
	if !ok || tag == nil {
		return s.Cases
	}
	var live []*syntax.ConstSwitchCase
	for _, c := range s.Cases {
		if c.Default {
			live = append(live, c)
			break
		}
		anyMatch := false
		anyUnknown := false
		for _, elem := range c.Elems {
			match, known := r.elemMatches(tag, elem, lf.scope)
			if !known {
				anyUnknown = true
				continue
			}
			if match {
				anyMatch = true
				break
			}
		}
		if anyMatch {
			live = append(live, c)
			break
		}
		if anyUnknown {
			live = append(live, c)
		}
	}
	return live
}

func (r *coverTypeResolver) elemMatches(tag *coverType, elem syntax.ConstSwitchCaseElem, scope *coverScope) (match, known bool) {
	typ, ok := r.resolve(elem.Type, scope)
	if !ok || typ == nil {
		return false, false
	}
	if elem.Tilde {
		u := typ.underlying()
		if u == nil {
			return false, false
		}
		switch u.kind {
		case coverTypeBasic, coverTypeSlice, coverTypeMap:
			return coverTypesIdentical(tag.underlying(), u), true
		default:
			return false, false
		}
	}
	u := typ.underlying()
	if u == nil {
		return false, false
	}
	switch u.kind {
	case coverTypeEmptyIface:
		return true, true
	case coverTypeUnionIface:
		if tag.isInterface() {
			return false, false
		}
		for _, term := range u.terms {
			if term.tilde {
				if coverTypesIdentical(tag.underlying(), term.typ.underlying()) {
					return true, true
				}
			} else if coverTypesIdentical(tag, term.typ) {
				return true, true
			}
		}
		return false, true
	case coverTypeMethodIface:
		if tag.kind == coverTypeMethodIface && tag.isError && typ.kind == coverTypeMethodIface && typ.isError {
			return true, true
		}
		if tag.cannotHaveMethods() {
			return false, true
		}
		return false, false
	case coverTypeComparable:
		if tag.kind == coverTypeComparable && typ.kind == coverTypeComparable {
			return true, true
		}
		return false, false
	default:
		return coverTypesIdentical(typ, tag), true
	}
}

func (r *coverTypeResolver) resolve(e syntax.Expr, scope *coverScope) (*coverType, bool) {
	if e == nil {
		return nil, false
	}
	switch n := e.(type) {
	case *syntax.ParenExpr:
		return r.resolve(n.X, scope)
	case *syntax.Name:
		if scope != nil {
			if b, found := scope.lookup(n.Value); found {
				if b.kind != coverBindType || b.typ == nil || b.typ.param {
					return nil, false
				}
				if b.typ.resolved != nil {
					return b.typ.resolved, true
				}
				return r.resolveTypeDecl(b.typ, nil)
			}
		}
		return universeCoverType(n.Value)
	case *syntax.IndexExpr:
		id, ok := syntax.Unparen(n.X).(*syntax.Name)
		if !ok || scope == nil {
			return nil, false
		}
		b, found := scope.lookup(id.Value)
		if !found || b.kind != coverBindType || b.typ == nil || b.typ.param || b.typ.resolved != nil {
			return nil, false
		}
		rawArgs := coverUnpackListExpr(n.Index)
		if len(rawArgs) == 0 {
			return nil, false
		}
		args := make([]*coverType, len(rawArgs))
		for i, raw := range rawArgs {
			arg, ok := r.resolve(raw, scope)
			if !ok {
				return nil, false
			}
			args[i] = arg
		}
		return r.resolveTypeDecl(b.typ, args)
	case *syntax.Operation:
		if n.Op == syntax.Mul && n.Y == nil {
			elem, ok := r.resolve(n.X, scope)
			if !ok {
				return nil, false
			}
			return &coverType{kind: coverTypePtr, elem: elem}, true
		}
		return nil, false
	case *syntax.SliceType:
		elem, ok := r.resolve(n.Elem, scope)
		if !ok {
			return nil, false
		}
		return &coverType{kind: coverTypeSlice, elem: elem}, true
	case *syntax.ArrayType:
		if n.Len == nil {
			return nil, false
		}
		lv, ok := r.lf.constValueInScope(n.Len, scope, -1)
		if !ok || lv.Kind() != constant.Int {
			return nil, false
		}
		nlen, ok := constant.Int64Val(lv)
		if !ok || nlen < 0 {
			return nil, false
		}
		elem, ok := r.resolve(n.Elem, scope)
		if !ok {
			return nil, false
		}
		return &coverType{kind: coverTypeArray, arrayLen: nlen, elem: elem}, true
	case *syntax.MapType:
		k, ok := r.resolve(n.Key, scope)
		if !ok {
			return nil, false
		}
		v, ok := r.resolve(n.Value, scope)
		if !ok {
			return nil, false
		}
		return &coverType{kind: coverTypeMap, key: k, elem: v}, true
	case *syntax.ChanType:
		elem, ok := r.resolve(n.Elem, scope)
		if !ok {
			return nil, false
		}
		return &coverType{kind: coverTypeChan, chanDir: n.Dir, elem: elem}, true
	case *syntax.OptionType:
		elem, ok := r.resolve(n.Elem, scope)
		if !ok {
			return nil, false
		}
		return &coverType{kind: coverTypeOption, elem: elem}, true
	case *syntax.ConstType:
		elem, ok := r.resolve(n.Elem, scope)
		if !ok {
			return nil, false
		}
		if elem.kind == coverTypeConst {
			return elem, true
		}
		return &coverType{kind: coverTypeConst, elem: elem}, true
	case *syntax.TupleType:
		if len(n.Fields) < 2 {
			return nil, false
		}
		fields := make([]coverStructField, len(n.Fields))
		for i, f := range n.Fields {
			ft, ok := r.resolve(f.Type, scope)
			if !ok {
				return nil, false
			}
			fname := "T_" + strconv.Itoa(i)
			if f.Name != nil && f.Name.Value != "" {
				fname = "T_" + f.Name.Value
			}
			fields[i] = coverStructField{name: fname, typ: ft}
		}
		return &coverType{kind: coverTypeStruct, fields: fields}, true
	case *syntax.FuncType:
		params := make([]*coverType, len(n.ParamList))
		variadic := false
		for i, p := range n.ParamList {
			if dots, ok := p.Type.(*syntax.DotsType); ok {
				if i != len(n.ParamList)-1 {
					return nil, false
				}
				elem, ok := r.resolve(dots.Elem, scope)
				if !ok {
					return nil, false
				}
				params[i] = &coverType{kind: coverTypeSlice, elem: elem}
				variadic = true
				continue
			}
			pt, ok := r.resolve(p.Type, scope)
			if !ok {
				return nil, false
			}
			params[i] = pt
		}
		results := make([]*coverType, len(n.ResultList))
		for i, res := range n.ResultList {
			rt, ok := r.resolve(res.Type, scope)
			if !ok {
				return nil, false
			}
			results[i] = rt
		}
		return &coverType{kind: coverTypeFunc, params: params, results: results, variadic: variadic}, true
	case *syntax.StructType:
		fields := make([]coverStructField, len(n.FieldList))
		for i, f := range n.FieldList {
			ftExpr := f.Type
			if fd, ok := ftExpr.(*syntax.FieldDefault); ok {
				ftExpr = fd.Type
			}
			ft, ok := r.resolve(ftExpr, scope)
			if !ok {
				return nil, false
			}
			var fname string
			embedded := false
			if f.Name != nil {
				fname = f.Name.Value
			} else {
				embedded = true
				fname, ok = coverEmbeddedFieldName(ftExpr)
				if !ok {
					return nil, false
				}
			}
			var tag string
			if i < len(n.TagList) && n.TagList[i] != nil {
				if n.TagList[i].Bad {
					return nil, false
				}
				tv := constant.MakeFromLiteral(n.TagList[i].Value, token.STRING, 0)
				if tv == nil || tv.Kind() != constant.String {
					return nil, false
				}
				tag = constant.StringVal(tv)
			}
			fields[i] = coverStructField{name: fname, typ: ft, tag: tag, embedded: embedded}
		}
		return &coverType{kind: coverTypeStruct, fields: fields}, true
	case *syntax.AssertedStruct:
		return r.resolve(n.Struct, scope)
	case *syntax.InterfaceType:
		if len(n.MethodList) == 0 {
			return &coverType{kind: coverTypeEmptyIface}, true
		}
		hasMethod := false
		hasEmbed := false
		for _, m := range n.MethodList {
			if m.Name != nil {
				hasMethod = true
			} else {
				hasEmbed = true
			}
		}
		if hasMethod && !hasEmbed {
			return &coverType{kind: coverTypeMethodIface}, true
		}
		if !hasMethod && len(n.MethodList) == 1 {
			terms, ok := r.resolveUnionTerms(n.MethodList[0].Type, scope)
			if !ok || len(terms) == 0 {
				return nil, false
			}
			if len(terms) == 1 && !terms[0].tilde && terms[0].typ.underlying().kind == coverTypeEmptyIface {
				return &coverType{kind: coverTypeEmptyIface}, true
			}
			return &coverType{kind: coverTypeUnionIface, terms: terms}, true
		}
		return nil, false
	}
	return nil, false
}

func (r *coverTypeResolver) resolveUnionTerms(e syntax.Expr, scope *coverScope) ([]coverUnionTerm, bool) {
	e = syntax.Unparen(e)
	if op, ok := e.(*syntax.Operation); ok {
		if op.Op == syntax.Or && op.Y != nil {
			left, ok := r.resolveUnionTerms(op.X, scope)
			if !ok {
				return nil, false
			}
			right, ok := r.resolveUnionTerms(op.Y, scope)
			if !ok {
				return nil, false
			}
			return append(left, right...), true
		}
		if op.Op == syntax.Tilde && op.Y == nil {
			t, ok := r.resolve(op.X, scope)
			if !ok || t == nil {
				return nil, false
			}
			switch t.kind {
			case coverTypeNamed, coverTypeEmptyIface, coverTypeUnionIface, coverTypeMethodIface, coverTypeComparable:
				return nil, false
			}
			return []coverUnionTerm{{typ: t, tilde: true}}, true
		}
	}
	t, ok := r.resolve(e, scope)
	if !ok || t == nil {
		return nil, false
	}
	u := t.underlying()
	if u == nil {
		return nil, false
	}
	switch u.kind {
	case coverTypeUnionIface:
		return append([]coverUnionTerm(nil), u.terms...), true
	case coverTypeMethodIface, coverTypeComparable:
		return nil, false
	}
	return []coverUnionTerm{{typ: t, tilde: false}}, true
}

func (r *coverTypeResolver) resolveTypeDecl(tb *coverTypeBinding, args []*coverType) (*coverType, bool) {
	if tb == nil || tb.param || tb.decl == nil {
		return nil, false
	}
	decl := tb.decl
	if len(args) != len(decl.TParamList) {
		return nil, false
	}
	rhsScope := tb.scope
	if len(decl.TParamList) > 0 {
		rhsScope = newCoverScope(tb.scope)
		for i, tp := range decl.TParamList {
			if tp.Name != nil && tp.Name.Value != "_" {
				rhsScope.bind(tp.Name.Value, coverBinding{
					kind: coverBindType,
					typ:  &coverTypeBinding{resolved: args[i]},
				})
			}
		}
	}
	if decl.Alias {
		if r.visitingDecl == nil {
			r.visitingDecl = make(map[*syntax.TypeDecl]int)
		}
		if r.visitingDecl[decl] > 16 {
			return nil, false
		}
		r.visitingDecl[decl]++
		t, ok := r.resolve(decl.Type, rhsScope)
		r.visitingDecl[decl]--
		return t, ok
	}
	for i := range r.named {
		entry := &r.named[i]
		if entry.decl == decl && coverTypeSlicesIdentical(entry.args, args, nil) {
			if entry.done && !entry.valid {
				return nil, false
			}
			return entry.instance, true
		}
	}
	inst := &coverType{kind: coverTypeNamed, decl: decl, args: args}
	idx := len(r.named)
	r.named = append(r.named, coverNamedEntry{decl: decl, args: args, instance: inst})
	under, ok := r.resolve(decl.Type, rhsScope)
	if !ok || under == nil || under == inst || under.underlying() == nil {
		r.named[idx].done = true
		r.named[idx].valid = false
		return nil, false
	}
	inst.under = under.underlying()
	r.named[idx].done = true
	r.named[idx].valid = true
	return inst, true
}

func coverEmbeddedFieldName(e syntax.Expr) (string, bool) {
	for {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.Operation:
			if x.Op == syntax.Mul && x.Y == nil {
				e = x.X
				continue
			}
			return "", false
		case *syntax.IndexExpr:
			e = x.X
		case *syntax.SelectorExpr:
			if x.Sel != nil && x.Sel.Value != "" {
				return x.Sel.Value, true
			}
			return "", false
		case *syntax.Name:
			if x.Value != "" {
				return x.Value, true
			}
			return "", false
		default:
			return "", false
		}
	}
}

func coverTypesIdentical(a, b *coverType) bool {
	return coverTypesIdenticalSeen(a, b, nil)
}

func coverTypeSlicesIdentical(a, b []*coverType, seen map[[2]*coverType]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !coverTypesIdenticalSeen(a[i], b[i], seen) {
			return false
		}
	}
	return true
}

func coverTypesIdenticalSeen(a, b *coverType, seen map[[2]*coverType]bool) bool {
	if a == b {
		return a != nil
	}
	if a == nil || b == nil || a.kind != b.kind {
		return false
	}
	pair := [2]*coverType{a, b}
	if seen[pair] {
		return true
	}
	mark := func() {
		if seen == nil {
			seen = make(map[[2]*coverType]bool)
		}
		seen[pair] = true
	}
	switch a.kind {
	case coverTypeBasic:
		return a.basic == b.basic
	case coverTypeNamed:
		if a.decl != b.decl {
			return false
		}
		mark()
		return coverTypeSlicesIdentical(a.args, b.args, seen)
	case coverTypeEmptyIface:
		return true
	case coverTypeComparable:
		return true
	case coverTypeMethodIface:
		return a.isError && b.isError
	case coverTypeUnionIface:
		if len(a.terms) != len(b.terms) {
			return false
		}
		mark()
		for i := range a.terms {
			if a.terms[i].tilde != b.terms[i].tilde || !coverTypesIdenticalSeen(a.terms[i].typ, b.terms[i].typ, seen) {
				return false
			}
		}
		return true
	case coverTypePtr, coverTypeSlice, coverTypeOption, coverTypeConst:
		mark()
		return coverTypesIdenticalSeen(a.elem, b.elem, seen)
	case coverTypeArray:
		mark()
		return a.arrayLen == b.arrayLen && coverTypesIdenticalSeen(a.elem, b.elem, seen)
	case coverTypeMap:
		mark()
		return coverTypesIdenticalSeen(a.key, b.key, seen) && coverTypesIdenticalSeen(a.elem, b.elem, seen)
	case coverTypeChan:
		mark()
		return a.chanDir == b.chanDir && coverTypesIdenticalSeen(a.elem, b.elem, seen)
	case coverTypeFunc:
		if a.variadic != b.variadic {
			return false
		}
		mark()
		return coverTypeSlicesIdentical(a.params, b.params, seen) && coverTypeSlicesIdentical(a.results, b.results, seen)
	case coverTypeStruct:
		if len(a.fields) != len(b.fields) {
			return false
		}
		mark()
		for i := range a.fields {
			af, bf := a.fields[i], b.fields[i]
			if af.name != bf.name || af.embedded != bf.embedded || af.tag != bf.tag {
				return false
			}
			if !coverTypesIdenticalSeen(af.typ, bf.typ, seen) {
				return false
			}
		}
		return true
	}
	return false
}
