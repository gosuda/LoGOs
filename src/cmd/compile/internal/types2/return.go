// Copyright 2013 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// This file implements isTerminating.

package types2

import (
	"cmd/compile/internal/syntax"
)

// isTerminating reports if s is a terminating statement.
// If s is labeled, label is the label name; otherwise s
// is "".
func (check *Checker) isTerminating(s syntax.Stmt, label string) bool {
	if check.logosDead(s) {
		return false
	}
	switch s := s.(type) {
	default:
		panic("unreachable")

	case *syntax.DeclStmt, *syntax.EmptyStmt, *syntax.SendStmt,
		*syntax.AssignStmt, *syntax.CallStmt, *syntax.ErrdeferStmt,
		*syntax.YieldStmt, *syntax.ScopeDeferStmt: // logos M6-S9, M6-S10 hook: no chance.
		// no chance

	case *syntax.LabeledStmt:
		return check.isTerminating(s.Stmt, s.Label.Value)

	case *syntax.ExprStmt:
		// calling the predeclared (possibly parenthesized) panic() function is terminating
		call, ok := syntax.Unparen(s.X).(*syntax.CallExpr)
		if !ok {
			return false
		}
		if check.conf.Logos {
			return check.Info.LogosPanicCalls[call]
		}
		return check.isPanic[call]

	case *syntax.ReturnStmt:
		return true

	case *syntax.BranchStmt:
		if s.Tok == syntax.Goto || s.Tok == syntax.Fallthrough {
			return true
		}

	case *syntax.BlockStmt:
		return check.isTerminatingList(s.List, "")

	case *syntax.IfStmt:
		if s.Else != nil &&
			check.isTerminating(s.Then, "") &&
			check.isTerminating(s.Else, "") {
			return true
		}

	case *syntax.SwitchStmt:
		if check.logosReturnProof == nil || !check.Info.logosExhaustiveUnion[s] {
			return check.isTerminatingSwitch(s.Body, label)
		}
		if !check.isTerminatingSwitchCases(s.Body, label) {
			return false
		}
		*check.logosReturnProof = append(*check.logosReturnProof, logosReturnStep{info: check.Info, stmt: s})
		return true

	case *syntax.ConstIfStmt:
		return check.logosTerminatingConstIf(s) // logos M7-S1 hook.

	case *syntax.ConstSwitchStmt:
		return check.logosTerminatingConstSwitch(s) // logos M7-S4 hook.

	case *syntax.GroupStmt:
		if !check.logosTerminatingGroup(s) {
			return false
		}
		if check.logosReturnProof != nil {
			*check.logosReturnProof = append(*check.logosReturnProof, logosReturnStep{info: check.Info, stmt: s})
		}
		return true

	case *syntax.GroupChild:
		// A group child is a separate function body and cannot terminate the
		// enclosing statement.

	case *syntax.ConstForStmt:
		if !check.logosConstForExecutes(s) {
			return false
		}
		// The const for is judged by its expansion over the concrete
		// struct: some visible field's body must terminate, so a struct
		// with no visible fields never terminates. // logos M7-S2 hook.
		return check.logosTerminatingConstFor(s)
	case *syntax.SelectStmt:
		for _, cc := range s.Body {
			if !check.isTerminatingList(cc.Body, "") || check.hasBreakList(cc.Body, label, true) {
				return false
			}

		}
		return true

	case *syntax.ForStmt:
		if _, ok := s.Init.(*syntax.RangeClause); ok {
			// Range clauses guarantee that the loop terminates,
			// so the loop is not a terminating statement. See go.dev/issue/49003.
			break
		}
		if s.Cond == nil && !check.hasBreak(s.Body, label, true) {
			return true
		}
	}

	return false
}

func (check *Checker) isTerminatingList(list []syntax.Stmt, label string) bool {
	// Trailing empty statements and dead comptime statements are invisible.
	for i := len(list) - 1; i >= 0; i-- {
		if _, ok := list[i].(*syntax.EmptyStmt); !ok && !check.logosDead(list[i]) {
			return check.isTerminating(list[i], label)
		}
	}
	return false
}

