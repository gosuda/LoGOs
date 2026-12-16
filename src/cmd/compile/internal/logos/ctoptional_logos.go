// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func (fl *fileLower) optMember(recv syntax.Expr, e *syntax.OptSelectExpr, name string) *syntax.SelectorExpr {
	info := fl.pkg.info
	selection := info.Selections[(*syntax.SelectorExpr)(e)]
	if selection == nil {
		return selOf(e.Pos(), recv, name)
	}
	member := at(&syntax.SelectorExpr{X: recv, Sel: e.Sel}, e.Pos())
	info.Selections[member] = selection
	if info.Types != nil {
		tv := info.Types[e.X]
		tv.Type = selection.Recv()
		info.Types[recv] = tv
	}
	if info.StoreTypesInSyntax {
		tv := syntax.TypeAndValue{Type: selection.Recv()}
		tv.SetIsValue()
		recv.SetTypeInfo(tv)
	}
	return member
}

func (fl *fileLower) optReceiverAddress(e *syntax.OptSelectExpr) bool {
	s := fl.pkg.info.Selections[(*syntax.SelectorExpr)(e)]
	if s == nil || s.Indirect() {
		return false
	}
	method, ok := s.Obj().(*types2.Func)
	if !ok || method.Signature().Recv() == nil {
		return false
	}
	_, ptr := types2.Unalias(method.Signature().Recv().Type()).(*types2.Pointer)
	return ptr
}

func (fl *fileLower) directOptMethod(sel *syntax.SelectorExpr, fn *types2.Func) bool {
	info := fl.pkg.info
	_, generic := info.LogosCtGenerics[fn.Origin()]
	return generic || info.LogosCtSiteKeys[sel.Sel] != "" || fn.Signature().TypeParams().Len() != 0
}

func (fl *fileLower) comptimeOptMethod(sel *syntax.SelectorExpr, fn *types2.Func) bool {
	info := fl.pkg.info
	if info.LogosCtGenerics[fn.Origin()].Decl != nil {
		return true
	}
	id := info.LogosCtSiteKeys[sel.Sel]
	return id != "" && ctInstByID(info, id) != nil
}

func (fl *fileLower) bindOptCallee(fun syntax.Expr, args []syntax.Expr, sig *types2.Signature) (syntax.Expr, *syntax.AssignStmt, string) {
	sel, ok := fun.(*syntax.SelectorExpr)
	if !ok {
		return fun, nil, ""
	}
	info := fl.pkg.info
	s := info.Selections[sel]
	if s == nil || s.Kind() != types2.MethodVal {
		return fun, nil, ""
	}
	fn := s.Obj().(*types2.Func)
	if fn.Signature().Recv() == nil || !fl.directOptMethod(sel, fn) {
		return fun, nil, ""
	}
	pos := sel.Pos()
	value, typ := sel.X, s.Recv()
	fields, eff, promoted := ctGroupRecvFields(typ, sel, info, fn.Origin())
	if promoted && !fl.comptimeOptMethod(sel, fn) {
		var method syntax.Expr
		value, method = fl.optPromotion(sel, fields, fn)
		if method != nil {
			if method == sel {
				method = fl.inferOptMethod(sel, args, sig)
			}
			tmp := fl.cswName("optfun")
			stmt := defineOf(pos, []syntax.Expr{nameOf(pos, tmp)}, []syntax.Expr{method})
			return nameOf(pos, tmp), stmt, ""
		}
	} else {
		if promoted {
			if base.LogosEject != "" && info.LogosCtSiteKeys[sel.Sel] != "" {
				fl.ejectMethodPath(sel, fields)
			}
			for _, field := range fields {
				value = selOf(pos, value, field.Name())
			}
			typ = eff
		}
		value = optReceiverValue(value, typ, fn)
	}
	tmp := fl.cswName("optrecv")
	sel.X = nameOf(pos, tmp)
	return fun, defineOf(pos, []syntax.Expr{nameOf(pos, tmp)}, []syntax.Expr{value}), tmp
}

// The guard owns the selection and any split of a sole multi-result
// argument. Neither a later tuple pass nor a group child may replay them.
type optCallGuard struct {
	cond      syntax.Expr
	test      string
	fun       syntax.Expr
	callee    string
	pre       []syntax.Stmt
	text      otext
	argsBound bool
}

