// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"slices"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

type ctTuplePlacement struct {
	list               *[]syntax.Stmt
	index              int
	block              *syntax.Stmt
	before             *string
	callbacksInsideOut []*syntax.CallExpr
}

func (p ctTuplePlacement) inline() bool {
	return p.list == nil && p.block == nil && p.before == nil
}

type ctTupleBindings map[syntax.Expr]*string

type ctTuplePrefixes []string

func (b ctTupleBindings) bind(first syntax.Expr, args []syntax.Expr) ctTuplePrefixes {
	prefixes := make(ctTuplePrefixes, len(args)+1)
	b[first] = &prefixes[0]
	for i, arg := range args {
		b[arg] = &prefixes[i+1]
	}
	return prefixes
}

func (p ctTuplePrefixes) at(i int) string {
	if p == nil {
		return ""
	}
	return p[i]
}

func (fl *fileLower) placeEjectTuples(sites []*ctMethodSite, parents map[syntax.Node]syntax.Node) {
	var bindings ctTupleBindings
	for _, s := range sites {
		if stmt, ok := parents[s.call].(*syntax.CallStmt); ok && stmt.Tok == syntax.Go {
			_, s.group = ctGoMethodRenderable(fl, s.call)
		}
		if s.tuple == nil || s.group {
			continue
		}
		if bindings == nil {
			bindings = make(ctTupleBindings)
		}
		fl.bindTupleFrame(s.call, parents, bindings)
		s.place = ctTuplePlace(s.call, fl.pkg.info, parents, bindings)
		if s.place.inline() && !ctTupleCanWrap(s.call, fl.pkg.info, parents) {
			s.tuple = nil
			continue
		}
		args := s.call.ArgList
		if s.methodExpr {
			args = args[1:]
		}
		s.prefixes = bindings.bind(s.tuple.recv, args)
	}
}

func (fl *fileLower) bindTupleFrame(inner *syntax.CallExpr, parents map[syntax.Node]syntax.Node, bindings ctTupleBindings) {
	for node := parents[inner]; node != nil; node = parents[node] {
		switch n := node.(type) {
		case *syntax.LambdaExpr:
			if call, ok := parents[n].(*syntax.CallExpr); ok && fl.isChainCall(call) {
				return
			}
			if body, ok := n.Body.(syntax.Expr); ok {
				fl.recordTupleFrame(n, body, nil, bindings)
			}
			return
		case *syntax.CallStmt:
			call, ok := syntax.Unparen(n.Call).(*syntax.CallExpr)
			if !ok || n.Tok != syntax.Go || call == inner {
				return
			}
			if _, optional := syntax.Unparen(call.Fun).(*syntax.OptSelectExpr); !optional {
				fl.recordTupleFrame(call, call.Fun, call.ArgList, bindings)
			}
			return
		case syntax.Stmt:
			return
		}
	}
}

func (fl *fileLower) recordTupleFrame(owner syntax.Node, first syntax.Expr, args []syntax.Expr, bindings ctTupleBindings) {
	if fl.tupleFramePrefixes == nil {
		fl.tupleFramePrefixes = make(map[syntax.Node]ctTuplePrefixes)
	}
	if fl.tupleFramePrefixes[owner] == nil {
		fl.tupleFramePrefixes[owner] = bindings.bind(first, args)
	}
}

func (fl *fileLower) takeTuplePrefixes(owner syntax.Node) ctTuplePrefixes {
	prefixes := fl.tupleFramePrefixes[owner]
	delete(fl.tupleFramePrefixes, owner)
	return prefixes
}

func (place ctTuplePlacement) statement(list *[]syntax.Stmt, node syntax.Node) ctTuplePlacement {
	stmt, ok := node.(syntax.Stmt)
	if !ok {
		return ctTuplePlacement{}
	}
	i := slices.Index(*list, stmt)
	if i < 0 {
		return ctTuplePlacement{}
	}
	place.list, place.index = list, i
	switch s := stmt.(type) {
	case *syntax.DeclStmt:
		return place
	case *syntax.AssignStmt:
		if s.Op == syntax.Def {
			return place
		}
	}
	for _, next := range (*list)[i+1:] {
		if _, ok := next.(*syntax.LabeledStmt); ok {
			return ctTuplePlacement{block: &(*list)[i], callbacksInsideOut: place.callbacksInsideOut}
		}
	}
	return place
}

