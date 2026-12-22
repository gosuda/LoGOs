// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package logos lowers LoGOs syntax to Go syntax and matching eject edits.
//
// A deferred promoted call binds the selected receiver once at registration,
// never on exit. Copy only the selected value or interface; keep a pointer
// receiver's pointer or implicit address. Evaluate receiver calls and channel
// receives before argument calls. Project a call-bearing interface operand
// with its call, but check it for nil after the arguments. Other receiver
// reads follow the argument calls, as in plain defer. An absent optional
// receiver skips registration and all argument evaluation.
//
// Checked and error-conditional defers reject an interface path through an
// embedded pointer, or an inferred method type argument with no spelling
// at the statement behind an embedded path that cannot be named here. An
// accessible path keeps the call, or the method value bound with its
// captured arguments, so inference supplies the type arguments. Plain and
// scope defers retain inference in both cases.
package logos

import (
	"fmt"
	"sort"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func (fc *funcLower) methodSelection(call *syntax.CallExpr) (*syntax.SelectorExpr, *types2.Selection, bool) {
	fun := syntax.Unparen(call.Fun)
	if index, ok := fun.(*syntax.IndexExpr); ok {
		fun = syntax.Unparen(index.X)
	}
	sel, ok := fun.(*syntax.SelectorExpr)
	if !ok || sel.Sel == nil || fc.fl.pkg.info == nil {
		return nil, nil, false
	}
	s, ok := fc.fl.pkg.info.Selections[sel]
	if !ok || s.Kind() != types2.MethodVal {
		return nil, nil, false
	}
	return sel, s, true
}

func isPtrType(t types2.Type) bool {
	_, ok := stripTypeWrappers(t).(*types2.Pointer)
	return ok
}

func exprAddressable(info *types2.Info, e syntax.Expr) bool {
	if e == nil {
		return false
	}
	if info == nil || info.Types == nil {
		return e.GetTypeInfo().Addressable() || syntax.Unparen(e).GetTypeInfo().Addressable()
	}
	if tv, ok := info.Types[e]; ok {
		return tv.Addressable()
	}
	tv, ok := info.Types[syntax.Unparen(e)]
	return ok && tv.Addressable()
}

func methodRecvIsInterface(obj types2.Object) bool {
	meth, ok := obj.(*types2.Func)
	if !ok {
		return false
	}
	sig, ok := meth.Type().(*types2.Signature)
	if !ok || sig.Recv() == nil {
		return false
	}
	rt := stripTypeWrappers(sig.Recv().Type())
	if _, isParam := rt.(*types2.TypeParam); isParam {
		return false
	}
	_, isIface := rt.Underlying().(*types2.Interface)
	return isIface
}

func methodRecvIsPtr(s *types2.Selection) bool {
	if s == nil {
		return false
	}
	meth, ok := s.Obj().(*types2.Func)
	if !ok {
		return false
	}
	sig, ok := meth.Type().(*types2.Signature)
	if !ok || sig.Recv() == nil {
		return false
	}
	return isPtrType(sig.Recv().Type())
}

type receiverDecision struct {
	promoted, accessible, embeddedPtr bool
	earlyInterface, ordered           bool
	interfacePath                     []string
	suffix                            []capturePiece
	infer, refused, generic           bool
	outerPointer                      bool
	outerType                         types2.Type
}

func (fc *funcLower) deferredReceiver(call *syntax.CallExpr, mode deferMode, opt *types2.Option, end int) receiverDecision {
	fl := fc.fl
	var operand syntax.Expr
	var outer types2.Type
	var index []int
	var obj types2.Object
	switch sel := syntax.Unparen(unindexedCallee(call.Fun)).(type) {
	case *syntax.SelectorExpr:
		s := fl.pkg.info.Selections[sel]
		if s == nil || s.Kind() != types2.MethodVal {
			return receiverDecision{}
		}
		operand, outer, index, obj = sel.X, s.Recv(), s.Index(), s.Obj()
	case *syntax.OptSelectExpr:
		if opt == nil {
			opt = fl.coeType(sel.X)
		}
		if opt == nil {
			return receiverDecision{}
		}
		operand, outer = sel.X, optElemBase(opt.Elem)
		obj, index, _ = types2.LookupFieldOrMethod(outer, true, fl.pkg.tpkg, sel.Sel.Value)
		if _, ok := obj.(*types2.Func); !ok {
			return receiverDecision{}
		}
	default:
		return receiverDecision{}
	}
	d := receiverDecision{promoted: len(index) > 1, ordered: fc.groupHasCall(operand) || fc.groupHasRecv(operand)}
	if !d.promoted && opt == nil {
		return d
	}
	if d.promoted {
		d.outerType = outer
		d.outerPointer = isPtrType(outer)
		d.accessible = true
		d.earlyInterface = d.ordered && methodRecvIsInterface(obj)
		for _, i := range index[:len(index)-1] {
			t := stripTypeWrappers(outer)
			if ptr, ok := t.(*types2.Pointer); ok {
				t = stripTypeWrappers(ptr.Elem())
			}
			field := t.Underlying().(*types2.Struct).Field(i)
			if d.earlyInterface && (fl.ct != nil || opt != nil) {
				d.interfacePath = append(d.interfacePath, field.Name())
			}
			d.accessible = d.accessible && (field.Pkg() == fl.pkg.tpkg || field.Exported())
			d.embeddedPtr = d.embeddedPtr || isPtrType(field.Type())
			outer = field.Type()
		}
	}
	explicit := 0
	if idx, ok := syntax.Unparen(call.Fun).(*syntax.IndexExpr); ok {
		explicit = len(syntax.UnpackListExpr(idx.Index))
	}
	count := 0
	if meth, ok := obj.(*types2.Func); ok && meth != nil {
		if sig, ok := meth.Type().(*types2.Signature); ok && sig != nil && sig.TypeParams() != nil {
			count = sig.TypeParams().Len()
		}
	}
	d.generic = count > 0
	bindsMethodValue := opt != nil || !d.accessible
	if bindsMethodValue && explicit < count {
		suffix, ok := fc.inferredTypeArgs(call.Fun, explicit)
		d.suffix, d.infer = suffix, !ok
	}
	if !d.promoted || mode == deferScope {
		return d
	}
	var rule, message string
	switch {
	case methodRecvIsInterface(obj) && d.embeddedPtr:
		rule = "correctness::errdefer_promoted_iface_ptr"
		message = "deferred promoted interface method %s through an embedded pointer cannot snapshot the interface at registration; bind the method value to a variable before deferring"
	case d.infer && !d.accessible:
		rule = "correctness::errdefer_promoted_unspellable"
		message = "deferred promoted generic method %s has an inferred type argument that cannot be spelled here; bind the receiver to a variable or call through a generic helper before deferring"
	default:
		return d
	}
	start, stop := syntax.StartPos(call.Fun), call.Pos()
	if end > 0 {
		line := sort.SearchInts(fl.start, end+1) - 1
		stop = syntax.MakePos(start.Base(), uint(line+1), uint(end-fl.start[line]+1))
	}
	fl.reportForbid(rule, start, stop, message, obj.Name())
	d.refused = true
	return d
}

func (d receiverDecision) projectInterface(base syntax.Expr) syntax.Expr {
	for _, field := range d.interfacePath {
		base = selOf(base.Pos(), base, field)
	}
	return base
}

// planMethodRecv chooses the receiver capture of a method call. An
// accessible embedded path is spelled on the saved base, so the late
// copy holds the selected receiver alone. A path through an unexported
// field of another package binds a method value from the operand
// instead, which copies the selected receiver without naming the path.
func (fc *funcLower) planMethodRecv(pos syntax.Pos, plan *callPlan, call *syntax.CallExpr, sel *syntax.SelectorExpr, s *types2.Selection, d receiverDecision) {
	fl := fc.fl
	receiverCall := *call
	receiverCall.Fun = sel
	rspan := fl.receiverSpan(&receiverCall)
	recv := capturePiece{
		expr:    sel.X,
		capture: true,
		start:   rspan.start,
		end:     rspan.end,
		text:    fl.lazyText(rspan),
		single:  fc.nextFun(),
	}
	outer := s.Recv()
	isIface := methodRecvIsInterface(s.Obj())
	addrable := exprAddressable(fl.pkg.info, sel.X)
	outerIsPtr := isPtrType(outer)

	if !d.promoted || d.accessible {
		switch {
		case d.earlyInterface:
			recv.expr, recv.text, recv.typ = fc.recvTarget(s, sel.X, recv.text)
			recv.nilCheck = true
			recv.bindEarly = true
		case d.ordered && !isIface && (d.promoted || (outerIsPtr && !methodRecvIsPtr(s))):
			if !outerIsPtr && addrable {
				recv.takeAddr = true
			}
			recv.typ = outer
			plan.recv = recv
			fc.splitLateRecv(plan, s)
			return
		default:
			fc.bindRecv(&recv, s, sel.X)
		}
		plan.recv = recv
		return
	}

	recv.takeAddr = !outerIsPtr && addrable
	plan.recv = recv
	plan.typeArgs = append(plan.typeArgs, d.suffix...)
	plan.inferMethod = d.infer
	fc.materializePromoted(plan, call)
	if d.earlyInterface && len(call.ArgList) != 0 && (outerIsPtr || addrable || d.embeddedPtr) {
		fc.projectPrivateInterface(pos, plan, d)
	}
}

// inferredTypeArgs spells the type arguments the checker inferred for
// the positions from startIdx on. It reports false when one of them
// cannot be spelled at the statement.
func (fc *funcLower) inferredTypeArgs(fun syntax.Expr, startIdx int) ([]capturePiece, bool) {
	node := syntax.Unparen(fun)
	if index, ok := node.(*syntax.IndexExpr); ok {
		node = syntax.Unparen(index.X)
	}
	var sel *syntax.SelectorExpr
	switch osel := node.(type) {
	case *syntax.SelectorExpr:
		sel = osel
	case *syntax.OptSelectExpr:
		sel = (*syntax.SelectorExpr)(osel)
	}
	if sel == nil || sel.Sel == nil || fc.fl.pkg.info == nil {
		return nil, false
	}
	inst, ok := fc.fl.pkg.info.Instances[sel.Sel]
	if !ok || inst.TypeArgs == nil || inst.TypeArgs.Len() <= startIdx {
		return nil, false
	}
	n := inst.TypeArgs.Len()
	names := fc.nextTemps(n - startIdx)
	pieces := make([]capturePiece, 0, n-startIdx)
	for i := startIdx; i < n; i++ {
		t := inst.TypeArgs.At(i)
		native, eject, ok := fc.deferredTypeArg(t, sel.Pos())
		if !ok {
			return nil, false
		}
		pieces = append(pieces, capturePiece{expr: native, text: gen(eject), single: names[i-startIdx]})
	}
	return pieces, true
}

func (fc *funcLower) spellableDeferredType(t types2.Type, pos syntax.Pos) bool {
	fl := fc.fl
	if fl.ct != nil {
		return typeObjectsAllow(t, func(obj types2.Object) bool { return spellableObject(obj, fl.pkg.tpkg) })
	}
	return fl.spellableAt(t, pos)
}

func (fc *funcLower) deferredTypeArg(t types2.Type, pos syntax.Pos) (syntax.Expr, string, bool) {
	if !fc.spellableDeferredType(t, pos) {
		return fc.deferredTypeAlias(t, pos)
	}
	fl := fc.fl
	if fl.ct != nil {
		return fl.ctTypeExpr(pos, t), "", true
	}
	return fl.spellTypeBoth(t, pos)
}

func aliasRhs(obj *types2.TypeName) types2.Type {
	if alias, ok := obj.Type().(*types2.Alias); ok {
		return alias.Rhs()
	}
	return obj.Type()
}

func substituteTypeList(t types2.Type, from, to types2.Type, keep func(types2.Type) bool) (types2.Type, bool) {
	var origin types2.Type
	var args *types2.TypeList
	switch x := t.(type) {
	case *types2.Alias:
		origin, args = x.Origin(), x.TypeArgs()
	case *types2.Named:
		origin, args = x.Origin(), x.TypeArgs()
	default:
		return t, false
	}
	if args == nil || args.Len() == 0 {
		return t, false
	}
	list := make([]types2.Type, args.Len())
	changed := false
	for i := range list {
		sub, ok := substituteAliasType(args.At(i), from, to, keep)
		changed = changed || ok
		list[i] = sub
	}
	if !changed {
		return t, false
	}
	inst, err := types2.Instantiate(nil, origin, list, false)
	if err != nil {
		return t, false
	}
	return inst, true
}

func substituteTupleAlias(tup *types2.Tuple, from, to types2.Type, keep func(types2.Type) bool) (*types2.Tuple, bool) {
	if tup == nil {
		return nil, false
	}
	vars := make([]*types2.Var, tup.Len())
	changed := false
	for i := range vars {
		v := tup.At(i)
		sub, ok := substituteAliasType(v.Type(), from, to, keep)
		changed = changed || ok
		vars[i] = types2.NewVar(v.Pos(), v.Pkg(), v.Name(), sub)
	}
	if !changed {
		return tup, false
	}
	return types2.NewTuple(vars...), true
}

func typeParamsList(list *types2.TypeParamList) []*types2.TypeParam {
	if list == nil {
		return nil
	}
	params := make([]*types2.TypeParam, list.Len())
	for i := range params {
		params[i] = list.At(i)
	}
	return params
}

func substituteAliasType(t, from, to types2.Type, keep func(types2.Type) bool) (types2.Type, bool) {
	if keep(t) {
		return t, false
	}
	if _, isAlias := t.(*types2.Alias); isAlias && types2.Identical(t, to) {
		return t, false
	}
	if types2.Identical(t, from) {
		return to, true
	}
	switch t := t.(type) {
	case *types2.Alias:
		if t.TypeArgs() != nil && t.TypeArgs().Len() > 0 {
			return substituteTypeList(t, from, to, keep)
		}
		sub, changed := substituteAliasType(types2.Unalias(t), from, to, keep)
		if !changed {
			return t, false
		}
		return sub, true
	case *types2.Named:
		return substituteTypeList(t, from, to, keep)
	case *types2.Pointer:
		if e, changed := substituteAliasType(t.Elem(), from, to, keep); changed {
			return types2.NewPointer(e), true
		}
	case *types2.Slice:
		if e, changed := substituteAliasType(t.Elem(), from, to, keep); changed {
			return types2.NewSlice(e), true
		}
	case *types2.Array:
		if e, changed := substituteAliasType(t.Elem(), from, to, keep); changed {
			return types2.NewArray(e, t.Len()), true
		}
	case *types2.Map:
		k, kc := substituteAliasType(t.Key(), from, to, keep)
		v, vc := substituteAliasType(t.Elem(), from, to, keep)
		if kc || vc {
			return types2.NewMap(k, v), true
		}
	case *types2.Chan:
		if e, changed := substituteAliasType(t.Elem(), from, to, keep); changed {
			return types2.NewChan(t.Dir(), e), true
		}
	case *types2.Struct:
		fields := make([]*types2.Var, t.NumFields())
		tags := make([]string, t.NumFields())
		changed := false
		for i := range fields {
			f := t.Field(i)
			sub, ok := substituteAliasType(f.Type(), from, to, keep)
			changed = changed || ok
			fields[i] = types2.NewField(f.Pos(), f.Pkg(), f.Name(), sub, f.Embedded())
			tags[i] = t.Tag(i)
		}
		if changed {
			return types2.NewStruct(fields, tags), true
		}
	case *types2.Signature:
		recv := t.Recv()
		changed := false
		if recv != nil {
			if sub, ok := substituteAliasType(recv.Type(), from, to, keep); ok {
				recv = types2.NewVar(recv.Pos(), recv.Pkg(), recv.Name(), sub)
				changed = true
			}
		}
		params, pc := substituteTupleAlias(t.Params(), from, to, keep)
		results, rc := substituteTupleAlias(t.Results(), from, to, keep)
		if changed || pc || rc {
			return types2.NewSignatureType(recv, typeParamsList(t.RecvTypeParams()), typeParamsList(t.TypeParams()), params, results, t.Variadic()), true
		}
	case *types2.Interface:
		methods := make([]*types2.Func, t.NumExplicitMethods())
		changed := false
		for i := range methods {
			m := t.ExplicitMethod(i)
			sig := m.Type().(*types2.Signature)
			params, pc := substituteTupleAlias(sig.Params(), from, to, keep)
			results, rc := substituteTupleAlias(sig.Results(), from, to, keep)
			changed = changed || pc || rc
			methods[i] = types2.NewFunc(m.Pos(), m.Pkg(), m.Name(), types2.NewSignatureType(nil, nil, typeParamsList(sig.TypeParams()), params, results, sig.Variadic()))
		}
		embeddeds := make([]types2.Type, t.NumEmbeddeds())
		for i := range embeddeds {
			sub, ok := substituteAliasType(t.EmbeddedType(i), from, to, keep)
			changed = changed || ok
			embeddeds[i] = sub
		}
		if changed {
			return types2.NewInterfaceType(methods, embeddeds), true
		}
	case *types2.Union:
		terms := make([]*types2.Term, t.Len())
		changed := false
		for i := range terms {
			term := t.Term(i)
			sub, ok := substituteAliasType(term.Type(), from, to, keep)
			changed = changed || ok
			terms[i] = types2.NewTerm(term.Tilde(), sub)
		}
		if changed {
			return types2.NewUnion(terms), true
		}
	}
	return t, false
}

func (fc *funcLower) deferredTypeAlias(t types2.Type, pos syntax.Pos) (syntax.Expr, string, bool) {
	fl := fc.fl
	var scope *types2.Scope
	if fl.file != nil {
		scope = fl.sortedScopeAt(pos)
	} else if fl.ct != nil {
		// Detached instances record the declaration scope on the reduced
		// body. Nested literals keep their scope on the function type.
		root, ok := fl.pkg.info.Scopes[fc.body]
		if !ok {
			root = fl.pkg.info.Scopes[fc.ft]
		}
		if root != nil {
			scope = root.Innermost(pos)
		}
	}
	if scope == nil {
		return nil, "", false
	}
	keep := func(t types2.Type) bool { return fc.spellableDeferredType(t, pos) }
	for env := scope; env != nil && env != types2.Universe; env = env.Parent() {
		for _, name := range env.Names() {
			if name == "_" {
				continue
			}
			obj, ok := env.Lookup(name).(*types2.TypeName)
			if !ok || !obj.IsAlias() || (obj.Pkg() != fl.pkg.tpkg && !obj.Exported()) || scope.LookupParent(name, pos) != obj {
				continue
			}
			if alias, ok := obj.Type().(*types2.Alias); ok && alias.TypeParams() != nil && alias.TypeParams().Len() != 0 {
				continue
			}
			if types2.Identical(obj.Type(), t) {
				return nameOf(pos, name), name, true
			}
			if sub, changed := substituteAliasType(t, aliasRhs(obj), obj.Type(), keep); changed {
				if native, text, ok := fl.spellTypeBoth(sub, pos); ok {
					return native, text, true
				}
				if native, text, ok := fc.deferredTypeAlias(sub, pos); ok {
					return native, text, true
				}
			}
		}
	}
	// An exported alias in an imported package can spell a type whose
	// own name is not spellable here, such as an unexported type from
	// that package. The packages imported in this file appear in the
	// scope chain as PkgName objects; qualify the alias with the
	// import's local name, provided that name still denotes the import
	// at pos. Dot-imported aliases are found above as unqualified
	// names, and a blank import cannot qualify a name.
	for env := scope; env != nil && env != types2.Universe; env = env.Parent() {
		for _, name := range env.Names() {
			pkgName, ok := env.Lookup(name).(*types2.PkgName)
			if !ok || pkgName.Name() == "_" || pkgName.Name() == "." || scope.LookupParent(name, pos) != pkgName {
				continue
			}
			imported := pkgName.Imported()
			if imported == nil {
				continue
			}
			iscope := imported.Scope()
			if iscope == nil {
				continue
			}
			for _, aliasName := range iscope.Names() {
				obj, ok := iscope.Lookup(aliasName).(*types2.TypeName)
				if !ok || !obj.IsAlias() || !obj.Exported() {
					continue
				}
				if alias, ok := obj.Type().(*types2.Alias); ok && alias.TypeParams() != nil && alias.TypeParams().Len() != 0 {
					continue
				}
				if types2.Identical(obj.Type(), t) {
					qualified := pkgName.Name() + "." + aliasName
					return selOf(pos, nameOf(pos, pkgName.Name()), aliasName), qualified, true
				}
				if sub, changed := substituteAliasType(t, aliasRhs(obj), obj.Type(), keep); changed {
					if native, text, ok := fl.spellTypeBoth(sub, pos); ok {
						return native, text, true
					}
					if native, text, ok := fc.deferredTypeAlias(sub, pos); ok {
						return native, text, true
					}
				}
			}
		}
	}
	return nil, "", false
}

func methodShape(sig *types2.Signature) (typeNames []string, fn string, witnesses []string) {
	var params, results []string
	for i := range sig.Params().Len() {
		name := fmt.Sprintf("P%d", i)
		typeNames = append(typeNames, name)
		if sig.Variadic() && i == sig.Params().Len()-1 {
			name = "..." + name
		}
		params = append(params, name)
		witnesses = append(witnesses, "_ "+name)
	}
	for i := range sig.Results().Len() {
		name := fmt.Sprintf("R%d", i)
		typeNames = append(typeNames, name)
		results = append(results, name)
	}
	fn = "func(" + strings.Join(params, ", ") + ")"
	if len(results) > 0 {
		fn += " (" + strings.Join(results, ", ") + ")"
	}
	return
}

func (plan *callPlan) checkPrivatePath(pos syntax.Pos, recvTemp string, get, stopAtArgs, catch syntax.Expr) syntax.Stmt {
	recv := callOf(pos, get, nil)
	bind := defineOf(pos, []syntax.Expr{nameOf(pos, recvTemp)}, []syntax.Expr{recv})
	load := assignOf(pos, []syntax.Expr{nameOf(pos, "_")}, []syntax.Expr{selOf(pos, nameOf(pos, recvTemp), plan.method)})
	invoke := callOf(pos, selOf(pos, nameOf(pos, recvTemp), plan.method), []syntax.Expr{callOf(pos, stopAtArgs, nil)})
	body := deferClosure(pos, []syntax.Stmt{deferOf(pos, callOf(pos, catch, nil)), bind, load, deferOf(pos, invoke)})
	return exprStmtOf(pos, callOf(pos, body, nil))
}

func (fc *funcLower) ctPrivatePathCheck(pos syntax.Pos, plan *callPlan, outer types2.Type, fault string, sig *types2.Signature) []syntax.Stmt {
	fl := fc.fl
	result := func(t types2.Type) *syntax.Field {
		return at(&syntax.Field{Type: fl.ctTypeExpr(pos, t)}, pos)
	}
	get := at(&syntax.FuncLit{
		Type: at(&syntax.FuncType{ResultList: []*syntax.Field{result(outer)}}, pos),
		Body: blockOf(pos, []syntax.Stmt{at(&syntax.ReturnStmt{Results: nameOf(pos, plan.recv.single)}, pos)}),
	}, pos)
	stopType := at(&syntax.FuncType{}, pos)
	for i := range sig.Params().Len() {
		field := result(sigParamType(sig, i, sig.Params().Len(), false))
		field.Name = nameOf(pos, "_")
		stopType.ResultList = append(stopType.ResultList, field)
	}
	stop := callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "Throw"), []syntax.Expr{addrOf(pos, nameOf(pos, fault))})
	stopAtArgs := at(&syntax.FuncLit{Type: stopType, Body: blockOf(pos, []syntax.Stmt{exprStmtOf(pos, stop), at(&syntax.ReturnStmt{}, pos)})}, pos)
	catch := callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "PathCatch"), []syntax.Expr{addrOf(pos, nameOf(pos, fault))})
	return []syntax.Stmt{plan.checkPrivatePath(pos, fc.nextFun(), get, stopAtArgs, catch)}
}