func (fl *fileLower) optGuard(call *syntax.CallExpr, e *syntax.OptSelectExpr, opt *types2.Option, temp string) optCallGuard {
	pos := e.Pos()
	var g optCallGuard
	if types2.LogosOptionIsBare(opt.Elem) {
		g.cond, g.test = notNil(pos, nameOf(pos, temp)), temp+" != nil"
		g.fun, g.callee = fl.selectAccessBare(nameOf(pos, temp), e)
	} else {
		g.cond, g.test = selOf(pos, nameOf(pos, temp), "Present"), temp+".Present"
		g.fun, g.callee = fl.selectAccessPresent(nameOf(pos, temp), e)
	}
	if field, ok := fl.pkg.info.Uses[e.Sel].(*types2.Var); ok && fl.asOption(field.Type()) != nil {
		g.callee = temp + g.callee
		g.cond = at(&syntax.Operation{Op: syntax.AndAnd, X: g.cond, Y: selOf(pos, g.fun, "Present")}, pos)
		g.test += " && " + g.callee + ".Present"
		g.fun = selOf(pos, g.fun, "Value")
		g.callee += ".Value"
		g.captureCallee(fl)
		return g
	}
	fun, stmt, recv := fl.bindOptCallee(g.fun, call.ArgList, fl.optCallSig(e))
	if stmt == nil {
		g.callee = temp + g.callee
		return g
	}
	g.fun = fun
	g.pre = []syntax.Stmt{stmt}
	g.text = fl.optBindingText(stmt, g.pre)
	g.callee = renderExpr(g.fun)
	if id := fl.pkg.info.LogosCtSiteKeys[e.Sel]; id != "" && base.LogosEject != "" && fl.pkg.ctEjectNames()[id] != "" {
		g.callee = fl.ejectInstanceName(id, pos)
		fl.markEjectSite(e.Sel)
		recv += ", "
		fl.addFirst(fl.off(call.Pos())+1, recv)
	}
	return g
}

func (g *optCallGuard) captureCallee(fl *fileLower) {
	if len(g.pre) != 0 {
		return
	}
	pos := g.fun.Pos()
	tmp := fl.cswName("optfun")
	g.pre = []syntax.Stmt{defineOf(pos, []syntax.Expr{nameOf(pos, tmp)}, []syntax.Expr{g.fun})}
	g.text = gen(tmp + " := " + g.callee + "; ")
	g.fun, g.callee = nameOf(pos, tmp), tmp
}

func (g *optCallGuard) splitTuple(fl *fileLower, call *syntax.CallExpr, move func(span, string) otext, closure *groupClosure) {
	if len(call.ArgList) != 1 || call.HasDots {
		return
	}
	tup, ok := fl.optType(call.ArgList[0]).(*types2.Tuple)
	if !ok || tup.Len() < 2 {
		return
	}
	g.captureCallee(fl)
	sig := fl.optCallSig(syntax.Unparen(call.Fun).(*syntax.OptSelectExpr))
	split, ok := splitCall(fl.src, fl.off(call.Pos()))
	if !ok || len(split.args) != 1 {
		base.Fatalf("logos: cannot locate the multi-result argument at %s", call.Pos())
	}
	arg := call.ArgList[0]
	pos := arg.Pos()
	names := make([]string, tup.Len())
	uses := make([]string, tup.Len())
	args := make([]syntax.Expr, tup.Len())
	for i := range names {
		names[i] = fl.cswName("optarg")
		target := fl.paramTarget(sig.Params(), sig.Variadic(), false, tup.Len(), i)
		value, head, tail := fl.wrapParts(nameOf(pos, names[i]), tup.At(i).Type(), target, pos)
		args[i], uses[i] = value, head+names[i]+tail
	}
	stmt := defineOf(pos, tempNodes(pos, names), []syntax.Expr{arg})
	r := split.args[0]
	head, tail := fl.drainBoundaries(r)
	rhs := move(r, strings.Join(uses, ", "))
	g.text = cat(g.text, gen(closure.prefix(stmt)+strings.Join(names, ", ")+" := "), head, rhs, tail, gen("; "))
	g.pre = append(g.pre, stmt)
	g.argsBound = true
	call.ArgList = args
}

func (fc *funcLower) captureOptArgs(call *syntax.CallExpr, argsBound bool) ([]syntax.Stmt, string) {
	if argsBound {
		return nil, ""
	}
	fl := fc.fl
	split, ok := splitCall(fl.src, fl.off(call.Pos()))
	if !ok || len(split.args) != len(call.ArgList) {
		base.Fatalf("logos: cannot split the guarded call at %s", call.Pos())
	}
	var pre []syntax.Stmt
	var text strings.Builder
	var args []syntax.Expr
	for _, op := range fc.groupCallArgs(call, split) {
		args = append(args, groupUses(op)...)
		if len(op.names) == 0 {
			continue
		}
		stmts, decl := fc.groupBind(call.Pos(), op)
		pre = append(pre, stmts...)
		text.WriteString(decl)
		scanForLiterals(fl, op.expr)
	}
	call.ArgList = args
	return pre, text.String()
}
