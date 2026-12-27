// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"go/constant"
	. "internal/types/errors"
)

// LoGo/s M7-S2/M7-S3 comptime call positions (SPEC Sec 2.5, T-205).
// callExpr calls in through one hook line. Values of the virtual
// package exist only at compile time: Fields serves const-for ranges
// (checked by the const-for checker, never here), type-kind predicates serve
// `const if` conditions (folded here), and every other call position
// reports [comptime::runtime_use], except a live comptime.Error, which
// fails compilation with its message.

// logosPredState is the `const if` condition context: depth counts the
// condition expressions being checked, and calls holds the predicate
// calls whose answer waits for an instantiation.
type logosPredState struct {
	depth int
	calls map[*syntax.CallExpr]bool
}

// logosComptimeCall vets one call for compile-time-only placement. It
// reports whether it answered the call itself: a type-kind predicate in
// a `const if` condition becomes a constant (or a deferred value inside
// a comptime generic). Every other call keeps the normal check, so the
// arguments and results are still typed; Error messages go out through a
// deferred check that reads the checked constant, keeping error matching
// per-line. ViewAs keeps the normal check under its own M7-S5
// validation, and unknown names keep the upstream undefined-selector
// diagnostic.
func (check *Checker) logosComptimeCall(x *operand, call *syntax.CallExpr) bool {
	sel, fname, ok := check.logosComptimeQualifier(call)
	if !ok {
		return false
	}
	if check.logosComptimeCallee == nil {
		check.logosComptimeCallee = make(map[*syntax.SelectorExpr]bool)
	}
	check.logosComptimeCallee[sel] = true
	check.recordUse(sel.Sel, check.logosComptimeObj(fname))
	if name, ok := sel.X.(*syntax.Name); ok {
		if _, obj := check.lookupScope(name.Value); obj != nil {
			check.recordUse(name, obj)
			if pn, ok := obj.(*PkgName); ok {
				check.usedPkgNames[pn] = true
			}
		}
	}
	switch {
	case isLogosTypeKindPred(fname) && check.logosPred.depth > 0 && check.logosTypeKind(x, call, fname):
		return true
	case isLogosLayoutName(fname) && check.logosLayoutCall(x, call, fname):
		return true
	case isLogosMetaName(fname) && check.logosMetaCall(x, call, fname):
		return true
	case fname == "TypeOf" && check.logosTypeOfCall(x, call):
		return true
	case fname == "Fields", isLogosTypeKindPred(fname), fname == "TypeOf",
		fname == "Len", fname == "SizeOf", fname == "AlignOf", fname == "HasPointers",
		fname == "HasUnexported", isLogosMetaName(fname):
		check.errorf(syntax.StartPos(call), InvalidPkgUse, "[comptime::runtime_use] comptime.%s is compile-time only", fname)
	// Invariant (deferred error): Error messages go out through a
	// deferred check reading the checked constant, keeping per-line matching.
	case fname == "Error":
		check.logosComptimeError(call)
	}
	return false
}

func (check *Checker) logosComptimeValueUse(e *syntax.SelectorExpr, obj Object) {
	fname, ok := logosComptimeFunc(obj)
	if !ok || fname == "ViewAs" || check.logosComptimeCallee[e] {
		return
	}
	check.errorf(syntax.StartPos(e), InvalidPkgUse, "[comptime::runtime_use] comptime.%s is compile-time only", fname)
}

