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
		switch u := Unalias(t).Underlying().(type) {
		case *ConstView:
			t = u.Elem
		case *ReadonlyDescendants:
			t = u.Elem
		default:
			a, _ := u.(*Array)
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
// When X is a known shape of two or more dimensions around such a form,
// as in [1][2]comptime.Elem[T], the element keeps its known shape and
// only its own pending element stays recorded.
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
	delete(check.logosElemShape, e)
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
	dims := check.logosComptimePendingDims(targs[0])
	switch {
	case !isValid(targ):
		return Typ[Invalid], true
	case isTypeParam(logosTypeKindBase(targ)) || check.logosComptimeTypePending(targs[0]) || dims == 1:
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
	if dims > 1 {
		if check.logosElemShape == nil {
			check.logosElemShape = make(map[syntax.Expr]int)
		}
		check.logosElemShape[e] = dims - 1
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

// logosComptimePendingDims reports how many known array dimensions
// wrap a pending comptime form in e: 1 for [1]comptime.Elem[T], 2 for
// [1][2]comptime.Elem[T], and 0 when e is no such shape, as for
// comptime.Elem[T] itself or a concrete array. Local aliases, defined
// types, and comptime.Elem projections of such shapes keep their
// count. IsArray and Len answer the known shape eagerly. comptime.Elem
// over a single dimension waits for instantiation instead of reading
// the approximated any as a resolved non-array.
func (check *Checker) logosComptimePendingDims(e syntax.Expr) int {
	for {
		switch w := e.(type) {
		case *syntax.ParenExpr:
			e = w.X
		case *syntax.ConstType:
			e = w.Elem
		case *syntax.ArrayType:
			if check.logosComptimeTypePending(w.Elem) {
				return 1
			}
			if n := check.logosComptimePendingDims(w.Elem); n > 0 {
				return n + 1
			}
			return 0
		case *syntax.Name:
			_, obj := check.lookupScope(w.Value)
			tname, _ := obj.(*TypeName)
			return check.logosPendingArray[tname]
		default:
			return check.logosElemShape[e]
		}
	}
}

// logosComptimeLayoutPending reports whether the storage of the type
// form e holds a pending comptime form, so that its size, alignment,
// and pointer and unexported-field facts are not known until the
// instantiation or the field: e is such a form, or an array, struct,
// tuple, option, or const view stores one inline, or e instantiates a
// generic type or projects comptime.Elem with such a form as its type
// argument. Local aliases and defined types of such forms count too.
// A pointer, slice, map, channel, function, or interface holds only a
// reference, so its layout does not depend on the element.
func (check *Checker) logosComptimeLayoutPending(e syntax.Expr) bool {
	if check.logosComptimeTypePending(e) {
		return true
	}
	switch w := e.(type) {
	case *syntax.ParenExpr:
		return check.logosComptimeLayoutPending(w.X)
	case *syntax.ConstType:
		return check.logosComptimeLayoutPending(w.Elem)
	case *syntax.OptionType:
		return check.logosComptimeLayoutPending(w.Elem)
	case *syntax.ArrayType:
		return check.logosComptimeLayoutPending(w.Elem)
	case *syntax.StructType:
		return check.logosComptimeFieldsPending(w.FieldList)
	case *syntax.TupleType:
		return check.logosComptimeFieldsPending(w.Fields)
	case *syntax.IndexExpr:
		for _, targ := range syntax.UnpackListExpr(w.Index) {
			if check.logosComptimeLayoutPending(targ) {
				return true
			}
		}
	case *syntax.Name:
		_, obj := check.lookupScope(w.Value)
		if tname, ok := obj.(*TypeName); ok {
			_, held := check.logosPendingArray[tname]
			return held
		}
	}
	return false
}

func (check *Checker) logosComptimeFieldsPending(fields []*syntax.Field) bool {
	for _, f := range fields {
		if check.logosComptimeLayoutPending(f.Type) {
			return true
		}
	}
	return false
}
