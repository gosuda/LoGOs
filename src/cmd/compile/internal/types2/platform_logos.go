// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	. "internal/types/errors"
	"slices"
	"strings"
)

// LoGo/s M3 non-nil pointer zero-value rules (SPEC Sec 2.2, T-202).
// Upstream files call in through hook lines only: decl.go, literals.go,
// builtins.go, assignments.go. Every rule applies only with Config.Logos.
// S5 (platform pointers) builds on logosIsNonNilPointer and
// logosMissingNonNilField; platform values are never compile-time nil,
// so logosNilToNonNil stays valid under S5.

const (
	logosNilToNonNil  = "[correctness::nil_to_nonnil]"
	logosNonNilUninit = "[correctness::nonnil_uninitialized]"
)

// logosIsNonNilPointer reports whether t is a non-nil pointer type in
// .lgo code: a locally-spelled *Pointer. Type parameters are exempt
// (`var t T` is allowed); imported named types are platform pointers
// (T-202) and stay opaque; option types (M3-S2) are never a bare
// *Pointer.
func (check *Checker) logosIsNonNilPointer(t Type) bool {
	t, _, _ = logosReadonlyBase(t)
	if t == nil || isTypeParam(t) || check.logosOpaqueType(t) {
		return false
	}
	_, ok := t.Underlying().(*Pointer)
	return ok
}

// logosOpaqueType reports whether t is a named type declared outside the
// current package or in one of its cgo-generated Go files (M20-S0: the
// C.struct_x types of _cgo_gotypes.go). Its interior (e.g. Go pointer
// fields) is platform territory: nilable, with no zero-value rules.
func (check *Checker) logosOpaqueType(t Type) bool {
	t, _, _ = logosReadonlyBase(t)
	n, _ := t.(*Named)
	return n != nil && n.obj != nil && (n.obj.pkg != check.pkg || logosGoModePos(n.obj.pos))
}

// logosZeroNeedsInit reports whether the zero value of t is illegal in
// .lgo code: t is or transitively holds a non-nil pointer.
func (check *Checker) logosZeroNeedsInit(t Type, seen map[Type]bool) bool {
	t, _, _ = logosReadonlyBase(t)
	if t == nil || isTypeParam(t) || check.logosOpaqueType(t) {
		return false
	}
	if check.logosIsNonNilPointer(t) {
		return true
	}
	u := t.Underlying()
	if u == nil || isTypeParam(u) {
		return false
	}
	switch u := u.(type) {
	case *Array:
		return check.logosZeroNeedsInit(u.elem, seen)
	case *Struct:
		return check.logosMissingNonNilField(u, seen) != nil
	}
	return false
}

// logosMissingNonNilField returns the first direct field of st that
// transitively needs initialization, or nil. Only direct fields are
// reported, so the diagnostic names the field and its type.
func (check *Checker) logosMissingNonNilField(st *Struct, seen map[Type]bool) *Var {
	if seen == nil {
		seen = make(map[Type]bool)
	}
	for _, fld := range st.fields {
		ft, _, _ := logosReadonlyBase(fld.typ)
		if !isValid(ft) || isTypeParam(ft) || check.logosOpaqueType(ft) {
			continue
		}
		if check.logosIsNonNilPointer(ft) {
			return fld
		}
		if su, _ := ft.Underlying().(*Struct); su != nil {
			if seen[ft] {
				continue
			}
			seen[ft] = true
			if check.logosMissingNonNilField(su, seen) != nil {
				return fld
			}
		} else if au, _ := ft.Underlying().(*Array); au != nil {
			if check.logosZeroNeedsInit(au.elem, seen) {
				return fld
			}
		}
	}
	return nil
}

// logosZeroDecl rejects an uninitialized variable declaration whose type
// has no legal zero value. Errors report at the declared name.
func (check *Checker) logosZeroDecl(obj *Var) {
	if !check.isLogosFile(obj) || obj.name == "_" || !isValid(obj.typ) {
		return
	}
	if isTypeParam(obj.typ) || check.logosOpaqueType(obj.typ) {
		return // `var t T` for a type parameter or an imported named type is allowed.
	}
	if check.logosIsNonNilPointer(obj.typ) {
		check.errorf(obj.pos, BadDecl, "%s var %s %s needs a value; non-nil pointers have no zero value", logosNonNilUninit, obj.name, obj.typ)
		return
	}
	var missing *Var
	base, _, _ := logosReadonlyBase(obj.typ)
	if u, _ := base.Underlying().(*Struct); u != nil {
		missing = check.logosMissingNonNilField(u, nil)
	} else if u, _ := base.Underlying().(*Array); u != nil {
		if check.logosZeroNeedsInit(u.elem, nil) {
			check.errorf(obj.pos, BadDecl, "%s var %s %s needs initializers; non-nil pointer elements have no zero value", logosNonNilUninit, obj.name, obj.typ)
			return
		}
	}
	if missing != nil {
		check.errorf(obj.pos, BadDecl, "%s field %s.%s (type %s) needs a value", logosNonNilUninit, obj.typ, missing.name, missing.typ)
	}
}

// logosZeroLitAdmit admits an empty composite literal with a
// non-composite underlying — T{} for a type parameter, int{}, an elided
// {} element — as the zero value of the type, recording it in
// Info.LogosZeroLit so the lowering respells it as *new(T). Composite
// kinds (struct/array/slice/map) keep the ordinary literal path: T ~map,
// T ~struct, or a concrete Cfg{} builds a real default-applied literal.
// A comptime generic copy re-checks the substituted text as the concrete
// type argument.
func (check *Checker) logosZeroLitAdmit(x *operand, e *syntax.CompositeLit, typ, base Type) bool {
	if !check.conf.Logos || len(e.ElemList) != 0 {
		return false
	}
	u, _ := commonUnder(base, nil)
	switch u.(type) {
	case *Struct, *Array, *Slice, *Map:
		return false
	}
	x.mode_ = value
	x.typ_ = typ
	if check.Info.LogosZeroLit == nil {
		check.Info.LogosZeroLit = make(map[syntax.Expr]bool)
	}
	check.Info.LogosZeroLit[e] = true
	return true
}