// Anchor the probe's scopes at the capture statement, not the selector:
// the argument bindings and guard that follow use the statement position.
func (fc *funcLower) projectPrivateInterface(pos syntax.Pos, plan *callPlan, d receiverDecision) {
	fl := fc.fl
	base := plan.recv.single
	tmp, fault := fc.nextFun(), fc.nextFun()
	sig := fc.callSignature(plan)
	if d.outerPointer {
		deref := at(&syntax.Operation{Op: syntax.Mul, X: nameOf(pos, base)}, pos)
		plan.early = append(plan.early, assignOf(pos, []syntax.Expr{nameOf(pos, "_")}, []syntax.Expr{addrOf(pos, deref)}))
	}
	var rethrowFun syntax.Expr
	var guard syntax.Stmt
	var pathCheck []syntax.Stmt
	if fl.ct != nil {
		plan.early = append(plan.early,
			typedVarDecl(pos, nameOf(pos, tmp), fl.ctTypeExpr(pos, sig)),
			typedVarDecl(pos, nameOf(pos, fault), at(&syntax.InterfaceType{}, pos)))
		guard = deferOf(pos, callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "RecoverInto"), []syntax.Expr{addrOf(pos, nameOf(pos, fault))}))
		rethrowFun = fl.ctPkgSelector(pos, rtImportPath, "Throw")
		if d.embeddedPtr {
			pathCheck = fc.ctPrivatePathCheck(pos, plan, d.outerType, fault, sig)
		}
	} else {
		fl.needRT = true
		fl.pkg.siteSeq++
		slot := fmt.Sprintf("_logos_slot%d", fl.pkg.siteSeq)
		names, fn, _ := methodShape(sig)
		constraint := "T interface { " + plan.method + strings.TrimPrefix(fn, "func") + " }"
		if len(names) != 0 {
			constraint = strings.Join(names, ", ") + " interface{}, " + constraint
		}
		fl.addGeneratedDecls(pos, fmt.Sprintf("func %s[%s](_ *T) (f %s, p interface{}) { return }\n", slot, constraint, fn))
		init := callOf(pos, nameOf(pos, slot), []syntax.Expr{addrOf(pos, nameOf(pos, base))})
		plan.early = append(plan.early, defineOf(pos, []syntax.Expr{nameOf(pos, tmp), nameOf(pos, fault)}, []syntax.Expr{init}))
		guard = deferOf(pos, callOf(pos, rtSel(pos, "RecoverInto"), []syntax.Expr{addrOf(pos, nameOf(pos, fault))}))
		rethrowFun = rtSel(pos, "Throw")
		if d.embeddedPtr {
			fl.pkg.siteSeq++
			factory := fmt.Sprintf("_logos_path%d", fl.pkg.siteSeq)
			params := strings.Join(names[:sig.Params().Len()], ", ")
			results := make([]string, sig.Params().Len())
			for i := range results {
				results[i] = "_ " + names[i]
			}
			fl.addGeneratedDecls(pos, fmt.Sprintf("func %s[%s](base *T, fault *interface{}) (func() T, func() (%s), func()) {\n\treturn func() T { return *base }, func() (%s) { _logos_rt.Throw(fault); return }, _logos_rt.PathCatch(fault)\n}\n", factory, constraint, params, strings.Join(results, ", ")))
			get, stop, catch := fc.nextFun(), fc.nextFun(), fc.nextFun()
			projection := callOf(pos, nameOf(pos, factory), []syntax.Expr{addrOf(pos, nameOf(pos, base)), addrOf(pos, nameOf(pos, fault))})
			pathCheck = []syntax.Stmt{
				defineOf(pos, tempNodes(pos, []string{get, stop, catch}), []syntax.Expr{projection}),
				plan.checkPrivatePath(pos, fc.nextFun(), nameOf(pos, get), nameOf(pos, stop), nameOf(pos, catch)),
			}
		}
	}
	project := assignOf(pos, []syntax.Expr{nameOf(pos, tmp)}, []syntax.Expr{selOf(pos, nameOf(pos, base), plan.method)})
	read := deferClosure(pos, []syntax.Stmt{guard, project})
	plan.recv.bindEarly = true
	plan.early = append(plan.early, exprStmtOf(pos, callOf(pos, read, nil)))
	plan.early = append(plan.early, pathCheck...)
	rethrow := exprStmtOf(pos, callOf(pos, rethrowFun, []syntax.Expr{nameOf(pos, fault)}))
	plan.checkFault = ifOf(pos, nil, notNil(pos, nameOf(pos, fault)), []syntax.Stmt{rethrow})
	plan.fun.expr, plan.fun.text = nameOf(pos, tmp), gen(tmp)
}