// logosTypeKind answers IsStruct, IsArray, IsInterface, IsPointer, IsSlice,
// and IsMap in a const-if condition. A concrete X gives an untyped boolean
// constant.
func (check *Checker) logosTypeKind(x *operand, call *syntax.CallExpr, name string) bool {
	idx, ok := call.Fun.(*syntax.IndexExpr)
	if !ok || len(call.ArgList) != 0 {
		return false
	}
	targs := syntax.UnpackListExpr(idx.Index)
	if len(targs) != 1 {
		return false
	}
	targ := check.varType(targs[0])
	for {
		u := Unalias(targ)
		if cv, ok := u.(*ConstView); ok {
			targ = cv.Elem
			continue
		}
		if rd, ok := u.(*ReadonlyDescendants); ok {
			targ = rd.Elem
			continue
		}
		break
	}
	x.expr = call
	switch {
	case !isValid(targ):
		x.invalidate()
	case logosComptimeUnknown(targ):
		if name == "IsPointer" || name == "IsSlice" || name == "IsMap" {
			check.errorf(targs[0], InvalidTypeArg, "[comptime::not_concrete] comptime.%s requires a concrete type argument, have %s", name, targ)
			x.invalidate()
			return true
		}
		x.mode_ = value
		x.typ_ = Typ[Bool]
		if check.logosPred.calls == nil {
			check.logosPred.calls = make(map[*syntax.CallExpr]bool)
		}
		check.logosPred.calls[call] = true
	default:
		matches := false
		switch name {
		case "IsStruct":
			_, matches = targ.Underlying().(*Struct)
		case "IsArray":
			matches = logosComptimeArray(targ) != nil
		case "IsInterface":
			matches = logosInterfaceType(targ)
		case "IsPointer":
			matches = logosComptimePointer(targ)
		case "IsSlice":
			matches = logosComptimeSlice(targ)
		case "IsMap":
			matches = logosComptimeMap(targ)
		default:
			panic("unexpected comptime type-kind predicate")
		}
		x.mode_ = constant_
		x.typ_ = Typ[UntypedBool]
		x.val = constant.MakeBool(matches)
	}
	return true
}

// Read-only wrappers change access, not the interface value's dynamic type. An
// option the lowering keeps bare erases to its payload, so the predicate
// answers for the payload; a wrapped option is a struct, not an interface.
func logosInterfaceType(t Type) bool {
	for {
		switch u := Unalias(t).Underlying().(type) {
		case *ConstView:
			t = u.Elem
		case *ReadonlyDescendants:
			t = u.Elem
		case *Option:
			if !LogosOptionIsBare(u.Elem) {
				return false
			}
			t = u.Elem
		case *Interface:
			return true
		default:
			return false
		}
	}
}

func (check *Checker) logosTypeOfCall(x *operand, call *syntax.CallExpr) bool {
	if !check.logosComptimeInGeneric() && check.logosCtSubst == nil {
		return false
	}
	idx, ok := call.Fun.(*syntax.IndexExpr)
	if !ok || len(call.ArgList) != 0 {
		return false
	}
	targs := syntax.UnpackListExpr(idx.Index)
	if len(targs) != 1 {
		return false
	}
	targ := check.varType(targs[0])
	x.expr = call
	if !isValid(targ) {
		x.invalidate()
		return true
	}
	obj := check.logosComptimeObj("Type")
	tn, ok := obj.(*TypeName)
	if !ok || tn.Type() == nil {
		return false
	}
	x.mode_ = value
	x.typ_ = tn.Type()
	if isTypeParam(targ) {
		if check.logosTypeOfDeferred == nil {
			check.logosTypeOfDeferred = make(map[syntax.Expr]bool)
		}
		check.logosTypeOfDeferred[call.Fun] = true
	}
	if check.logosCtSubst != nil && !isTypeParam(targ) {
		if check.logosTypeOfFact == nil {
			check.logosTypeOfFact = make(map[syntax.Expr]Type)
		}
		check.logosTypeOfFact[call] = targ
	}
	return true
}

func (check *Checker) logosPredOnly(e syntax.Expr, calls map[*syntax.CallExpr]bool) bool {
	switch e := e.(type) {
	case *syntax.ParenExpr:
		return check.logosPredOnly(e.X, calls)
	case *syntax.Operation:
		switch e.Op {
		case syntax.Not, syntax.AndAnd, syntax.OrOr, syntax.Eql, syntax.Neq:
			return check.logosPredOnly(e.X, calls) && (e.Y == nil || check.logosPredOnly(e.Y, calls))
		}
	case *syntax.CallExpr:
		if calls[e] {
			return true
		}
	}
	return check.logosConstLeaf(e)
}