// logosZeroLiteral rejects a struct composite literal that leaves a
// non-nil pointer field empty. Positional forms are left to the upstream
// arity check. Errors report at the literal.
func (check *Checker) logosZeroLiteral(e *syntax.CompositeLit, typ, base Type) {
	if !check.isLogosFile(e) || typ == nil || base == nil {
		return
	}
	u, _ := commonUnder(base, nil)
	st, _ := u.(*Struct)
	if st == nil || !isValid(base) || check.logosOpaqueType(base) {
		return
	}
	if len(e.ElemList) > 0 {
		if _, ok := e.ElemList[0].(*syntax.KeyValueExpr); !ok {
			return
		}
	}
	provided := make(map[string]bool, len(e.ElemList))
	for _, e := range e.ElemList {
		if kv, _ := e.(*syntax.KeyValueExpr); kv != nil {
			if key, _ := kv.Key.(*syntax.Name); key != nil {
				provided[key.Value] = true
			}
		}
	}
	seen := make(map[Type]bool)
	for _, fld := range st.fields {
		if !provided[fld.name] && isValid(fld.typ) && !isTypeParam(fld.typ) && check.logosZeroNeedsInit(fld.typ, seen) {
			check.errorf(e, InvalidLit, "%s field %s.%s (type %s) needs a value", logosNonNilUninit, base, fld.name, fld.typ)
			return
		}
	}
}

// logosZeroMakeElem reports whether T is a slice whose elements have no
// legal zero value: the shared gate for the make hooks below.
func (check *Checker) logosZeroMakeElem(T Type) bool {
	// Reached only from logosZeroMake, which already gates on the call
	// position; the shape check below carries no position of its own.
	if !isValid(T) {
		return false
	}
	base, _, _ := logosReadonlyBase(T)
	u, _ := base.Underlying().(*Slice)
	return u != nil && check.logosZeroNeedsInit(u.elem, nil)
}

// logosZeroMake rejects `make([]*T, n)` or `make([]*T, c)` when the
// length exceeds 0: constant length reports the bound, non-constant
// length reports unconditionally. `make([]*T, 0, n)` is allowed.
// Errors report at the length argument.
func (check *Checker) logosZeroMake(call *syntax.CallExpr, T Type) {
	if !check.isLogosFile(call) || !check.logosZeroMakeElem(T) || len(call.ArgList) < 2 {
		return
	}
	_, length := check.index(call.ArgList[1], -1)
	if length > 0 {
		check.errorf(call.ArgList[1], InvalidMake, "%s make of %s with length %d would leave non-nil elements without values; use length 0", logosNonNilUninit, T, length)
		return
	}
	if length == 0 {
		return
	}
	check.errorf(call.ArgList[1], InvalidMake, "%s make of %s with non-constant length would leave non-nil elements without values; use length 0", logosNonNilUninit, T)
}

// logosZeroNew rejects `new(T)` when T has no legal zero value. Only the
// type form is hooked; `new(expr)` initializes from its argument. Errors
// report at the type argument.
func (check *Checker) logosZeroNew(arg syntax.Expr, T Type) {
	if !check.isLogosFile(arg) || !isValid(T) || isTypeParam(T) || check.logosOpaqueType(T) {
		return
	}
	if check.logosIsNonNilPointer(T) {
		check.errorf(arg, BadDecl, "%s new(%s) would leave a non-nil pointer without a value", logosNonNilUninit, T)
		return
	}
	base, _, _ := logosReadonlyBase(T)
	if st, _ := base.Underlying().(*Struct); st != nil {
		if missing := check.logosMissingNonNilField(st, nil); missing != nil {
			check.errorf(arg, BadDecl, "%s field %s.%s (type %s) needs a value", logosNonNilUninit, T, missing.name, missing.typ)
		}
	} else if au, _ := base.Underlying().(*Array); au != nil {
		if check.logosZeroNeedsInit(au.elem, nil) {
			check.errorf(arg, BadDecl, "%s new(%s) would leave non-nil elements without values", logosNonNilUninit, T)
		}
	}
}

type assignmentSlot struct {
	result    resultSlot
	goPointer bool
}

type literalMethod struct {
	call     *syntax.CallExpr
	selector *syntax.SelectorExpr
	fn       *Func
	kind     SelectionKind
}

func (check *Checker) logosGoPointerParam(call *syntax.CallExpr, i int) bool {
	var fn *Func
	var kind SelectionKind
	if sel := check.Selections[logosCallSelector(call.Fun)]; sel != nil {
		fn, _ = sel.Obj().(*Func)
		kind = sel.Kind()
	} else if method := check.logosLiteralMethod; method.call == call && method.fn != nil {
		fn, kind = method.fn, method.kind
	} else {
		fn = check.logosFuncOfExpr(call.Fun)
	}
	if fn == nil || !check.logosIsGoPkg(fn.Pkg()) {
		return false
	}
	sig := fn.Origin().Signature()
	if recv := sig.Recv(); recv != nil {
		if kind != MethodVal && kind != MethodExpr || IsInterface(recv.Type()) {
			return false
		}
		if kind == MethodExpr {
			i--
		}
	}
	if i < 0 {
		return false
	}
	params := sig.Params()
	if sig.Variadic() && !hasDots(call) && i >= params.Len()-1 {
		rest := params.At(params.Len() - 1).Type().(*Slice)
		_, ok := Unalias(rest.Elem()).(*Pointer)
		return ok
	}
	if i >= params.Len() {
		return false
	}
	_, ok := Unalias(params.At(i).Type()).(*Pointer)
	return ok
}

// logosNilToNonNil rejects storing the nil literal into a declared
// non-nil location. Only compile-time nils report; typed values stay
// silent for the S5 run-time check. It returns true when it reported.
func (check *Checker) logosNilToNonNil(x *operand, T Type, slot assignmentSlot) bool {
	if !check.isLogosFile(x) || !x.isNil() || !isValid(T) {
		return false
	}
	if slot.goPointer || !check.logosIsNonNilPointer(T) {
		return false
	}
	check.errorf(x, IncompatibleAssign, "%s cannot assign nil to non-nil %s", logosNilToNonNil, T)
	x.invalidate()
	return true
}

