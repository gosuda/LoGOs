// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"slices"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// This file lowers M3-S5 platform-pointer stores (SPEC T-202): every
// expression in info.LogosChecks held a platform pointer for a declared
// non-nil location, so it becomes _logos_rt.MustNonNil(expr, "<type>",
// &_logos_siteK), where "<type>" is the stored type's name as
// reflect.Type.String prints it, or "" when the type mentions a type
// parameter. The native tree gains a call node while the eject text
// gains an exact-span splice of the same call, preserving surrounding
// comments and formatting.

type platformJob struct {
	expr syntax.Expr
	span span
	set  func(syntax.Expr)
}

// lowerPlatform wraps every recorded platform store of this file.
func (fl *fileLower) lowerPlatform() {
	checks := fl.pkg.info.LogosChecks
	if len(checks) == 0 {
		return
	}
	var jobs []platformJob
	collect := func(e syntax.Expr, set func(syntax.Expr)) {
		if _, ok := checks[e]; !ok {
			return
		}
		sp, ok := fl.platformSpan(e)
		if !ok {
			return
		}
		jobs = append(jobs, platformJob{expr: e, span: sp, set: set})
	}
	collectList := func(list []syntax.Expr, set func(int, syntax.Expr)) {
		for i, e := range list {
			collect(e, func(n syntax.Expr) { set(i, n) })
		}
	}
	collectSingle := func(e syntax.Expr, set func(syntax.Expr)) {
		if l, ok := e.(*syntax.ListExpr); ok {
			collectList(l.ElemList, func(i int, n syntax.Expr) { l.ElemList[i] = n })
			return
		}
		collect(e, set)
	}
	syntax.Inspect(fl.file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.AssignStmt:
			collectSingle(n.Rhs, func(e syntax.Expr) { n.Rhs = e })
		case *syntax.VarDecl:
			collectSingle(n.Values, func(e syntax.Expr) { n.Values = e })
		case *syntax.TryExpr:
			call := syntax.Unparen(n.X)
			if _, ok := checks[call]; ok {
				jobs = append(jobs, platformJob{expr: call, span: span{start: fl.exprStart(n.X), end: fl.off(n.Pos())}, set: func(e syntax.Expr) { n.X = e }})
			}
		case *syntax.CallExpr:
			collectList(n.ArgList, func(i int, e syntax.Expr) { n.ArgList[i] = e })
		case *syntax.ReturnStmt:
			if n.Results != nil {
				collectSingle(n.Results, func(e syntax.Expr) { n.Results = e })
			}
		case *syntax.CompositeLit:
			for i, e := range n.ElemList {
				if kv, ok := e.(*syntax.KeyValueExpr); ok {
					collect(kv.Value, func(v syntax.Expr) { kv.Value = v })
					continue
				}
				collect(e, func(v syntax.Expr) { n.ElemList[i] = v })
			}
		case *syntax.SendStmt:
			collect(n.Value, func(e syntax.Expr) { n.Value = e })
		}
		return true
	})
	slices.SortStableFunc(jobs, func(a, b platformJob) int {
		if d := (a.span.end - a.span.start) - (b.span.end - b.span.start); d != 0 {
			return d
		}
		return a.span.start - b.span.start
	})
	for _, j := range jobs {
		pos := j.expr.Pos()
		site := fl.newSite(pos, pos.Line())
		if tuple, ok := fl.pkg.info.TypeOf(j.expr).(*types2.Tuple); ok {
			fl.wrapPlatformTuple(j, tuple, checks[j.expr], site)
			continue
		}
		inner := fl.lazyText(j.span)
		name := staticTypeNameLit(fl.pkg.info.TypeOf(j.expr))
		wrapped := callOf(pos, rtSel(pos, "MustNonNil"), []syntax.Expr{
			j.expr,
			litOf(pos, name, syntax.StringLit),
			at(&syntax.Operation{Op: syntax.And, X: nameOf(pos, site)}, pos),
		})
		j.set(wrapped)
		fl.wrapSpan[wrapped] = j.span
		fl.addT(j.span.start, j.span.end, cat(
			gen(rtAlias+".MustNonNil("), inner, gen(", "+name+", &"+site+")")))
	}
}