// The method value and the captured operands participate in the same
// inference as the original call. Only the method value escapes the
// binder; no receiver selection remains in the exit stanza.
func (fc *funcLower) bindInferredMethod(plan *callPlan, call *syntax.CallExpr) {
	fl := fc.fl
	sig := fc.callSignature(plan)
	pos := call.Fun.Pos()
	fl.pkg.siteSeq++
	binder := fmt.Sprintf("_logos_bind%d", fl.pkg.siteSeq)
	typeNames, fn, witnesses := methodShape(sig)
	decl := fmt.Sprintf("func %s[%s interface{}](f %s, %s) %s { return f }\n", binder, strings.Join(typeNames, ", "), fn, strings.Join(witnesses, ", "), fn)
	fl.addGeneratedDecls(pos, decl)
	native := []syntax.Expr{plan.fun.expr}
	text := cat(gen(binder+"("), plan.fun.text)
	for _, arg := range plan.args {
		if arg.capture {
			native = append(native, nameList(arg)...)
			text = cat(text, gen(", "+strings.Join(pieceNames(arg), ", ")))
		} else {
			native = append(native, arg.expr)
			text = cat(text, gen(", "), arg.text)
		}
	}
	bind := callOf(pos, nameOf(pos, binder), native)
	bind.HasDots = plan.dots
	if plan.dots {
		text = cat(text, gen("..."))
	}
	plan.fun.expr = bind
	plan.fun.text = cat(text, gen(")"))
}

