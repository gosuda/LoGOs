// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"go/constant"
	. "internal/types/errors"
)

// LoGo/s comptime array introspection (SPEC Sec 2.5, T-205):
// comptime.IsArray[T]() is a const-if predicate, comptime.Len[T]() a
// layout constant, and comptime.Elem[T] a type form. All three see T
// through the const-view and read-only-descendant wrappers that
// comptime.IsStruct sees through.

// logosComptimeArray returns the array type that comptime.IsArray,
// comptime.Len and comptime.Elem see in t, or nil when t is not an
// array under those wrappers.
func logosComptimeArray(t Type) *Array {
	for {
		switch u := Unalias(t).(type) {
		case *ConstView:
			t = u.Elem
		case *ReadonlyDescendants:
			t = u.Elem
		default:
			a, _ := t.Underlying().(*Array)
			return a
		}
	}
}

// logosComptimeElemSel reports whether e is the selector comptime.Elem.
func (check *Checker) logosComptimeElemSel(e syntax.Expr) (*syntax.SelectorExpr, *PkgName, bool) {
	sel, ok := e.(*syntax.SelectorExpr)
	if !ok || sel.Sel.Value != "Elem" {
		return nil, nil, false
	}
	name, ok := sel.X.(*syntax.Name)
	if !ok {
		return nil, nil, false
	}
	_, obj := check.lookupScope(name.Value)
	pn, ok := obj.(*PkgName)
	if !ok || pn.Imported() != logosComptimePkg {
		return nil, nil, false
	}
	return sel, pn, true
}

// logosComptimeElemType answers comptime.Elem[X] in type position. In a
// comptime position it names the element type of the array X, the type
// of v[i] for a value v of type X. While X is still a type parameter or
// the unbound f.Type of a const for, the element type is unknown to this
// check: it is approximated by any, like an unbound f.Type, and recorded
// as pending so that predicates and layout calls over it defer as well.
func (check *Checker) logosComptimeElemType(e *syntax.IndexExpr) (Type, bool) {
	if !check.conf.Logos {
		return nil, false
	}
	sel, pn, ok := check.logosComptimeElemSel(e.X)
	if !ok {
		return nil, false
	}
	check.recordUse(sel.X.(*syntax.Name), pn)
	check.usedPkgNames[pn] = true
	check.recordUse(sel.Sel, check.logosComptimeObj("Elem"))
	delete(check.logosElemPending, e)
	if !check.logosComptimePosition() {
		check.error(syntax.StartPos(e), InvalidPkgUse, "[comptime::runtime_use] comptime.Elem is compile-time only")
		return Typ[Invalid], true
	}
	targs := syntax.UnpackListExpr(e.Index)
	if len(targs) != 1 {
		check.errorf(e.Index, WrongTypeArgCount, "comptime.Elem takes exactly one type argument, have %d", len(targs))
		return Typ[Invalid], true
	}
	targ := check.varType(targs[0])
	switch {
	case !isValid(targ):
		return Typ[Invalid], true
	case isTypeParam(logosTypeKindBase(targ)) || check.logosComptimeTypePending(targs[0]) || check.logosComptimeArrayElemPending(targs[0]):
		if check.logosElemPending == nil {
			check.logosElemPending = make(map[syntax.Expr]bool)
		}
		check.logosElemPending[e] = true
		return logosComptimeAny, true
	}
	a := logosComptimeArray(targ)
	if a == nil {
		check.errorf(targs[0], InvalidTypeArg, "[comptime::not_array] comptime.Elem needs an array type, have %s", targ)
		return Typ[Invalid], true
	}
	return logosReadonlyProject(targ, a.Elem(), false), true
}

// logosLenCall folds comptime.Len[X]() for an array X whose shape this
// check knows. The length does not depend on the element type, so [2]T
// folds to 2 while T is still a type parameter.
func (check *Checker) logosLenCall(x *operand, targExpr syntax.Expr, targ Type) bool {
	a := logosComptimeArray(targ)
	if a == nil {
		check.errorf(targExpr, InvalidTypeArg, "[comptime::not_array] comptime.Len needs an array type, have %s", targ)
		x.invalidate()
		return true
	}
	x.mode_ = constant_
	x.typ_ = Typ[UntypedInt]
	x.val = constant.MakeInt64(a.Len())
	return true
}

// logosComptimeTypePending reports whether the comptime type form e
// names a type that this check approximates: the f.Type of a const for
// whose loop is not checked per concrete field, or comptime.Elem over
// such a form or over a type parameter. Parentheses and const views
// around the form keep it pending, as the predicates see through them.
func (check *Checker) logosComptimeTypePending(e syntax.Expr) bool {
	for {
		switch w := e.(type) {
		case *syntax.ParenExpr:
			e = w.X
		case *syntax.ConstType:
			e = w.Elem
		default:
			if check.logosGenericFieldType(e) || check.logosElemPending[e] {
				return true
			}
			name, ok := e.(*syntax.Name)
			if !ok {
				return false
			}
			_, obj := check.lookupScope(name.Value)
			tname, ok := obj.(*TypeName)
			return ok && check.logosElemAlias[tname]
		}
	}
}

// logosComptimeArrayElemPending reports whether e names an array type
// whose element is still pending: a known shape wrapped around a
// pending comptime form, as in [1]comptime.Elem[T], or a local alias
// or defined type that names such a shape. Projecting that element
// must stay pending so an outer comptime.Elem over it waits for
// instantiation instead of reading the approximated any as a resolved
// non-array. Only Elem consults this; IsArray and Len still answer
// the known shape eagerly.
func (check *Checker) logosComptimeArrayElemPending(e syntax.Expr) bool {
	for {
		switch w := e.(type) {
		case *syntax.ParenExpr:
			e = w.X
		case *syntax.ConstType:
			e = w.Elem
		case *syntax.ArrayType:
			return check.logosComptimeTypePending(w.Elem) || check.logosComptimeArrayElemPending(w.Elem)
		case *syntax.Name:
			_, obj := check.lookupScope(w.Value)
			tname, ok := obj.(*TypeName)
			return ok && check.logosPendingArray[tname]
		default:
			return false
		}
	}
}
