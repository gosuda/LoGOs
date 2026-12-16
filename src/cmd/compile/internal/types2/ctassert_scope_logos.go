// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import "cmd/compile/internal/syntax"

type logosCtAssertionChecks struct {
	binding         *logosCtCaseBinding
	cases           map[logosCtStmtScope][]logosCtCheckedCase
	omitted         map[*LogosConstFor][]*Info
	checkedBranches map[logosCtStmtScope]bool
	deferredTail    map[logosCtStmtScope]bool
}

type logosCtStmtScope struct {
	info *Info
	stmt syntax.Stmt
}

type logosCtCheckedCase struct {
	clause *syntax.ConstSwitchCase
	elem   int
	facts  *Info
}

type logosCtCaseBinding struct {
	parent *logosCtCaseBinding
	source *Info
	arm    logosCtCheckedCase
}

func (a *logosCtAssertionChecks) note(set *map[logosCtStmtScope]bool, info *Info, s syntax.Stmt) {
	if *set == nil {
		*set = make(map[logosCtStmtScope]bool)
	}
	(*set)[logosCtStmtScope{a.current(info), s}] = true
}

func (a *logosCtAssertionChecks) omitIteration(loop *LogosConstFor, facts *Info) {
	if a.omitted == nil {
		a.omitted = make(map[*LogosConstFor][]*Info)
	}
	a.omitted[loop] = append(a.omitted[loop], facts)
}

func (a *logosCtAssertionChecks) current(info *Info) *Info {
	if b := a.binding; b != nil && b.source == info {
		return b.arm.facts
	}
	return info
}

func (a *logosCtAssertionChecks) enterCase(info *Info, s *syntax.ConstSwitchStmt, c *logosCaseInfo, bindings int) *logosCtCaseBinding {
	outer := a.current(info)
	arm := logosCtCheckedCase{clause: c.syn, elem: c.elem, facts: outer}
	var binding *logosCtCaseBinding
	if bindings > 1 {
		arm.facts = new(Info)
		binding = &logosCtCaseBinding{parent: a.binding, source: info, arm: arm}
		a.binding = binding
	}
	if a.cases == nil {
		a.cases = make(map[logosCtStmtScope][]logosCtCheckedCase)
	}
	scope := logosCtStmtScope{outer, s}
	a.cases[scope] = append(a.cases[scope], arm)
	return binding
}

func (a *logosCtAssertionChecks) leaveCase(b *logosCtCaseBinding) {
	if b == nil {
		return
	}
	a.binding = b.parent
	for _, stmt := range b.arm.clause.Body {
		syntax.Inspect(stmt, b.keepFact)
	}
}

func logosCtKeepEntry[K comparable, V any](dst *map[K]V, src map[K]V, key K) {
	value, ok := src[key]
	if !ok {
		return
	}
	if *dst == nil {
		*dst = make(map[K]V)
	}
	(*dst)[key] = value
}

func (b *logosCtCaseBinding) keepType(e syntax.Expr) {
	dst, src := b.arm.facts, b.source
	if src.Types != nil || !src.StoreTypesInSyntax {
		logosCtKeepEntry(&dst.Types, src.Types, e)
		return
	}
	tv := e.GetTypeInfo()
	if tv.Type == nil {
		return
	}
	if dst.Types == nil {
		dst.Types = make(map[syntax.Expr]TypeAndValue)
	}
	dst.Types[e] = TypeAndValue{Type: tv.Type, Value: tv.Value}
}

func (b *logosCtCaseBinding) keepFact(n syntax.Node) bool {
	dst, src := b.arm.facts, b.source
	if e, ok := n.(syntax.Expr); ok {
		b.keepType(e)
	}
	if s, ok := n.(syntax.Stmt); ok {
		logosCtKeepEntry(&dst.LogosConstIfDead, src.LogosConstIfDead, s)
	}
	switch n := n.(type) {
	case *syntax.Name:
		logosCtKeepEntry(&dst.Defs, src.Defs, n)
		logosCtKeepEntry(&dst.Uses, src.Uses, n)
	case *syntax.SelectorExpr:
		logosCtKeepEntry(&dst.Selections, src.Selections, n)
	case *syntax.CompositeLit:
		logosCtKeepEntry(&dst.LogosSpreads, src.LogosSpreads, n)
		if t := src.TypeOf(n); t != nil {
			if st, ok := t.Underlying().(*Struct); ok {
				logosCtKeepEntry(&dst.LogosFieldDefaults, src.LogosFieldDefaults, st)
			}
		}
	case *syntax.CallExpr:
		logosCtKeepEntry(&dst.LogosPanicCalls, src.LogosPanicCalls, n)
	case *syntax.SwitchStmt:
		logosCtKeepEntry(&dst.logosExhaustiveUnion, src.logosExhaustiveUnion, n)
	case *syntax.ConstSwitchStmt:
		logosCtKeepEntry(&dst.LogosConstSwitchScope, src.LogosConstSwitchScope, n)
	case *syntax.ConstIfStmt:
		logosCtKeepEntry(&dst.LogosConstIf, src.LogosConstIf, n)
	case *syntax.ConstForStmt:
		logosCtKeepEntry(&dst.LogosConstFor, src.LogosConstFor, syntax.Node(n))
	}
	return true
}