func (w ctWalker) capturePromoted(pos syntax.Pos, call, signature *syntax.CallExpr, pre []syntax.Stmt, d receiverDecision) []syntax.Stmt {
	sel := syntax.Unparen(unindexedCallee(call.Fun)).(*syntax.SelectorExpr)
	var plan callPlan
	original, _, ok := w.methodSelection(signature)
	if d.ordered && (ok || d.earlyInterface) {
		pointer := d.outerPointer
		address := ok && !pointer && exprAddressable(w.fl.pkg.info, original.X)
		if d.earlyInterface && d.accessible {
			sel.X = d.projectInterface(sel.X)
		} else if address || (!ok && !pointer && !d.accessible) {
			sel.X = addrOf(sel.X.Pos(), sel.X)
		}
		pre = append(pre, w.cleanupBind(&sel.X))
		if d.earlyInterface && !d.accessible && len(call.ArgList) > 0 && (!ok || pointer || address || d.embeddedPtr) {
			plan.isMethod, plan.method = true, sel.Sel.Value
			plan.recv.single = sel.X.(*syntax.Name).Value
			plan.fun = capturePiece{expr: sel, capture: true, typ: w.fl.pkg.info.TypeOf(signature.Fun)}
			if !pointer && (address || !ok) {
				d.outerType = types2.NewPointer(d.outerType)
			}
			w.projectPrivateInterface(pos, &plan, d)
			pre = append(pre, plan.early...)
			call.Fun = plan.fun.expr
		}
	}
	pre = w.captureCleanupArgs(call, signature, pre)
	if plan.checkFault != nil {
		return append(pre, plan.checkFault)
	}
	return append(pre, w.cleanupBind(&call.Fun))
}

