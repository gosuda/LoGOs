// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	. "internal/types/errors"
	"maps"
)

type logosFacts = map[*Var]int

type logosEdges struct {
	yes, no logosFacts
}

type logosCondition struct {
	node     syntax.Expr
	edges    logosEdges
	recorded bool
}

// A fact survives from its test to a use only if no write to the same
// binding can execute between them. Join only the paths reaching the use.
func (check *Checker) logosApplyFacts(facts logosFacts) {
	for v := range check.logosNarrow {
		if facts[v] == 0 {
			delete(check.logosNarrow, v)
		}
	}
	var added []*Var
	for v := range facts {
		if check.logosNarrow[v] == 0 {
			added = append(added, v)
		}
	}
	check.logosPushNarrow(added)
}

func logosMeet(a, b logosFacts) logosFacts {
	var out logosFacts
	for v := range a {
		if b[v] > 0 {
			if out == nil {
				out = make(logosFacts)
			}
			out[v] = 1
		}
	}
	return out
}

func (check *Checker) logosEvalCond(x *operand, e syntax.Expr) logosEdges {
	if !check.conf.Logos {
		check.expr(nil, x, e)
		return logosEdges{}
	}
	outer := check.logosCondition
	cond := logosCondition{node: syntax.Unparen(e)}
	check.logosCondition = &cond
	check.expr(nil, x, e)
	check.logosCondition = outer
	if cond.recorded {
		return cond.edges
	}
	facts := maps.Clone(check.logosNarrow)
	edges := logosEdges{yes: facts, no: facts}
	v, neq, ok := check.logosNilTestOf(e)
	if !ok || !x.isValid() || !check.logosNarrowable(v) {
		return edges
	}
	with := maps.Clone(facts)
	if with == nil {
		with = make(logosFacts)
	}
	with[v] = 1
	if neq {
		return logosEdges{with, facts}
	}
	return logosEdges{facts, with}
}

func (check *Checker) logosSetEdges(node syntax.Expr, edges logosEdges) {
	if cond := check.logosCondition; cond != nil && cond.node == node {
		cond.edges, cond.recorded = edges, true
	}
}

func (check *Checker) logosLogicalOperands(x, y *operand, e, lhs, rhs syntax.Expr, op syntax.Operator) {
	left := check.logosEvalCond(x, lhs)
	incoming, base := check.logosNarrow, check.logosNarrowBase()
	edge := left.yes
	if op == syntax.OrOr {
		edge = left.no
	}
	check.logosNarrow = maps.Clone(edge)
	right := check.logosEvalCond(y, rhs)
	check.logosNarrow, check.logosNarrowStack = incoming, check.logosNarrowStack[:base]
	edges := logosEdges{right.yes, logosMeet(left.no, right.no)}
	if op == syntax.OrOr {
		edges = logosEdges{logosMeet(left.yes, right.yes), right.no}
	}
	check.logosApplyFacts(logosMeet(edges.yes, edges.no))
	check.logosSetEdges(e, edges)
}

type logosContinuation struct {
	facts logosFacts
	live  bool
}

func (j *logosContinuation) reach(facts logosFacts) {
	if j.live {
		j.facts = logosMeet(j.facts, facts)
	} else {
		j.facts = maps.Clone(facts)
		j.live = true
	}
}

type logosFlowTarget struct {
	node               syntax.Stmt
	label              string
	exit, fallthrough_ logosContinuation
}

func (check *Checker) logosEnterTarget(s syntax.Stmt, label string) *logosFlowTarget {
	if !check.conf.Logos {
		return nil
	}
	f := &logosFlowTarget{node: s, label: label}
	check.logosFlowTargets = append(check.logosFlowTargets, f)
	return f
}