func (check *Checker) logosChecked(e syntax.Expr) (Type, constant.Value, bool) {
	if m := check.Info.Types; m != nil {
		tv, ok := m[e]
		return tv.Type, tv.Value, ok
	}
	if check.Info.StoreTypesInSyntax {
		if tv := e.GetTypeInfo(); tv.Type != nil {
			return tv.Type, tv.Value, true
		}
	}
	return nil, nil, false
}

func (check *Checker) logosConstLeaf(e syntax.Expr) bool {
	if _, val, ok := check.logosChecked(e); ok && val != nil {
		return true
	}
	info, ok := check.untyped[e]
	return ok && info.val != nil
}

func (check *Checker) logosComptimeInGeneric() bool {
	if check.logosCtSubst != nil {
		return false
	}
	if check.sig != nil && check.sig.TypeParams().Len() > 0 {
		return true
	}
	for _, sig := range check.logosFuncSigs {
		if sig != nil && sig.TypeParams().Len() > 0 {
			return true
		}
	}
	return false
}

func (check *Checker) logosComptimeError(call *syntax.CallExpr) {
	generic := check.logosComptimeInGeneric()
	dead := check.logosDead(check.logosCurStmt) || check.logosCtDeclCheck
	switchTail := check.logosErrorAfterTerminatingSwitch()
	var arg syntax.Expr
	if len(call.ArgList) == 1 {
		arg = call.ArgList[0]
	}
	if switchTail && arg != nil && !generic && !dead {
		if check.Info.LogosCtSilentError == nil {
			check.Info.LogosCtSilentError = make(map[*syntax.CallExpr]bool)
		}
		check.Info.LogosCtSilentError[call] = true
	}
	check.later(func() {
		if arg == nil || generic || dead {
			return
		}
		typ, val, ok := check.logosChecked(arg)
		if !ok || !isValid(typ) || !isString(typ) {
			return
		}
		if val == nil || val.Kind() != constant.String {
			check.error(arg.Pos(), InvalidConstInit, "[comptime::error_not_constant] comptime.Error needs a constant message")
			return
		}
		if switchTail {
			return
		}
		at := arg.Pos()
		if check.logosCtSubst != nil && len(check.logosCtPos) > 0 {
			at = check.logosCtPos[len(check.logosCtPos)-1]
		}
		check.errorf(at, InvalidConstInit, "[comptime::error] %s", constant.StringVal(val))
	}).describef(call, "comptime.Error %s", call.Pos())
}

func (check *Checker) logosErrorAfterTerminatingSwitch() bool {
	if check.logosCtSubst == nil || check.logosCtDeclCheck || check.logosFieldBind != nil {
		return false
	}
	fdecl := check.logosCtFuncDecl
	cur := check.logosCurStmt
	if fdecl == nil || cur == nil || fdecl.Body == nil {
		return false
	}
	var list []syntax.Stmt
	var found bool
	at := func(stmts []syntax.Stmt) {
		if found {
			return
		}
		for _, s := range stmts {
			if s == cur {
				list = stmts
				found = true
				return
			}
		}
	}
	syntax.Inspect(fdecl.Body, func(n syntax.Node) bool {
		if found {
			return false
		}
		switch t := n.(type) {
		case *syntax.BlockStmt:
			at(t.List)
		case *syntax.CaseClause:
			at(t.Body)
		case *syntax.CommClause:
			at(t.Body)
		case *syntax.ConstSwitchStmt:
			for _, c := range t.Cases {
				at(c.Body)
			}
		}
		return !found
	})
	if !found {
		return false
	}
	idx := -1
	for i, s := range list {
		if s == cur {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return false
	}
	for i := idx - 1; i >= 0; i-- {
		if _, ok := list[i].(*syntax.LabeledStmt); ok {
			return false
		}
		if cs, ok := list[i].(*syntax.ConstSwitchStmt); ok {
			if check.logosTerminatingConstSwitch(cs) {
				return true
			}
			continue
		}
		if check.isTerminating(list[i], "") {
			continue
		}
	}
	return false
}