// splitLateRecv binds the base before the argument calls and the
// selected receiver after them: the promoted path is walked on the
// saved base, so the copy holds the receiver alone.
func (fc *funcLower) splitLateRecv(plan *callPlan, s *types2.Selection) {
	recv := plan.recv
	pos := recv.expr.Pos()
	late := capturePiece{
		expr:    nameOf(pos, recv.single),
		text:    gen(recv.single),
		start:   recv.start,
		end:     recv.end,
		capture: true,
		single:  fc.nextFun(),
	}
	late.expr, late.text, late.typ = fc.recvTarget(s, late.expr, late.text)
	switch {
	case methodRecvIsPtr(s) && !isPtrType(late.typ):
		late.takeAddr = true
	case !methodRecvIsPtr(s) && isPtrType(late.typ):
		late.takeDeref = true
	}
	plan.late = late
	plan.hasLate = true
}

// materializePromoted binds the promoted method value from the receiver
// snapshot. The method value is bound after the receiver and the
// arguments, where plain defer copies the selected receiver.
func (fc *funcLower) materializePromoted(plan *callPlan, call *syntax.CallExpr) {
	pos := call.Fun.Pos()
	base := plan.recv.single
	if plan.hasLate {
		base = plan.late.single
	}
	value := syntax.Expr(selOf(pos, nameOf(pos, base), plan.method))
	text := gen(base + "." + plan.method)
	if len(plan.typeArgs) > 0 {
		args := make([]syntax.Expr, len(plan.typeArgs))
		names := make([]string, len(plan.typeArgs))
		for i, arg := range plan.typeArgs {
			args[i] = nameOf(pos, arg.single)
			names[i] = arg.single
		}
		value = at(&syntax.IndexExpr{X: value, Index: listOf(pos, args)}, pos)
		text = cat(text, gen("["+strings.Join(names, ", ")+"]"))
	}
	plan.fun.capture = true
	plan.fun.single = fc.nextFun()
	plan.fun.expr = value
	plan.fun.text = text
	plan.fun.typ = fc.fl.pkg.info.TypeOf(call.Fun)
}
