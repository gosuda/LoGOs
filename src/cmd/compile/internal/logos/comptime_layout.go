// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"go/constant"
	"go/token"
	"strconv"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func cfCallSpan(ctx cfCtx, call *syntax.CallExpr) (int, int) {
	start := offAt(ctx.starts, syntax.StartPos(call))
	end := cfExactEnd(ctx, call.Fun)
	depth := 0
	scanSegment(ctx.buf.b, end, len(ctx.buf.b), func(t tok) bool {
		switch t.kind {
		case token.LPAREN:
			depth++
		case token.RPAREN:
			depth--
			if depth < 0 {
				return false
			}
			if depth == 0 {
				end = t.end
				return false
			}
		case token.COMMENT:
		default:
			return depth > 0
		}
		return true
	})
	return start, end
}

func isComptimeFoldableCallName(name string) bool {
	switch name {
	case "IsStruct", "IsArray", "IsInterface", "IsPointer", "IsSlice", "IsMap",
		"Len", "SizeOf", "AlignOf", "HasPointers", "HasUnexported",
		"TypeName", "TypeString", "PkgPath", "Comparable", "NumField":
		return true
	}
	return false
}

func isComptimeMetaCallName(name string) bool {
	switch name {
	case "TypeName", "TypeString", "PkgPath", "Comparable", "NumField":
		return true
	}
	return false
}

func (fl *fileLower) cfConstExprAndSpelling(pos syntax.Pos, v constant.Value) (syntax.Expr, string) {
	switch v.Kind() {
	case constant.Int:
		s := v.ExactString()
		return litOf(pos, s, syntax.IntLit), s
	case constant.String:
		s := strconv.Quote(constant.StringVal(v))
		return litOf(pos, s, syntax.StringLit), s
	case constant.Bool:
		b := constant.BoolVal(v)
		name := strconv.FormatBool(b)
		if fl.predeclaredBoolVisible(pos, name) {
			return nameOf(pos, name), name
		}
		op := syntax.Neq
		text := "(0 != 0)"
		if b {
			op = syntax.Eql
			text = "(0 == 0)"
		}
		zero := litOf(pos, "0", syntax.IntLit)
		return at(&syntax.ParenExpr{X: at(&syntax.Operation{Op: op, X: zero, Y: litOf(pos, "0", syntax.IntLit)}, pos)}, pos), text
	default:
		base.Fatalf("logos: unexpected comptime constant %v at %s", v, pos)
		return nil, ""
	}
}

func (fl *fileLower) predeclaredBoolVisible(pos syntax.Pos, name string) bool {
	want := types2.Universe.Lookup(name)
	if want == nil {
		return false
	}
	if scope := fl.sortedScopeAt(pos); scope != nil {
		obj := scope.LookupParent(name, pos)
		return obj == want
	}
	if fl.pkg != nil && fl.pkg.tpkg != nil && fl.pkg.tpkg.Scope().Lookup(name) != nil {
		return false
	}
	if fl.pkg != nil && fl.pkg.info != nil {
		for id := range fl.pkg.info.Defs {
			if id.Value == name {
				return false
			}
		}
	}
	return true
}

// lowerComptimeMeta lowers concrete compile-time metadata calls
// (TypeName, TypeString, PkgPath, Comparable, NumField) in non-generic
// declarations and expressions to plain Go constant literals and records
// their eject splices.
func (fl *fileLower) lowerComptimeMeta() {
	info := fl.pkg.info
	ctx := cfCtx{buf: fl.srcMap, starts: fl.start}
	var done map[*syntax.Name]bool
	var visit func(syntax.Node) bool
	visit = func(n syntax.Node) bool {
		if n == nil {
			return false
		}
		if st, ok := n.(syntax.Stmt); ok && info.LogosConstIfDead[st] {
			return false
		}
		switch n := n.(type) {
		case *syntax.FuncDecl:
			if fl.pkg.ctExp != nil {
				if def := fl.pkg.ctExp.byDecl[n]; def != nil && !def.forward {
					return false
				}
			}
		case *syntax.ConstIfStmt:
			if live, ok := cfLiveBranch(n, info); ok {
				if live != nil {
					syntax.Inspect(live, visit)
				}
				return false
			}
		case *syntax.CallExpr:
			name := cfComptimeCall(n, info)
			if !isComptimeMetaCallName(name) {
				return true
			}
			v, ok := typeConst(info, n)
			if !ok {
				return true
			}
			repl, text := fl.cfConstExprAndSpelling(n.Pos(), v)
			fl.stageReplacement(n, repl)
			s, e := cfCallSpan(ctx, n)
			fl.add(s, e, keepComments(fl.src, s, e, text))
			fun := syntax.Unparen(n.Fun)
			if idx, ok := fun.(*syntax.IndexExpr); ok {
				fun = idx.X
			}
			if sel, ok := fun.(*syntax.SelectorExpr); ok {
				if qn, ok := sel.X.(*syntax.Name); ok {
					if done == nil {
						done = make(map[*syntax.Name]bool)
					}
					done[qn] = true
				}
			}
			return false
		}
		return true
	}
	syntax.Inspect(fl.file, visit)
	if len(fl.stagedReplacements) > 0 {
		fl.flushOuterFirst()
		fl.dropComptimeImport(done)
	}
}