func (check *Checker) logosFlowJump(s *syntax.BranchStmt) {
	for i := len(check.logosFlowTargets) - 1; i >= 0; i-- {
		f := check.logosFlowTargets[i]
		if s.Label != nil && f.label != s.Label.Value {
			continue
		}
		switch s.Tok {
		case syntax.Goto:
			return
		case syntax.Break:
			f.exit.reach(check.logosNarrow)
		case syntax.Continue:
			switch f.node.(type) {
			case *syntax.ForStmt, *syntax.ConstForStmt:
				f.exit.reach(check.logosNarrow)
			default:
				continue
			}
		case syntax.Fallthrough:
			f.fallthrough_.reach(check.logosNarrow)
		}
		return
	}
}

func (check *Checker) logosClauseBody(ctxt stmtContext, body []syntax.Stmt, entry logosFacts, flow *logosFlowTarget) {
	if flow == nil {
		check.stmtList(ctxt, body)
		return
	}
	if flow.fallthrough_.live {
		entry = logosMeet(entry, flow.fallthrough_.facts)
		flow.fallthrough_ = logosContinuation{}
	}
	outer, base := check.logosNarrow, check.logosNarrowBase()
	check.logosNarrow = maps.Clone(entry)
	check.stmtSequence(ctxt, body)
	if !check.logosListExits(body) {
		flow.exit.reach(check.logosNarrow)
	}
	check.logosNarrow, check.logosNarrowStack = outer, check.logosNarrowStack[:base]
}

func (check *Checker) logosSelectCase(ctxt stmtContext, c *syntax.CommClause) (prepared *operand, valid bool) {
	var rhs syntax.Expr
	switch s := c.Comm.(type) {
	case nil, *syntax.SendStmt:
	case *syntax.AssignStmt:
		rhs = s.Rhs
	case *syntax.ExprStmt:
		rhs = s.X
	default:
		check.error(c.Comm, InvalidSelectCase, "select case must be send or receive (possibly with assignment)")
		return nil, false
	}
	if c.Comm == nil {
		return nil, true
	}
	if _, send := c.Comm.(*syntax.SendStmt); !send {
		x, _ := syntax.Unparen(rhs).(*syntax.Operation)
		if x == nil || x.Y != nil || x.Op != syntax.Recv {
			check.error(c.Comm, InvalidSelectCase, "select case must be send or receive (possibly with assignment)")
			return nil, false
		}
	}
	if _, assignment := c.Comm.(*syntax.AssignStmt); assignment {
		prepared = new(operand)
		top := len(check.delayed)
		check.rawExpr(nil, prepared, rhs, nil, false)
		check.processDelayed(top)
	} else {
		check.stmt(ctxt, c.Comm)
	}
	return prepared, true
}

func (check *Checker) logosListExits(list []syntax.Stmt) bool {
	for i := len(list) - 1; i >= 0; i-- {
		if _, empty := list[i].(*syntax.EmptyStmt); !empty && !check.logosDead(list[i]) {
			return check.logosExits(list[i])
		}
	}
	return false
}

func (check *Checker) logosAfterStmt(ctxt stmtContext, s *syntax.IfStmt, edges logosEdges) {
	if !check.conf.Logos {
		check.stmt(ctxt, s.Then)
		check.logosCheckElse(ctxt, s.Else)
		return
	}
	var join logosContinuation
	check.logosIfBranch(ctxt, s.Then, edges.yes, &join)
	check.logosIfBranch(ctxt, s.Else, edges.no, &join)
	for v := range join.facts {
		if v.Parent() == check.scope {
			delete(join.facts, v)
		}
	}
	check.logosApplyFacts(join.facts)
}

func (check *Checker) logosIfBranch(ctxt stmtContext, s syntax.Stmt, facts logosFacts, join *logosContinuation) {
	incoming, base := check.logosNarrow, check.logosNarrowBase()
	check.logosNarrow = maps.Clone(facts)
	if b, ok := s.(*syntax.BlockStmt); ok && !check.logosDead(b) {
		check.openScope(b, "block")
		check.stmtSequence(ctxt&^(fallthroughOk|finalSwitchCase|inTypeSwitch), b.List)
		check.closeScope()
	} else {
		check.logosCheckElse(ctxt, s)
	}
	if !check.logosExits(s) {
		join.reach(check.logosNarrow)
	}
	check.logosNarrow, check.logosNarrowStack = incoming, check.logosNarrowStack[:base]
}

