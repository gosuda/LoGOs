// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import "cmd/compile/internal/syntax"

// LogosNarrowFrame carries the invalidation sites of one function body.
type LogosNarrowFrame struct {
	jumps      map[syntax.Pos]bool
	exposes    map[syntax.Pos]syntax.Pos
	loops      map[syntax.Pos][]logosNarrowRegion
	literals   []logosNarrowRegion
	writes     map[syntax.Pos][]syntax.Pos
	concurrent []logosConcurrentRegion
	indirectGo []logosNarrowRegion
	sourcePos  func(syntax.Pos) syntax.Pos
}

type logosNarrowRegion struct {
	start, end syntax.Pos
}

func logosAtOrAfter(p, q syntax.Pos) bool {
	return p.Line() > q.Line() || (p.Line() == q.Line() && p.Col() >= q.Col())
}

func (r logosNarrowRegion) comparable(p syntax.Pos) bool {
	return p.IsKnown() && r.start.IsKnown() && r.end.IsKnown() &&
		p.FileBase() == r.start.FileBase() && p.FileBase() == r.end.FileBase()
}

func (r logosNarrowRegion) mayContain(p syntax.Pos) bool {
	return !r.comparable(p) || (logosAtOrAfter(p, r.start) && logosAtOrAfter(r.end, p))
}

func (r logosNarrowRegion) owns(decl syntax.Pos) bool {
	return r.comparable(decl) && logosAtOrAfter(decl, r.start) && logosAtOrAfter(r.end, decl)
}

// Only loops and captures inside the binding's owning function can
// repeat or defer its effects.
func (w *logosDisqualWalk) effectStack(binding syntax.Pos) []syntax.Node {
	if w.inner == 0 {
		return w.stack
	}
	for i := len(w.stack) - 1; i >= 0; i-- {
		switch n := w.stack[i].(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr, *syntax.GroupChild:
			if (logosNarrowRegion{n.Pos(), syntax.EndPos(n)}).owns(binding) {
				return w.stack[i+1:]
			}
		}
	}
	return w.stack
}

// expose requires a direct address or a write to a captured variable.
// The containing statement can evaluate its operands out of source order.
// A loop can execute the event on a previous iteration. A literal's
// effects can start as soon as the literal is created.
func (w *logosDisqualWalk) expose(binding syntax.Pos) {
	stack := w.effectStack(binding)
	var start syntax.Pos
site:
	for i, node := range stack {
		if i > 0 {
			switch parent := stack[i-1].(type) {
			case *syntax.BlockStmt:
				start = syntax.StartPos(node)
			case *syntax.CaseClause:
				if logosAtOrAfter(syntax.StartPos(node), parent.Colon) {
					start = syntax.StartPos(node)
				}
			case *syntax.CommClause:
				if logosAtOrAfter(syntax.StartPos(node), parent.Colon) {
					start = syntax.StartPos(node)
				}
			}
		}
		switch node.(type) {
		case *syntax.ForStmt, *syntax.ConstForStmt, *syntax.FuncLit, *syntax.LambdaExpr, *syntax.GroupChild:
			break site
		}
	}
	if old, exists := w.exposes[binding]; !exists || logosAtOrAfter(old, start) {
		w.exposes[binding] = start
	}
}

func (w *logosDisqualWalk) loopWrite(binding syntax.Pos) {
	for _, node := range w.effectStack(binding) {
		switch node.(type) {
		case *syntax.ForStmt, *syntax.ConstForStmt:
			region := logosNarrowRegion{node.Pos(), syntax.EndPos(node)}
			rs := w.loopWrites[binding]
			if len(rs) == 0 || rs[len(rs)-1] != region {
				w.loopWrites[binding] = append(rs, region)
			}
			return
		}
	}
}

// Walk from the use to the enclosing function. At a copy boundary the
// inherited invalidations refer to the source, not the reparsed nodes.
func (check *Checker) logosNarrowedAt(v *Var, at syntax.Pos) bool {
	if check.logosNarrow[v] == 0 {
		return false
	}
	binding := check.logosBindingPos(v)
	for i := len(check.logosDisqual) - 1; i >= 0; i-- {
		f := &check.logosDisqual[i]
		if f.sourcePos != nil {
			binding, at = f.sourcePos(binding), f.sourcePos(at)
		}
		if f.jumps[binding] || f.concurrentWrite(binding, at) {
			return false
		}
		for _, region := range f.loops[binding] {
			if region.mayContain(at) {
				return false
			}
		}
		prior, exposed := f.exposes[binding]
		if exposed && (!prior.IsKnown() || !at.IsKnown() || at.FileBase() != prior.FileBase() ||
			logosAtOrAfter(at, prior) || f.inCapture(binding, at)) {
			return false
		}
	}
	return true
}