func (check *Checker) isTerminatingSwitch(body []*syntax.CaseClause, label string) bool {
	for _, cc := range body {
		if cc.Cases == nil {
			return check.isTerminatingSwitchCases(body, label)
		}
	}
	return false
}

func (check *Checker) isTerminatingSwitchCases(body []*syntax.CaseClause, label string) bool {
	for _, cc := range body {
		if !check.isTerminatingList(cc.Body, "") || check.hasBreakList(cc.Body, label, true) {
			return false
		}
	}
	return true
}

// TODO(gri) For nested breakable statements, the current implementation of hasBreak
// will traverse the same subtree repeatedly, once for each label. Replace
// with a single-pass label/break matching phase.

// hasBreak reports if s is or contains a break statement
// referring to the label-ed statement or implicit-ly the
// closest outer breakable statement.
func (check *Checker) hasBreak(s syntax.Stmt, label string, implicit bool) bool {
	if check.logosDead(s) {
		return false
	}
	switch s := s.(type) {
	default:
		panic("unreachable")

	case *syntax.DeclStmt, *syntax.EmptyStmt, *syntax.ExprStmt,
		*syntax.SendStmt, *syntax.AssignStmt, *syntax.CallStmt,
		*syntax.ReturnStmt, *syntax.ErrdeferStmt,
		*syntax.YieldStmt, *syntax.ScopeDeferStmt: // logos M6-S9, M6-S10 hook: no chance.
		// no chance

	case *syntax.LabeledStmt:
		return check.hasBreak(s.Stmt, label, implicit)

	case *syntax.BranchStmt:
		if s.Tok == syntax.Break {
			if s.Label == nil {
				return implicit
			}
			if s.Label.Value == label {
				return true
			}
		}

	case *syntax.BlockStmt:
		return check.hasBreakList(s.List, label, implicit)

	case *syntax.IfStmt:
		if check.hasBreak(s.Then, label, implicit) ||
			s.Else != nil && check.hasBreak(s.Else, label, implicit) {
			return true
		}

	case *syntax.SwitchStmt:
		if label != "" && check.hasBreakCaseList(s.Body, label, false) {
			return true
		}

	case *syntax.ConstIfStmt: // logos M7-S1 hook.
		return check.logosHasBreakConstIf(s, label, implicit)

	case *syntax.ConstSwitchStmt: // logos M7-S4 hook.
		return check.logosHasBreakConstSwitch(s, label, implicit)

	case *syntax.GroupStmt: // logos M8-S2 hook.
		return check.logosHasBreakGroup(s, label, implicit)

	case *syntax.GroupChild:
		// Branches cannot leave a group child; its body never breaks out.

	case *syntax.ConstForStmt: // logos M7-S2 hook.
		// The const for body keeps the enclosing label namespace, but a
		// break counts only when some field's expansion runs it.
		return check.logosHasBreakConstFor(s, label, implicit)

	case *syntax.SelectStmt:
		if label != "" && check.hasBreakCommList(s.Body, label, false) {
			return true
		}

	case *syntax.ForStmt:
		if label != "" && check.hasBreak(s.Body, label, false) {
			return true
		}
	}

	return false
}

func (check *Checker) hasBreakList(list []syntax.Stmt, label string, implicit bool) bool {
	for _, s := range list {
		if check.hasBreak(s, label, implicit) {
			return true
		}
	}
	return false
}

func (check *Checker) hasBreakCaseList(list []*syntax.CaseClause, label string, implicit bool) bool {
	for _, s := range list {
		if check.hasBreakList(s.Body, label, implicit) {
			return true
		}
	}
	return false
}
func (check *Checker) hasBreakCommList(list []*syntax.CommClause, label string, implicit bool) bool {
	for _, s := range list {
		if check.hasBreakList(s.Body, label, implicit) {
			return true
		}
	}
	return false
}