func (check *Checker) logosSnapshot() logosFacts {
	return maps.Clone(check.logosNarrow)
}

func (check *Checker) logosLeaveTarget(flow *logosFlowTarget) {
	if flow == nil {
		return
	}
	check.logosFlowTargets = check.logosFlowTargets[:len(check.logosFlowTargets)-1]
	for v := range flow.exit.facts {
		if !logosScopeWithin(check.scope, v.Parent()) {
			delete(flow.exit.facts, v)
		}
	}
	check.logosApplyFacts(flow.exit.facts)
}

func (check *Checker) logosLeaveLoop(flow *logosFlowTarget) {
	if flow == nil {
		return
	}
	flow.exit.reach(check.logosNarrow)
	check.logosLeaveTarget(flow)
}

func (check *Checker) logosCaseEntry(tag *operand, cases []syntax.Expr, seen valueMap) logosFacts {
	var hits logosContinuation
	for _, e := range cases {
		check.caseValues(tag, []syntax.Expr{e}, seen)
		hits.reach(check.logosNarrow)
	}
	return hits.facts
}

func (check *Checker) logosCaseEntries(s *syntax.SwitchStmt, tag *operand, seen valueMap, flow *logosFlowTarget) []logosFacts {
	entries := make([]logosFacts, len(s.Body))
	if flow == nil {
		return entries
	}
	defaultIndex := -1
	for i, c := range s.Body {
		if c == nil {
			continue
		}
		if c.Cases == nil {
			defaultIndex = i
		} else {
			entries[i] = check.logosCaseEntry(tag, syntax.UnpackListExpr(c.Cases), seen)
		}
	}
	if defaultIndex < 0 {
		flow.exit.reach(check.logosNarrow)
	} else {
		entries[defaultIndex] = check.logosSnapshot()
	}
	return entries
}

func (check *Checker) logosCheckSelect(ctxt stmtContext, s *syntax.SelectStmt, label string) {
	ctxt = logosStmtSwitchContext(ctxt)
	check.multipleSelectDefaults(s.Body)
	flow := check.logosEnterTarget(s, label)
	defer check.logosLeaveTarget(flow)
	type arm struct {
		c    *syntax.CommClause
		recv *operand
	}
	arms := make([]arm, 0, len(s.Body))
	for _, c := range s.Body {
		if c == nil {
			continue
		}
		if recv, valid := check.logosSelectCase(ctxt, c); valid {
			arms = append(arms, arm{c, recv})
		}
	}
	entry := check.logosSnapshot()
	for _, a := range arms {
		check.openScope(a.c, "case")
		check.logosSelectBody(ctxt, a.c, a.recv, entry, flow)
		check.closeScope()
	}
}

func (check *Checker) logosSelectBody(ctxt stmtContext, c *syntax.CommClause, recv *operand, entry logosFacts, flow *logosFlowTarget) {
	if recv == nil {
		check.logosClauseBody(ctxt, c.Body, entry, flow)
		return
	}
	outer, base := check.logosNarrow, check.logosNarrowBase()
	check.logosNarrow = maps.Clone(entry)
	saved := check.logosPreparedRecv
	check.logosPreparedRecv = recv
	check.stmt(ctxt, c.Comm)
	check.logosPreparedRecv = saved
	check.logosClauseBody(ctxt, c.Body, check.logosNarrow, flow)
	check.logosNarrow, check.logosNarrowStack = outer, check.logosNarrowStack[:base]
}

func (check *Checker) logosFlowArm(arm *syntax.ArmClause, entry logosFacts, out *logosContinuation) *operand {
	base := check.logosNarrowBase()
	check.logosNarrow = maps.Clone(entry)
	check.openScope(arm, "case")
	result := check.logosArmResult(arm)
	check.closeScope()
	out.reach(check.logosNarrow)
	check.logosNarrowStack = check.logosNarrowStack[:base]
	return result
}