type logosConcurrentRegion struct {
	body, group logosNarrowRegion
}

func logosBindings(lhs syntax.Expr) []logosBinding {
	var bindings []logosBinding
	for _, e := range syntax.UnpackListExpr(lhs) {
		if n, ok := syntax.Unparen(e).(*syntax.Name); ok && n.Value != "_" {
			bindings = append(bindings, logosBinding{n.Value, n.Pos()})
		}
	}
	return bindings
}

func (w *logosDisqualWalk) bindingPos(name string) (syntax.Pos, bool) {
	for i := len(w.scopes) - 1; i >= 0; i-- {
		if decl, ok := w.scopes[i][name]; ok {
			return decl, true
		}
	}
	if w.outer != nil {
		obj := w.outer.LookupParent(name, nopos)
		if v, ok := obj.(*Var); ok {
			if binding, ok := w.caseBindings[v]; ok {
				return binding, true
			}
			return v.Pos(), true
		}
	}
	return nopos, false
}

func (w *logosDisqualWalk) noteConcurrent(node syntax.Node) {
	_, child := node.(*syntax.GroupChild)
	if !child {
		for _, p := range w.stack {
			if call, ok := p.(*syntax.CallStmt); ok && call.Tok == syntax.Go {
				if expr, ok := syntax.Unparen(call.Call).(*syntax.CallExpr); ok && syntax.Unparen(expr.Fun) == node {
					child = true
				}
			}
		}
	}
	if !child {
		return
	}
	r := logosConcurrentRegion{body: logosNarrowRegion{node.Pos(), syntax.EndPos(node)}}
	for i := len(w.stack) - 1; i >= 0; i-- {
		if group, ok := w.stack[i].(*syntax.GroupStmt); ok {
			r.group = logosNarrowRegion{group.Body.Pos(), syntax.EndPos(group.Body)}
			break
		}
	}
	w.concurrent = append(w.concurrent, r)
}

func (f *LogosNarrowFrame) concurrentWrite(decl, use syntax.Pos) bool {
	for _, point := range f.writes[decl] {
		for _, r := range f.concurrent {
			if r.body.mayContain(use) && !r.body.owns(decl) && r.group.mayContain(point) {
				return true
			}
		}
		for _, group := range f.indirectGo {
			if group.mayContain(point) && f.inCapture(decl, use) {
				return true
			}
		}
	}
	return false
}

func (f *LogosNarrowFrame) inCapture(decl, use syntax.Pos) bool {
	for _, r := range f.literals {
		if r.mayContain(use) && !r.owns(decl) {
			return true
		}
	}
	return false
}

func (w *logosDisqualWalk) noteIndirectGo(stmt *syntax.CallStmt) {
	if stmt.Tok != syntax.Go {
		return
	}
	if call, ok := syntax.Unparen(stmt.Call).(*syntax.CallExpr); ok {
		if _, direct := syntax.Unparen(call.Fun).(*syntax.FuncLit); direct {
			return
		}
	}
	for i := len(w.stack) - 1; i >= 0; i-- {
		if group, ok := w.stack[i].(*syntax.GroupStmt); ok {
			scope := logosNarrowRegion{group.Body.Pos(), syntax.EndPos(group.Body)}
			if len(w.indirectGo) == 0 || w.indirectGo[len(w.indirectGo)-1] != scope {
				w.indirectGo = append(w.indirectGo, scope)
			}
			return
		}
	}
}

func (w *logosDisqualWalk) bindTypeSwitchCase(clause syntax.Node) {
	if len(w.stack) == 0 {
		return
	}
	var tag syntax.Expr
	switch node := w.stack[len(w.stack)-1].(type) {
	case *syntax.SwitchStmt:
		tag = node.Tag
	case *syntax.SwitchExpr:
		tag = node.Tag
	}
	if guard, ok := tag.(*syntax.TypeSwitchGuard); ok && guard.Lhs != nil {
		w.scopes[len(w.scopes)-1][guard.Lhs.Value] = clause.Pos()
		if w.inner == 0 {
			w.jumpBindings[clause.Pos()] = true
		}
	}
}

func (check *Checker) logosRecordCaseBinding(v *Var, clause syntax.Pos) {
	if !check.conf.Logos || logosAsOption(v.typ) == nil {
		return
	}
	if check.logosCaseBindings == nil {
		check.logosCaseBindings = make(map[*Var]syntax.Pos)
	}
	check.logosCaseBindings[v] = clause
}

func (check *Checker) logosBindingPos(v *Var) syntax.Pos {
	if binding, ok := check.logosCaseBindings[v]; ok {
		return binding
	}
	return v.Pos()
}