func ctTuplePlace(call *syntax.CallExpr, info *types2.Info, parents map[syntax.Node]syntax.Node, bindings ctTupleBindings) ctTuplePlacement {
	var place ctTuplePlacement
	for node := syntax.Node(call); ; node = parents[node] {
		if e, ok := node.(syntax.Expr); ok && bindings[e] != nil {
			place.before = bindings[e]
			return place
		}
		switch p := parents[node].(type) {
		case *syntax.BlockStmt:
			return place.statement(&p.List, node)
		case *syntax.CaseClause:
			return place.statement(&p.Body, node)
		case *syntax.CommClause:
			return place.statement(&p.Body, node)
		case *syntax.LabeledStmt:
			if _, ok := node.(*syntax.CallStmt); ok {
				place.block = &p.Stmt
				return place
			}
			return ctTuplePlacement{}
		case *syntax.CallExpr:
			if !place.leadingCall(p, node, info) {
				return ctTuplePlacement{}
			}
		case syntax.Expr:
			if !ctTupleLeadingOperand(p, node) {
				return ctTuplePlacement{}
			}
		default:
			if !ctTupleLeadingStatement(p, node) {
				return ctTuplePlacement{}
			}
		}
	}
}

func ctTupleCanWrap(call *syntax.CallExpr, info *types2.Info, parents map[syntax.Node]syntax.Node) bool {
	if !ctExprHasDirectRecover(call, info) {
		return true
	}
	for node := parents[call]; node != nil; node = parents[node] {
		switch n := node.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.CallExpr:
			if unsafeLayoutCall(n, info) {
				return true
			}
		}
	}
	return false
}

func ctTupleLeadingOperand(parent syntax.Expr, child syntax.Node) bool {
	switch p := parent.(type) {
	case *syntax.Operation:
		return p.X == child
	case *syntax.CoalesceExpr:
		return p.X == child
	case *syntax.ListExpr:
		return p.ElemList[0] == child
	case *syntax.IndexExpr:
		return p.X == child
	case *syntax.SliceExpr:
		return p.X == child
	case *syntax.KeyValueExpr:
		return p.Key == child
	case *syntax.CompositeLit:
		return len(p.ElemList) != 0 && p.ElemList[0] == child
	case *syntax.SelectorExpr, *syntax.ParenExpr, *syntax.AssertExpr,
		*syntax.TryExpr, *syntax.OptSelectExpr, *syntax.FieldProjExpr:
		return true
	}
	return false
}

func ctTupleLeadingStatement(parent, child syntax.Node) bool {
	switch p := parent.(type) {
	case *syntax.SendStmt:
		return p.Chan == child
	case *syntax.AssignStmt:
		return p.Rhs == child && ctTupleTrivial(p.Lhs)
	case *syntax.DeclStmt:
		return p.DeclList[0] == child
	case *syntax.VarDecl:
		return p.Values == child
	case *syntax.IfStmt:
		return p.Init == child || p.Init == nil && p.Cond == child
	case *syntax.SwitchStmt:
		return p.Init == child || p.Init == nil && p.Tag == child
	case *syntax.ForStmt:
		return p.Init == child
	case *syntax.RangeClause:
		return p.X == child
	case *syntax.ExprStmt, *syntax.ReturnStmt, *syntax.CallStmt,
		*syntax.ErrdeferStmt, *syntax.ScopeDeferStmt:
		return true
	}
	return false
}

func (place *ctTuplePlacement) leadingCall(call *syntax.CallExpr, child syntax.Node, info *types2.Info) bool {
	if unsafeLayoutCall(call, info) {
		return false
	}
	if _, constant := typeConst(info, call); constant {
		return false
	}
	if call.Fun == child {
		return true
	}
	if len(call.ArgList) == 0 || call.ArgList[0] != child {
		return false
	}
	var name *syntax.Name
	switch fun := syntax.Unparen(call.Fun).(type) {
	case *syntax.Name:
		name = fun
	case *syntax.SelectorExpr:
		if info.Selections[fun] != nil {
			return false
		}
		name = fun.Sel
	default:
		return false
	}
	switch info.ObjectOf(name).(type) {
	case *types2.Func, *types2.Builtin, *types2.TypeName:
		return true
	case *types2.Var:
		place.callbacksInsideOut = append(place.callbacksInsideOut, call)
		return true
	}
	return false
}