func (fl *fileLower) wrapPlatformTuple(j platformJob, tuple *types2.Tuple, check types2.LogosCheck, site string) {
	pos := j.expr.Pos()
	n := tuple.Len()
	results := make([]*syntax.Field, n)
	types := make([]string, n)
	names := make([]string, n)
	lhs := make([]syntax.Expr, n)
	values := make([]syntax.Expr, n)
	returns := make([]string, n)
	for i := range n {
		typ := types2.Default(tuple.At(i).Type())
		native, text, ok := fl.spellLoweredBoth(typ, pos)
		if !ok {
			base.Errorf("%s: logos: cannot name result type %s for non-nil store", pos.String(), typ)
			return
		}
		results[i] = at(&syntax.Field{Type: native}, pos)
		types[i] = text
		name := fmt.Sprintf("_logos_platform%d", i)
		names[i] = name
		lhs[i] = nameOf(pos, name)
		values[i] = nameOf(pos, name)
		returns[i] = name
		if target := platformResult(check, i); target != nil {
			label := staticTypeNameLit(target)
			values[i] = callOf(pos, rtSel(pos, "MustNonNil"), []syntax.Expr{
				values[i],
				litOf(pos, label, syntax.StringLit),
				addrOf(pos, nameOf(pos, site)),
			})
			returns[i] = rtAlias + ".MustNonNil(" + name + ", " + label + ", &" + site + ")"
		}
	}
	out := platformTupleCall(j.expr, results, lhs, values)
	j.set(out)
	fl.wrapSpan[out] = j.span
	fl.carryType(out, j.expr)
	fl.addT(j.span.start, j.span.end, cat(
		gen("func() ("+strings.Join(types, ", ")+") { "+strings.Join(names, ", ")+" := "),
		fl.lazyText(j.span),
		gen("; return "+strings.Join(returns, ", ")+" }()")))
}

func (w ctWalker) ctPlatformOperand(original, lowered syntax.Expr) syntax.Expr {
	fl := w.fl
	check, checked := fl.pkg.info.LogosChecks[original]
	if !checked {
		return lowered
	}
	if tuple, ok := fl.pkg.info.TypeOf(original).(*types2.Tuple); ok {
		return w.ctPlatformTuple(original.Pos(), lowered, tuple, check)
	}
	pos := original.Pos()
	return callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "MustNonNil"), []syntax.Expr{
		lowered,
		litOf(pos, staticTypeNameLit(fl.pkg.info.TypeOf(original)), syntax.StringLit),
		addrOf(pos, fl.ctTrySite(pos)),
	})
}

func (w ctWalker) ctPlatformTuple(pos syntax.Pos, lowered syntax.Expr, tuple *types2.Tuple, check types2.LogosCheck) syntax.Expr {
	fl := w.fl
	n := tuple.Len()
	results := make([]*syntax.Field, n)
	lhs := make([]syntax.Expr, n)
	values := make([]syntax.Expr, n)
	for i := range n {
		typ := types2.Default(tuple.At(i).Type())
		results[i] = at(&syntax.Field{Type: fl.ctTypeExpr(pos, typ)}, pos)
		name := w.nextArg()
		lhs[i] = nameOf(pos, name)
		values[i] = nameOf(pos, name)
		if target := platformResult(check, i); target != nil {
			values[i] = callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "MustNonNil"), []syntax.Expr{values[i], litOf(pos, staticTypeNameLit(target), syntax.StringLit), addrOf(pos, fl.ctTrySite(pos))})
		}
	}
	return platformTupleCall(lowered, results, lhs, values)
}

func platformTupleCall(expr syntax.Expr, results []*syntax.Field, lhs, values []syntax.Expr) syntax.Expr {
	pos := expr.Pos()
	sig := at(&syntax.FuncType{ResultList: results}, pos)
	body := blockOf(pos, []syntax.Stmt{
		defineOf(pos, lhs, []syntax.Expr{expr}),
		returnOf(pos, values),
	})
	return callOf(pos, at(&syntax.FuncLit{Type: sig, Body: body}, pos), nil)
}

func platformResult(check types2.LogosCheck, i int) types2.Type {
	if i == 0 && check.Target != nil {
		return check.Target
	}
	return check.Results[i]
}

// platformSpan resolves the exact source span of a recorded expression.
// The end is the expression's own end: the generic scanner stops before
// a depth-zero brace, so a for-post check cannot swallow the loop body.
func (fl *fileLower) platformSpan(e syntax.Expr) (span, bool) {
	if ws, ok := fl.wrapSpan[syntax.Unparen(e)]; ok {
		return ws, true
	}
	start := fl.exprStart(e)
	end := fl.exprEndOf(e)
	if end <= start {
		return span{}, false
	}
	return span{start: start, end: end}, true
}
