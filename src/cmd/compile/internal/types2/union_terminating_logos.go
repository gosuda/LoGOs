// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
)

type logosReturnStep struct {
	info      *Info
	stmt      syntax.Stmt
	iteration int
}

func (check *Checker) logosUnionSwitchCanProveReturn(sx *operand, seen map[Type]syntax.Expr) bool {
	if check.logosCtTParamDecl {
		return false
	}
	operandType, _, _ := logosReadonlyBase(sx.typ())
	named := asNamed(operandType)
	if named == nil || named.TypeParams().Len() != 0 {
		return false
	}
	if _, captures, explicit := LogosCtLocalNamed(named); len(captures)+len(explicit) != 0 {
		return false
	}
	iface, ok := named.Underlying().(*Interface)
	if !ok || iface.NumExplicitMethods() != 0 || iface.NumEmbeddeds() != 1 {
		return false
	}
	members, ok := iface.EmbeddedType(0).(*Union)
	if !ok {
		return false
	}
	for i := range members.Len() {
		term := members.Term(i)
		if term.Tilde() || !logosConcreteUnionMember(term.Type()) {
			return false
		}
	}
	if check.logosCtSubst != nil && !check.logosFixedUnionOperand(sx.expr, operandType) {
		return false
	}
	for t, expr := range seen {
		if t == nil {
			continue
		}
		if !logosConcreteUnionMember(t) || logosContainsTypeParam(t, nil) || !logosMemberOf(t, iface.typeSet()) {
			return false
		}
		if check.logosCtSubst != nil && !check.logosFixedUnionExpr(expr) {
			return false
		}
	}
	return true
}

func logosConcreteUnionMember(t Type) bool {
	if t == nil {
		return false
	}
	base, _ := logosViewBase(t)
	switch Unalias(base).Underlying().(type) {
	case *Interface, *Union:
		return false
	}
	return !isTypeParam(base)
}

func (check *Checker) logosRecordUnionOperandType(expr syntax.Expr, typ Type) {
	if check.Info.logosUnionOperandTypes == nil {
		check.Info.logosUnionOperandTypes = make(map[syntax.Pos]Type)
	}
	pos := expr.Pos()
	if previous := check.Info.logosUnionOperandTypes[pos]; previous != nil && !Identical(previous, typ) {
		typ = Typ[Invalid]
	}
	check.Info.logosUnionOperandTypes[pos] = typ
}

func (check *Checker) logosFixedUnionOperand(expr syntax.Expr, operandType Type) bool {
	if check.logosDeclInfo != nil {
		if original := check.logosDeclInfo.logosUnionOperandTypes[expr.Pos()]; original != nil {
			base, _, _ := logosReadonlyBase(original)
			if !logosContainsTypeParam(original, nil) && Identical(base, operandType) {
				return true
			}
		}
	}
	switch e := syntax.Unparen(expr).(type) {
	case *syntax.AssertExpr:
		expr = e.Type
	case *syntax.CallExpr:
		if check.Types[e.Fun].IsType() {
			expr = e.Fun
		}
	}
	return check.logosFixedUnionExpr(expr)
}

func (check *Checker) logosRecordUnionLocal(obj Object, typ, init syntax.Expr) {
	if check.logosCtSubst == nil || obj.Name() == "_" || typ == nil && init == nil {
		return
	}
	if check.logosUnionFixed == nil {
		check.logosUnionFixed = make(map[Object]bool)
	}
	if v, inferred := obj.(*Var); inferred && typ == nil {
		check.logosUnionFixed[v] = check.logosFixedUnionOperand(init, v.Type())
		return
	}
	check.logosUnionFixed[obj] = (typ == nil || check.logosFixedUnionExpr(typ)) &&
		(init == nil || check.logosFixedUnionExpr(init))
}

func (check *Checker) logosFixedUnionExpr(expr syntax.Expr) bool {
	fixed := true
	syntax.Inspect(expr, func(n syntax.Node) bool {
		if e, ok := n.(syntax.Expr); ok && check.logosFieldTypeOwner[e] != nil {
			fixed = false
			return false
		}
		name, ok := n.(*syntax.Name)
		if !ok || !fixed {
			return fixed
		}
		obj := check.Uses[name]
		if local, ok := check.logosUnionFixed[obj]; ok {
			fixed = local
			return fixed
		}
		switch obj := obj.(type) {
		case nil, *PkgName:
		case *TypeName:
			fixed = !check.logosCtBinder(obj)
		case *Var:
			fixed = obj.IsField() || obj.Parent() == obj.Pkg().Scope() ||
				obj.Origin() != obj && !logosContainsTypeParam(obj.Origin().Type(), nil)
		default:
			fixed = obj.Parent() == Universe || obj.Parent() == obj.Pkg().Scope()
		}
		return fixed
	})
	return fixed
}

func (check *Checker) isTerminatingResultBody(body *syntax.BlockStmt) bool {
	if check.isTerminating(body, "") {
		return true
	}
	if !check.conf.Logos {
		return false
	}
	var proof []logosReturnStep
	check.logosReturnProof = &proof
	terminating := check.isTerminating(body, "")
	check.logosReturnProof = nil
	if !terminating {
		return false
	}
	for _, step := range proof {
		switch s := step.stmt.(type) {
		case *syntax.SwitchStmt:
			if step.info.LogosUnionTerminating == nil {
				step.info.LogosUnionTerminating = make(map[*syntax.SwitchStmt]bool)
			}
			step.info.LogosUnionTerminating[s] = true
		case *syntax.GroupStmt:
			if step.info.LogosGroupTerminating == nil {
				step.info.LogosGroupTerminating = make(map[*syntax.GroupStmt]bool)
			}
			step.info.LogosGroupTerminating[s] = true
		case *syntax.ConstForStmt:
			loop := step.info.LogosConstFor[s]
			loop.Iterations = loop.Iterations[:step.iteration+1]
			loop.ReturnIteration = true
		}
	}
	return true
}