// ---- M3-S5 platform pointers (SPEC Sec 2.2, T-202) ----
//
// A pointer-typed value produced by a Go-mode declaration (the standard
// library, every other Go package, cgo) is a platform pointer:
// dereference and == nil/!= nil compile with no proof, and storing it
// into a declared non-nil *T location wraps the stored expression in
// logos/rt.MustNonNil (panics with file:line on nil). Provenance is
// operand derivation, not a type: Checker maps track Go-derived vars
// and synthetic tuple dummies, while calls, fields, globals, and
// elements resolve on demand. Info.LogosChecks records one entry per
// store site for the lowering (logos/platform.go).
//
// Hooks: assignments.go (assignment store check, initVar inherit,
// assignVar LHS scope), expr.go (multiExpr tuple dummies), call.go
// (Go-callee argument scope), option_logos.go (option to Go pointer).

// LogosCheck records one MustNonNil site: the stored expression (the
// key of Info.LogosChecks) held a platform pointer for declared
// non-nil Target. The lowering wraps the key in
// _logos_rt.MustNonNil(expr, "<type>", &site).
type LogosCheck struct {
	Target  Type
	Results map[int]Type
}

// logosIsCgoName reports whether name is a cgo-generated declaration
// (from _cgo_gotypes.go, living in the current package): such objects
// are platform declarations despite their local package.
func logosIsCgoName(name string) bool {
	for _, p := range cgoPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// LogosImportedIsLogos reports whether the package at path was compiled
// from loGo/s source (its export facts carry no lang go record). It is
// set by cmd/compile/internal/logos/facts; a nil hook or a path without
// facts fails safe to Go.
var LogosImportedIsLogos func(path string) bool

// LogosImportedDerivedVar reports whether the named exported variable
// of the package at path was marked holding a Go-derived value when it
// was compiled (a `derived` export-facts record). It is set by
// cmd/compile/internal/logos/facts; a nil hook or a missing record
// fails safe to not-derived.
var LogosImportedDerivedVar func(path, object string) bool

// LogosPkgDerived reports whether the package-scope variable name was
// stamped Go-derived while pkg was checked. The facts writer reads it
// to emit `derived` records.
func LogosPkgDerived(pkg *Package, name string) bool {
	return pkg != nil && pkg.logosDerived[name]
}

// LogosDerivedVarNames returns the sorted names of the package-scope
// variables stamped holding Go-derived values. The noder carries the
// names across a logos recheck, which rebuilds the package.
func LogosDerivedVarNames(pkg *Package) []string {
	if pkg == nil || len(pkg.logosDerived) == 0 {
		return nil
	}
	names := make([]string, 0, len(pkg.logosDerived))
	for name := range pkg.logosDerived {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// LogosStampDerived restores derived-var names on a package rebuilt by
// a recheck pass, which runs without logos marking.
func LogosStampDerived(pkg *Package, names []string) {
	if pkg == nil || len(names) == 0 {
		return
	}
	if pkg.logosDerived == nil {
		pkg.logosDerived = make(map[string]bool, len(names))
	}
	for _, name := range names {
		pkg.logosDerived[name] = true
	}
}

// logosImportedDerived reports whether obj is an exported variable of
// an imported loGo/s package whose declaration carried a Go-derived
// initializer. Go-mode objects and same-package vars are answered
// elsewhere.
func (check *Checker) logosImportedDerived(obj Object) bool {
	v, ok := obj.(*Var)
	if !ok || v.pkg == nil || v.pkg == check.pkg || check.logosIsGoPkg(v.pkg) {
		return false
	}
	return LogosImportedDerivedVar != nil && LogosImportedDerivedVar(v.pkg.Path(), v.Name())
}

// logosOpaqueReceiver reports whether t is or points to an opaque named
// type: an imported or cgo-generated named type is platform territory
// (its fields keep the nullable contract) whichever language mode
// declared it.
func (check *Checker) logosOpaqueReceiver(t Type) bool {
	if p, ok := Unalias(t).(*Pointer); ok {
		t = p.Elem()
	}
	return check.logosOpaqueType(t)
}

// logosIsGoPkg reports whether pkg is a Go-mode package for the
// platform-pointer rules: any package other than the one being checked
// that was not compiled from loGo/s source. Packages without export
// facts (plain Go, or archives from before the facts member existed)
// fail safe to Go.
func (check *Checker) logosIsGoPkg(pkg *Package) bool {
	if pkg == nil || pkg == check.pkg {
		return false
	}
	if LogosImportedIsLogos != nil && LogosImportedIsLogos(pkg.Path()) {
		return false
	}
	return true
}

// logosIsGoObj reports whether obj is declared in a Go-mode package,
// or is cgo-generated: named like a cgo declaration or declared in a
// cgo-generated Go file of the package. Universe objects (builtins,
// nil) are never Go-mode.
func (check *Checker) logosIsGoObj(obj Object) bool {
	if obj == nil {
		return false
	}
	if pkg := obj.Pkg(); pkg != nil && check.logosIsGoPkg(pkg) {
		return true
	}
	return logosIsCgoName(obj.Name()) || logosGoModePos(obj.Pos())
}

// logosNameObj returns the object denoted by id. Recorded bindings
// survive scope exit, so lexical lookup is only for names with no
// recorded binding.
func (check *Checker) logosNameObj(id *syntax.Name) Object {
	if id == nil {
		return nil
	}
	if check.Info != nil {
		if obj := check.ObjectOf(id); obj != nil {
			return obj
		}
	}
	return check.lookup(id.Value)
}

// logosFuncOfExpr resolves e to the *Func it denotes, looking through
// parentheses and generic instantiations, or nil for func values,
// builtins, and anything else without a declared function object.
func (check *Checker) logosFuncOfExpr(e syntax.Expr) *Func {
	switch e := syntax.Unparen(e).(type) {
	case *syntax.Name:
		if obj := check.logosNameObj(e); obj != nil {
			if fn, ok := obj.(*Func); ok {
				return fn
			}
		}
		return nil
	case *syntax.IndexExpr:
		return check.logosFuncOfExpr(e.X)
	case *syntax.SelectorExpr:
		if xn, ok := syntax.Unparen(e.X).(*syntax.Name); ok {
			if obj := check.logosNameObj(xn); obj != nil {
				if pn, ok := obj.(*PkgName); ok && pn.imported != nil {
					if exp := pn.imported.scope.Lookup(e.Sel.Value); exp != nil {
						if fn, ok := exp.(*Func); ok {
							return fn
						}
					}
					return nil
				}
			}
		}
		if check.Info != nil {
			if sel := check.Selections[e]; sel != nil {
				if fn, ok := sel.Obj().(*Func); ok {
					return fn
				}
			}
		}
		return nil
	default:
		return nil
	}
}

// logosCalleeIsGo reports whether call targets a Go-mode declaration:
// a cgo call, a package-qualified call into another package, a method
// declared outside .lgo, or a func value held by a Go-derived variable.
// Unresolvable callees count as .lgo (checks apply), matching
// logosIsLgoCall's default.
func (check *Checker) logosCalleeIsGo(call *syntax.CallExpr) bool {
	if call == nil || !check.isLogosFile(call) {
		return false
	}
	if sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr); ok {
		if xn, ok := syntax.Unparen(sel.X).(*syntax.Name); ok {
			if obj := check.logosNameObj(xn); obj != nil {
				if pn, ok := obj.(*PkgName); ok {
					if pn.imported == nil {
						return false
					}
					if pn.imported.cgo || check.logosIsGoPkg(pn.imported) {
						return true
					}
					exp := pn.imported.scope.Lookup(sel.Sel.Value)
					return check.logosImportedDerived(exp)
				}
			}
		}
	}
	if fn := check.logosFuncOfExpr(call.Fun); fn != nil {
		return check.logosIsGoObj(fn)
	}
	if name, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
		if obj := check.logosNameObj(name); obj != nil {
			if v, ok := obj.(*Var); ok && check.logosDerivedVar[v] {
				return true
			}
		}
	}
	return false
}

// logosCalleeDefinitelyGo reports whether call targets a definitely-Go
// callee. Only definitely-Go callees grant argument exemptions because
// a may-be-derived func value may denote local code expecting proven
// non-nil arguments.
func (check *Checker) logosCalleeDefinitelyGo(call *syntax.CallExpr) bool {
	if !check.logosCalleeIsGo(call) {
		return false
	}
	return check.logosExprProvenance(call.Fun) != logosProvMaybe
}

// logosCalleeWasGeneric reports whether call targets a generic function
// (explicitly or implicitly instantiated) or a method of a generic type
// whose declared result mentions a receiver type parameter.
// Type-parameter results instantiated with a non-nil pointer are platform
// pointers.
func (check *Checker) logosCalleeWasGeneric(call *syntax.CallExpr) bool {
	if call == nil || !check.isLogosFile(call) {
		return false
	}
	fn := check.logosFuncOfExpr(call.Fun)
	if fn == nil {
		return false
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if fn.typ == nil {
		return false
	}
	sig, ok := fn.typ.(*Signature)
	if !ok {
		return false
	}
	if sig.TypeParams().Len() > 0 {
		return true
	}
	return check.logosReceiverWasGeneric(call, fn)
}

// logosReceiverWasGeneric reports whether call selects a method of a
// generic type whose declared result is a receiver type parameter.
// The method Func of an instantiation carries the expanded signature, so
// the check reads the declared results and receiver type parameters off
// the origin Func: identical objects by construction. A result
// instantiated with a non-nil pointer then counts as a platform pointer.
// The pointer check itself stays with the callers (logosIsNonNilPointer):
// a method that returns a concrete pointer, or a T instantiated with a
// non-pointer, is not platform.
func (check *Checker) logosReceiverWasGeneric(call *syntax.CallExpr, fn *Func) bool {
	dsig := check.logosMethodDeclSignature(call, fn)
	if dsig == nil {
		return false
	}
	tparams := logosRecvTParams(dsig)
	results := dsig.Results()
	for i := range results.Len() {
		if logosResultIsTParam(tparams, results.At(i).Type()) {
			return true
		}
	}
	return false
}

// logosCallSelector returns the selector expression a call's function
// position denotes, looking through parentheses and one level of
// explicit type arguments (`x.M[T](...)`), or nil for a plain name or
// any other callee shape.
func logosCallSelector(fun syntax.Expr) *syntax.SelectorExpr {
	fun = syntax.Unparen(fun)
	if ix, ok := fun.(*syntax.IndexExpr); ok {
		fun = syntax.Unparen(ix.X)
	}
	sel, ok := fun.(*syntax.SelectorExpr)
	if !ok {
		return nil
	}
	return sel
}

// logosMethodDeclSignature returns the declared signature of the method
// call selects, or nil when the callee is not a method selection or the
// origin Func has no signature.
func (check *Checker) logosMethodDeclSignature(call *syntax.CallExpr, fn *Func) *Signature {
	sel := logosCallSelector(call.Fun)
	if sel == nil || check.Info == nil {
		return nil
	}
	selection := check.Selections[sel]
	if selection == nil {
		return nil
	}
	if _, ok := selection.Obj().(*Func); !ok {
		return nil
	}
	decl := fn.Origin()
	if decl == nil || decl.typ == nil {
		return nil
	}
	dsig, ok := decl.typ.(*Signature)
	if !ok {
		return nil
	}
	return dsig
}

// logosRecvTParams returns the receiver type parameters of a declared
// method signature: the declaring named type's parameters, read directly
// so promoted and interface methods see the declaring type, not the
// operand's. RecvTypeParams is preferred; the receiver's named type is
// the fallback for declarations that leave it empty.
func logosRecvTParams(dsig *Signature) []*TypeParam {
	if rt := dsig.RecvTypeParams(); rt != nil && rt.Len() > 0 {
		return rt.list()
	}
	recv := dsig.Recv()
	if recv == nil {
		return nil
	}
	t := recv.Type()
	if ptr, ok := Unalias(t).(*Pointer); ok {
		t = ptr.base
	}
	named, ok := Unalias(t).(*Named)
	if !ok {
		return nil
	}
	return named.TypeParams().list()
}

// logosResultIsTParam reports whether the declared result type is
// exactly one of the given type parameters, or an alias of one. A
// result that only mentions a parameter inside a composite (say *T)
// is already a non-nil pointer in LoGOs and substitution cannot make
// it nilable.
func logosResultIsTParam(tparams []*TypeParam, t Type) bool {
	for _, tp := range tparams {
		if Unalias(t) == tp {
			return true
		}
	}
	return false
}

// logosCallResultIsTParam reports whether the call's i-th declared
// result is exactly a type parameter of the callee — its own type
// parameters for a generic function, or its receiver's for a method of
// a generic type. Only such results can substitute to a nilable
// pointer.
func (check *Checker) logosCallResultIsTParam(call *syntax.CallExpr, i int) bool {
	if call == nil || !check.isLogosFile(call) {
		return false
	}
	fn := check.logosFuncOfExpr(call.Fun)
	if fn == nil || fn.typ == nil {
		return false
	}
	sig, ok := fn.typ.(*Signature)
	if !ok {
		return false
	}
	dsig := check.logosMethodDeclSignature(call, fn)
	if dsig != nil {
		// A method's declared result is a type-parameter position
		// when it is one of the method's own parameters or one of
		// the receiver's. The instantiated signature has already
		// substituted the receiver's parameters, so the check
		// reads the declaration.
		if i >= dsig.Results().Len() {
			return false
		}
		tparams := dsig.TypeParams().list()
		tparams = append(tparams, logosRecvTParams(dsig)...)
		return logosResultIsTParam(tparams, dsig.Results().At(i).Type())
	}
	if sig.TypeParams().Len() > 0 {
		results := sig.Results()
		return i < results.Len() && logosResultIsTParam(sig.TypeParams().list(), results.At(i).Type())
	}
	return false
}

// logosReceiverTypeArgs returns the type arguments of the named type
// a method call selects on, so substituted parameters count as
// type-parameter positions (platform arguments pass unchecked).
// Only a plain method selection qualifies: an explicitly
// instantiated call (`x.M[T](...)`) resolves its declaration and
// results through logosCallSelector, but its argument exemption stays
// type-only, so a concrete parameter that coincides with a receiver
// argument must keep its nil check. Per-parameter derivation from the
// declaration is future work.
func (check *Checker) logosReceiverTypeArgs(call *syntax.CallExpr) []Type {
	sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
	if !ok || check.Info == nil {
		return nil
	}
	selection := check.Selections[sel]
	if selection == nil {
		return nil
	}
	if _, ok := selection.Obj().(*Func); !ok {
		return nil
	}
	recv := selection.Recv()
	if recv == nil {
		return nil
	}
	if ptr, ok := Unalias(recv).(*Pointer); ok {
		recv = ptr.base
	}
	named, ok := Unalias(recv).(*Named)
	if !ok {
		return nil
	}
	targs := named.TypeArgs()
	if targs == nil || targs.Len() == 0 {
		return nil
	}
	return targs.list()
}

// logosCallIsConversion reports whether e is a type conversion (its
// function position denotes a type name), as opposed to a call.
// Conversions propagate derivation from their single argument.
func (check *Checker) logosCallIsConversion(e *syntax.CallExpr) bool {
	fun := syntax.Unparen(e.Fun)
	if name, ok := fun.(*syntax.Name); ok {
		if obj := check.logosNameObj(name); obj != nil {
			if _, ok := obj.(*TypeName); ok {
				return true
			}
		}
		return false
	}
	if sel, ok := fun.(*syntax.SelectorExpr); ok {
		if xn, ok := syntax.Unparen(sel.X).(*syntax.Name); ok {
			if obj := check.logosNameObj(xn); obj != nil {
				if pn, ok := obj.(*PkgName); ok && pn.imported != nil {
					if exp := pn.imported.scope.Lookup(sel.Sel.Value); exp != nil {
						if _, ok := exp.(*TypeName); ok {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// logosMarkDerivedVar records v as holding a Go-derived value.
func (check *Checker) logosMarkDerivedVar(v *Var) {
	if v == nil || v.name == "_" {
		return
	}
	if check.logosDerivedVar == nil {
		check.logosDerivedVar = make(map[*Var]bool)
	}
	check.logosDerivedVar[v] = true
	// Stamp exported package-scope vars on the package so the facts
	// writer can carry the marker across imports. A platform-marked
	// var is only may-be derived and must not carry the definite
	// package fact.
	if v.pkg == check.pkg && v.parent == check.pkg.scope && v.Exported() && !check.logosPlatformVar[v] {
		if check.pkg.logosDerived == nil {
			check.pkg.logosDerived = make(map[string]bool)
		}
		check.pkg.logosDerived[v.name] = true
	}
}

// logosMarkDerivedExpr records a synthetic tuple dummy as Go-derived.
func (check *Checker) logosMarkDerivedExpr(e syntax.Expr) {
	if e == nil {
		return
	}
	if check.logosDerivedExpr == nil {
		check.logosDerivedExpr = make(map[syntax.Expr]bool)
	}
	check.logosDerivedExpr[e] = true
}

// logosProvenance classifies how certainly a value denotes Go-derived
// memory: none (no Go source), maybe (some denoting value may be
// Go-derived), or all (every denoting value is Go-derived).
type logosProvenance int

const (
	logosProvNone logosProvenance = iota
	logosProvMaybe
	logosProvAll
)

// logosJoinProvenance joins the provenance of alternative values:
// all+all=all, none+none=none, and any mix is maybe.
func logosJoinProvenance(a, b logosProvenance) logosProvenance {
	if a == logosProvAll && b == logosProvAll {
		return logosProvAll
	}
	if a == logosProvNone && b == logosProvNone {
		return logosProvNone
	}
	return logosProvMaybe
}

// logosExprProvenance reports the provenance of e: whether e denotes a
// value produced (possibly transitively) by a Go-mode declaration:
// calls into Go, fields and globals of Go packages, elements of
// Go-derived containers, and conversions thereof. Inferred variables
// and tuple dummies consult the Checker maps; everything else resolves
// on demand. A name or tuple dummy marked both derived and platform is maybe: the
// platform mark vetoes definite Go memory even though the name reads
// as derived.
func (check *Checker) logosExprProvenance(e syntax.Expr) logosProvenance {
	if e == nil || !check.isLogosFile(e) {
		return logosProvNone
	}
	if check.logosDerivedExpr[e] {
		if check.logosPlatformExpr[e] {
			return logosProvMaybe
		}
		return logosProvAll
	}
	switch e := syntax.Unparen(e).(type) {
	case nil:
		return logosProvNone
	case *syntax.Name:
		if e.Value == "_" {
			return logosProvNone
		}
		obj := check.logosNameObj(e)
		v, ok := obj.(*Var)
		if !ok {
			return logosProvNone
		}
		goLeaf := check.logosDerivedVar[v] || (v.pkg != nil && (check.logosIsGoPkg(v.pkg) || check.logosImportedDerived(v)))
		if check.logosPlatformVar[v] {
			if goLeaf {
				return logosProvMaybe
			}
			return logosProvNone
		}
		if goLeaf {
			return logosProvAll
		}
		return logosProvNone
	case *syntax.SelectorExpr:
		if check.Info != nil {
			if sel := check.Selections[e]; sel != nil {
				if obj := sel.Obj(); obj != nil && check.logosIsGoObj(obj) {
					return logosProvAll
				}
				// A field of an opaque (imported or cgo) named type is
				// platform territory: the zero value may hold a nil
				// field, so reads keep derivation and its checks.
				if sel.Kind() == FieldVal && check.logosOpaqueReceiver(sel.Recv()) {
					return logosProvAll
				}
			}
		}
		if xn, ok := syntax.Unparen(e.X).(*syntax.Name); ok {
			if obj := check.logosNameObj(xn); obj != nil {
				if pn, ok := obj.(*PkgName); ok && pn.imported != nil {
					exp := pn.imported.scope.Lookup(e.Sel.Value)
					if exp == nil {
						return logosProvNone
					}
					if check.logosIsGoPkg(pn.imported) || check.logosImportedDerived(exp) {
						return logosProvAll
					}
					return logosProvNone
				}
			}
		}
		return check.logosExprProvenance(e.X)
	case *syntax.IndexExpr:
		return check.logosExprProvenance(e.X)
	case *syntax.SliceExpr:
		return check.logosExprProvenance(e.X)
	case *syntax.AssertExpr:
		return check.logosExprProvenance(e.X)
	case *syntax.SwitchExpr:
		if len(e.Arms) == 0 {
			return logosProvNone
		}
		prov := check.logosExprProvenance(e.Arms[0].Body)
		for _, arm := range e.Arms[1:] {
			prov = logosJoinProvenance(prov, check.logosExprProvenance(arm.Body))
		}
		return prov
	case *syntax.KeyValueExpr:
		return check.logosExprProvenance(e.Value)
	case *syntax.CallExpr:
		if check.logosCalleeIsGo(e) {
			if check.logosExprProvenance(e.Fun) == logosProvMaybe {
				return logosProvMaybe
			}
			return logosProvAll
		}
		if check.logosCallIsConversion(e) {
			if len(e.ArgList) == 1 {
				return check.logosExprProvenance(e.ArgList[0])
			}
			return logosProvNone
		}
		return logosProvNone
	case *syntax.Operation:
		if e.Op == syntax.And && e.Y == nil {
			return logosProvNone
		}
		if e.Y == nil {
			if e.X == nil {
				return logosProvNone
			}
			return check.logosExprProvenance(e.X)
		}
		return logosJoinProvenance(check.logosExprProvenance(e.X), check.logosExprProvenance(e.Y))
	case *syntax.CoalesceExpr:
		return logosJoinProvenance(check.logosExprProvenance(e.X), check.logosExprProvenance(e.Y))
	case *syntax.OptSelectExpr:
		return check.logosExprProvenance(e.X)
	default:
		return logosProvNone
	}
}

// logosExprDerived reports whether e denotes a value produced (possibly
// transitively) by a Go-mode declaration. This is may-be derivation: a
// switch or coalesce qualifies when any alternative does. Read-side
// platform checks use it; the Go-memory storage exemption uses
// logosExprDefinitelyDerived instead.
func (check *Checker) logosExprDerived(e syntax.Expr) bool {
	return check.logosExprProvenance(e) != logosProvNone
}

// logosExprDefinitelyDerived reports whether every value e can denote
// is Go-derived. It is the storage counterpart of logosExprDerived.
func (check *Checker) logosExprDefinitelyDerived(e syntax.Expr) bool {
	return check.logosExprProvenance(e) == logosProvAll
}

// logosIsDerived reports whether the operand value is Go-derived.
func (check *Checker) logosIsDerived(x *operand) bool {
	if x == nil || !x.isValid() || x.expr == nil || !check.isLogosFile(x) {
		return false
	}
	if x.mode() == typexpr {
		return false
	}
	return check.logosExprDerived(x.expr)
}

// logosIsPlatform reports whether the operand is a platform pointer: a
// Go-derived (or generic-instantiated) value of non-nil pointer type.
// Such values dereference and compare with nil freely; stores into
// declared non-nil locations need the run-time check.
func (check *Checker) logosIsPlatform(x *operand) bool {
	if !check.logosIsDerived(x) && !check.logosExprIsPlatform(x.expr) {
		// Generic callees are local, so derivation misses them: a
		// type-parameter result instantiated with a non-nil pointer
		// is still a platform pointer.
		if x == nil || !x.isValid() || x.expr == nil || x.mode() == typexpr {
			return false
		}
		call, ok := syntax.Unparen(x.expr).(*syntax.CallExpr)
		if !ok || !check.logosCalleeWasGeneric(call) {
			return false
		}
		return check.logosIsNonNilPointer(x.typ())
	}
	return check.logosIsNonNilPointer(x.typ())
}

// logosExprIsPlatform reports whether e denotes a platform pointer
// provenance value: a variable or tuple dummy that inherited a
// type-parameter result of a generic call. Such values can be nil but
// are not Go memory, unlike Go-derived values. Fields and elements of
// a platform value stay platform: a nil stored through a generic call
// reads back through the field.
func (check *Checker) logosExprIsPlatform(e syntax.Expr) bool {
	if e == nil || !check.isLogosFile(e) {
		return false
	}
	if check.logosPlatformExpr[e] {
		return true
	}
	if call, ok := syntax.Unparen(e).(*syntax.CallExpr); ok && check.logosCallIsConversion(call) && len(call.ArgList) == 1 {
		// A conversion repackages the value without changing its
		// provenance: `P(x)` of a platform pointer stays platform.
		return check.logosExprIsPlatform(call.ArgList[0])
	}
	if call, ok := syntax.Unparen(e).(*syntax.CallExpr); ok && check.logosCalleeWasGeneric(call) {
		// A generic call is itself a platform source only when its own
		// result can be nil: a call returning a concrete value stays
		// trusted, exactly as when the result first binds a variable.
		if check.Info != nil {
			if t := check.Info.TypeOf(e); t != nil && check.logosIsNonNilPointer(t) {
				return true
			}
		}
	}
	if name, ok := syntax.Unparen(e).(*syntax.Name); ok {
		if obj := check.logosNameObj(name); obj != nil {
			if v, ok := obj.(*Var); ok {
				return check.logosPlatformVar[v]
			}
		}
	}
	switch e := syntax.Unparen(e).(type) {
	case *syntax.SwitchExpr:
		for _, arm := range e.Arms {
			if check.logosExprIsPlatform(arm.Body) {
				return true
			}
		}
	case *syntax.SelectorExpr:
		return check.logosExprIsPlatform(e.X)
	case *syntax.IndexExpr:
		return check.logosExprIsPlatform(e.X)
	case *syntax.SliceExpr:
		return check.logosExprIsPlatform(e.X)
	}
	return false
}

// logosMarkPlatformVar records v as holding a platform value (a
// generic-call result or a may-be Go-derived value such as a mixed
// switch) that is not definitely Go memory.
func (check *Checker) logosMarkPlatformVar(v *Var) {
	if v == nil || v.name == "_" {
		return
	}
	if check.logosPlatformVar == nil {
		check.logosPlatformVar = make(map[*Var]bool)
	}
	check.logosPlatformVar[v] = true
	// The platform mark vetoes definite Go memory, so any
	// definite package fact stamped earlier for this var must go.
	if check.pkg != nil && v.pkg == check.pkg && v.parent == check.pkg.scope && v.Exported() {
		delete(check.pkg.logosDerived, v.name)
	}
}

// logosMarkPlatformExpr records a synthetic tuple dummy as holding a
// platform pointer from a generic call result.
func (check *Checker) logosMarkPlatformExpr(e syntax.Expr) {
	if e == nil {
		return
	}
	if check.logosPlatformExpr == nil {
		check.logosPlatformExpr = make(map[syntax.Expr]bool)
	}
	check.logosPlatformExpr[e] = true
}

// logosInheritPlatform marks an inferred variable from its initializer:
// a definitely derived initializer marks the variable derived (tuple
// dummies inherit derivation, and a derived initializer needs no store
// check because its type was just inferred), while a may-be derived
// initializer marks the variable both derived and platform and a
// platform-only initializer marks it platform only: the variable holds
// a value that can be nil but is not definitely Go memory. It reports
// true when the caller (initVar) may skip the assignment.
func (check *Checker) logosInheritPlatform(lhs *Var, x *operand) bool {
	if lhs == nil || x == nil || !x.isValid() || !check.isLogosFile(lhs) {
		return false
	}
	if check.logosExprDefinitelyDerived(x.expr) {
		check.logosMarkDerivedVar(lhs)
		return true
	}
	if check.logosIsDerived(x) {
		// May-be derived: keep may-be reads, veto definite Go memory.
		// The value can be nil but is not definitely Go memory, so
		// stores through it keep their checks.
		check.logosMarkDerivedVar(lhs)
		check.logosMarkPlatformVar(lhs)
		return true
	}
	if check.logosExprIsPlatform(x.expr) || check.logosIsPlatform(x) {
		// Platform only: the value can be nil but is not definitely
		// Go memory, so stores through it keep their checks.
		check.logosMarkPlatformVar(lhs)
		return true
	}
	return false
}

// logosMarkTupleDummies marks the synthetic result operands of a
// multi-valued call: every result of a Go-mode call is Go-derived, and
// pointer results of a generic call are platform sources. Results of a
// may-be Go callee are marked both derived and platform so their
// provenance stays maybe. Hooked from multiExpr, which owns the dummy
// nodes.
func (check *Checker) logosMarkTupleDummies(e syntax.Expr, list []*operand) {
	if e == nil || len(list) == 0 || !check.isLogosFile(e) {
		return
	}
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return
	}
	isGo := check.logosCalleeIsGo(call)
	maybeGo := isGo && check.logosExprProvenance(call.Fun) == logosProvMaybe
	for i, item := range list {
		if item == nil || !item.isValid() || item.expr == nil {
			continue
		}
		if isGo {
			check.logosMarkDerivedExpr(item.expr)
			if maybeGo {
				check.logosMarkPlatformExpr(item.expr)
			}
		} else if check.logosCallResultIsTParam(call, i) && check.logosIsNonNilPointer(item.typ()) {
			check.logosMarkPlatformExpr(item.expr)
		} else {
			continue
		}
		if !check.logosIsNonNilPointer(item.typ()) {
			continue
		}
		if check.logosTupleSources == nil {
			check.logosTupleSources = make(map[syntax.Expr]logosTupleSource)
		}
		check.logosTupleSources[item.expr] = logosTupleSource{e, i}
	}
}

// logosLHSIsGo reports whether an assignment target denotes Go memory
// (a field or element of a definitely Go-derived value, or through a
// definitely derived pointer): such stores keep Go's nullable contract
// and need no check.
func (check *Checker) logosLHSIsGo(lhs syntax.Expr) bool {
	if lhs == nil || !check.isLogosFile(lhs) {
		return false
	}
	switch lhs := syntax.Unparen(lhs).(type) {
	case *syntax.Name:
		return false
	case *syntax.SelectorExpr:
		if check.Info != nil {
			if sel := check.Selections[lhs]; sel != nil {
				if obj := sel.Obj(); obj != nil && check.logosIsGoObj(obj) {
					return true
				}
			}
		}
		return check.logosExprDefinitelyDerived(lhs.X)
	case *syntax.IndexExpr:
		return check.logosExprDefinitelyDerived(lhs.X)
	case *syntax.Operation:
		if lhs.Op == syntax.Mul && lhs.Y == nil {
			return check.logosExprDefinitelyDerived(lhs.X)
		}
		return false
	default:
		return false
	}
}

// logosPushGoStore opens an assignment-LHS scope for assignVar.
// logosPopGoStore closes it. Hooked as bare calls around assignment.
func (check *Checker) logosPushGoStore(lhs syntax.Expr) {
	if !check.conf.Logos {
		return
	}
	check.logosGoStore = append(check.logosGoStore, check.logosLHSIsGo(lhs))
}

// logosPopGoStore closes the scope opened by logosPushGoStore.
func (check *Checker) logosPopGoStore() {
	if !check.conf.Logos {
		return
	}
	if n := len(check.logosGoStore); n > 0 {
		check.logosGoStore = check.logosGoStore[:n-1]
	}
}

// logosGenericScope is one generic-callee argument scope: whether the
// callee had type parameters and its final type arguments. A store
// whose target is identical to a type argument fills a T-position
// (nullable like the parameter) and needs no check.
type logosGenericScope struct {
	generic bool
	targs   []Type
}

// logosPushGenericArgs opens a generic-callee argument scope holding
// the final type arguments. Hooked around the argument loop.
// logosPushConcreteArgs opens a non-generic scope, which suppresses
// nothing. logosPopGenericCall closes either.
func (check *Checker) logosPushGenericArgs(targs []Type) {
	check.logosPushGenericScope(logosGenericScope{generic: true, targs: targs})
}

// logosPushConcreteArgs opens a non-generic argument scope.
func (check *Checker) logosPushConcreteArgs() {
	check.logosPushGenericScope(logosGenericScope{})
}

func (check *Checker) logosPushGenericScope(scope logosGenericScope) {
	if !check.conf.Logos {
		return
	}
	check.logosGenericCall = append(check.logosGenericCall, scope)
}

// logosPopGenericCall closes the scope opened by logosPushGenericCall.
func (check *Checker) logosPopGenericCall() {
	if !check.conf.Logos {
		return
	}
	if n := len(check.logosGenericCall); n > 0 {
		check.logosGenericCall = check.logosGenericCall[:n-1]
	}
}

// logosGenericArg reports whether T fills a type-parameter position of
// an enclosing generic call: such parameters are nullable and take
// platform arguments without a check.
func (check *Checker) logosGenericArg(T Type) bool {
	// Reached only from logosPlatformStore, which already gates on the
	// store position; the scope walk below carries no position of its own.
	if !isValid(T) {
		return false
	}
	for _, scope := range check.logosGenericCall {
		if !scope.generic {
			continue
		}
		for _, targ := range scope.targs {
			if targ != nil && Identical(T, targ) {
				return true
			}
		}
	}
	return false
}

// logosPushGoCall opens a Go-callee argument scope for arguments.
// Only definitely-Go callees open the scope.
// logosPopGoCall closes it. Go parameters keep Go's nullable contract:
// option-to-pointer needs no check and platform stores need none.
func (check *Checker) logosPushGoCall(call *syntax.CallExpr) {
	if !check.conf.Logos {
		return
	}
	check.logosGoCall = append(check.logosGoCall, check.logosCalleeDefinitelyGo(call))
}

// logosPopGoCall closes the scope opened by logosPushGoCall.
func (check *Checker) logosPopGoCall() {
	if !check.conf.Logos {
		return
	}
	if n := len(check.logosGoCall); n > 0 {
		check.logosGoCall = check.logosGoCall[:n-1]
	}
}

// logosInGoCall reports whether argument checking runs for a Go-mode
// callee (any enclosing scope).
func (check *Checker) logosInGoCall() bool {
	for _, b := range check.logosGoCall {
		if b {
			return true
		}
	}
	return false
}

type logosTupleSource struct {
	expr  syntax.Expr
	index int
}

// logosRecordCheck records one MustNonNil site, idempotently.
func (check *Checker) logosRecordCheck(e syntax.Expr, T Type) {
	if e == nil || check.Info == nil {
		return
	}
	if check.Info.LogosChecks == nil {
		check.Info.LogosChecks = make(map[syntax.Expr]LogosCheck)
	}
	if src, ok := check.logosTupleSources[e]; ok {
		rec := check.Info.LogosChecks[src.expr]
		if rec.Results == nil {
			rec.Results = make(map[int]Type)
			check.Info.LogosChecks[src.expr] = rec
		}
		rec.Results[src.index] = T
		return
	}
	if _, ok := check.Info.LogosChecks[e]; ok {
		return
	}
	check.Info.LogosChecks[e] = LogosCheck{Target: T}
}

// logosPlatformStore records a MustNonNil site for a store of a
// platform pointer into a declared non-nil location. It never reports
// errors: nil literals keep the compile-time rule, options keep
// theirs, and proven non-nil values need no check. Hooked as a bare
// call from assignment.
func (check *Checker) logosPlatformStore(x *operand, T Type) {
	if x == nil || !check.isLogosFile(x) {
		return
	}
	if check.logosInGoCall() {
		return
	}
	if n := len(check.logosGoStore); n > 0 && check.logosGoStore[n-1] {
		return
	}
	if !isValid(T) || x == nil || !x.isValid() || x.expr == nil {
		return
	}
	if x.isNil() {
		return
	}
	if logosAsOption(T) != nil {
		return
	}
	if !check.logosIsNonNilPointer(T) {
		return
	}
	if !check.logosIsPlatform(x) {
		return
	}
	if check.logosGenericArg(T) {
		return
	}
	check.logosRecordCheck(x.expr, T)
}
