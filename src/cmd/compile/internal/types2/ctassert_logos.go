// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import "cmd/compile/internal/syntax"

type logosCtIfaceSite struct {
	pos       syntax.Pos
	v, t      Type
	assertion bool
	local     *logosCtLocalAssertion
}

type logosCtLocalAssertion struct {
	body logosCtBody
	use  logosCtRead
}

type logosCtBody struct {
	info  *Info
	block *syntax.BlockStmt
}

type logosCtRead struct {
	info *Info
	name *syntax.Name
}

func (check *Checker) logosCtDeferInterfaceAssertion(x *operand, T Type) {
	if !check.conf.Logos || !isNonTypeParamInterface(T) || T.Underlying().(*Interface).Empty() {
		return
	}
	v, name := logosCtSource(check.Info, x.expr)
	site := logosCtIfaceSite{pos: x.Pos(), v: v, t: T, assertion: true}
	if v == nil {
		if name == nil || check.logosEFBody == nil {
			return
		}
		root := check.Info
		for b := check.logosFieldBind; b != nil; b = b.outer {
			root = root.LogosCtDefaultOrigin
		}
		body := check.logosEFBody
		if check.logosCtFuncDecl != nil {
			body = check.logosCtFuncDecl.Body
		} else if check.decl != nil && check.decl.fdecl != nil {
			body = check.decl.fdecl.Body
		}
		site.local = &logosCtLocalAssertion{
			body: logosCtBody{root, body},
			use:  logosCtRead{check.logosCtAssertions.current(check.Info), name},
		}
	}
	check.logosCtIfaceSites = append(check.logosCtIfaceSites, site)
}

func logosCtSource(info *Info, expr syntax.Expr) (Type, *syntax.Name) {
	for expr != nil {
		t := info.TypeOf(expr)
		if t == nil || !isValid(t) {
			break
		}
		if !IsInterface(t) {
			return t, nil
		}
		switch e := syntax.Unparen(expr).(type) {
		case *syntax.Name:
			if v, _ := info.Uses[e].(*Var); v != nil && v.Kind() == LocalVar {
				return nil, e
			}
			return nil, nil
		case *syntax.CallExpr:
			fun := info.TypeOf(e.Fun)
			if len(e.ArgList) != 1 || fun == nil || !isNonTypeParamInterface(fun) {
				return nil, nil
			}
			expr = e.ArgList[0]
		case *syntax.AssertExpr:
			expr = e.X
		default:
			return nil, nil
		}
	}
	return nil, nil
}

func (check *Checker) logosCtDrainInterfaceFormations() {
	sites := check.logosCtIfaceSites
	check.logosCtIfaceSites = nil
	checks := check.logosCtAssertions
	check.logosCtAssertions = logosCtAssertionChecks{}
	bodies := make(map[logosCtBody]bool)
	reads := make(map[logosCtRead]Type)
	for _, s := range sites {
		if s.local != nil {
			bodies[s.local.body] = true
			reads[s.local.use] = nil
		}
	}
	for body := range bodies {
		flow := logosCtFlow{info: body.info, reads: reads, checks: &checks}
		flow.run(body.block)
	}
	for _, s := range sites {
		if s.local != nil {
			s.v = reads[s.local.use]
		}
		if s.assertion && (s.v == nil || !Implements(s.v, s.t.Underlying().(*Interface))) {
			continue
		}
		check.logosCtRejectInterfaceFormation(s.pos, s.v, s.t)
	}
}
