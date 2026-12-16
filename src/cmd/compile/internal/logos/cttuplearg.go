// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"cmp"
	"fmt"
	"slices"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// ctTupleCall is one direct comptime-method call whose argument list holds
// exactly one multi-valued expression. After rewriteMethodCall prepends the
// receiver, the tuple no longer stands alone and neither the unified-IR
// writer nor plain Go can express the call. The lowering below expands it
// into statement temporaries before the noder writes it.
type ctTupleCall struct {
	call       *syntax.CallExpr
	sel        *syntax.SelectorExpr
	methodExpr bool
	recv       syntax.Expr   // selector receiver, or args[0] for a method expression
	pre        []syntax.Expr // plain arguments before the tuple, excluding the receiver
	tup        syntax.Expr   // the multi-result argument
	arity      int           // tuple length
	recvAddr   bool          // temporary holds &recv so pointer methods mutate the caller
}

// ctMethodCallee is one direct call of a comptime generic method.
type ctMethodCallee struct {
	sel        *syntax.SelectorExpr
	recv       syntax.Expr // selector receiver, or args[0] for a method expression
	origin     *types2.Func
	id         string // instance the call instantiates; "" when only the origin proves it
	methodExpr bool
}

// ctMethodCalleeOf reports whether call is a direct call of a comptime
// generic method. A site key proves the call rewrites; when the reduced
// instance body has not been rechecked yet, the generic method origin
// proves it instead. Anything else (a non-method call, a method value or
// interface dispatch) is out of scope.
func ctMethodCalleeOf(info *types2.Info, call *syntax.CallExpr) (ctMethodCallee, bool) {
	fun := syntax.Unparen(call.Fun)
	if idx, ok := fun.(*syntax.IndexExpr); ok {
		fun = syntax.Unparen(idx.X)
	}
	sel, ok := fun.(*syntax.SelectorExpr)
	if !ok {
		return ctMethodCallee{}, false
	}
	var mc ctMethodCallee
	mc.sel = sel
	method := false
	if id := info.LogosCtSiteKeys[sel.Sel]; id != "" {
		for _, rec := range info.LogosCtInst {
			if rec.ID == id && rec.Origin.Signature().Recv() != nil {
				method = true
				mc.origin = rec.Origin
				mc.id = id
				break
			}
		}
	}
	if !method {
		if fn, ok := info.Uses[sel.Sel].(*types2.Func); ok && fn.Signature().Recv() != nil {
			if _, ok := info.LogosCtGenerics[fn.Origin()]; ok {
				method = true
				mc.origin = fn.Origin()
			}
		}
	}
	if !method || mc.origin == nil {
		return ctMethodCallee{}, false
	}
	selection, ok := info.Selections[sel]
	if !ok {
		return ctMethodCallee{}, false
	}
	mc.methodExpr = selection.Kind() == types2.MethodExpr
	if !mc.methodExpr && selection.Kind() != types2.MethodVal {
		return ctMethodCallee{}, false
	}
	if mc.methodExpr {
		if len(call.ArgList) == 0 {
			return ctMethodCallee{}, false
		}
		mc.recv = call.ArgList[0]
	} else {
		mc.recv = sel.X
	}
	return mc, true
}

// ctTupleSiteOf reports whether call is a direct comptime-method call with
// exactly one multi-valued argument. A site key proves the call rewrites;
// when the reduced instance body has not been rechecked yet, the generic
// method origin proves it instead. Anything else (two spreads, a dot-dot-dot
// call, a non-method call) is out of scope and keeps today's behavior.
func ctTupleSiteOf(info *types2.Info, call *syntax.CallExpr) (*ctTupleCall, bool) {
	if call.HasDots {
		return nil, false
	}
	mc, ok := ctMethodCalleeOf(info, call)
	if !ok {
		return nil, false
	}
	site := &ctTupleCall{call: call, sel: mc.sel, methodExpr: mc.methodExpr}
	rest := call.ArgList
	if mc.methodExpr {
		if len(rest) == 0 {
			return nil, false
		}
		site.recv = rest[0]
		rest = rest[1:]
	} else {
		site.recv = mc.sel.X
	}
	tupIdx := -1
	for i, arg := range rest {
		tup, ok := info.TypeOf(arg).(*types2.Tuple)
		if !ok || tup.Len() < 2 {
			continue
		}
		// A multi-value argument in a call is a call result or a map
		// receive. A tuple-typed variable is one value and keeps the
		// direct call, so only those two shapes desugar.
		switch syntax.Unparen(arg).(type) {
		case *syntax.CallExpr, *syntax.IndexExpr:
		default:
			continue
		}
		if tupIdx >= 0 {
			return nil, false
		}
		tupIdx = i
		site.tup = arg
		site.arity = tup.Len()
	}
	if tupIdx < 0 {
		return nil, false
	}
	site.pre = rest[:tupIdx:tupIdx]
	if recv := mc.origin.Signature().Recv(); recv != nil {
		if _, wantPtr := types2.Unalias(recv.Type()).(*types2.Pointer); wantPtr {
			outerType := info.TypeOf(site.recv)
			if fields, _, ok := ctGroupRecvFields(outerType, mc.sel, info, mc.origin); ok {
				if ctGroupPathHasPointer(outerType, fields) {
					// A pointer step on the promotion path already
					// holds the address the pointer method needs,
					// so the call expands and the temporary keeps
					// the receiver as is.
				} else {
					// An all-value promotion path reaches the
					// embedded receiver only through the outer
					// variable, so the temporary holds its
					// address. Anything else keeps the checker's
					// pointer-method error.
					if !ctTupleAddressable(info, site.recv) {
						return nil, false
					}
					site.recvAddr = true
				}
			} else if _, isPtr := types2.Unalias(outerType).(*types2.Pointer); !isPtr {
				// A pointer method must reach the caller's variable, so
				// the temporary holds its address. Anything else keeps
				// the checker's pointer-method error.
				if !ctTupleAddressable(info, site.recv) {
					return nil, false
				}
				site.recvAddr = true
			}
		}
	}
	return site, true
}

// ctTupleAddressable reports whether e can take & in Go: a variable, a
// selection or index into addressable storage (never a map index), a
// slice index (addressable even when the slice value is not, through a
// named slice type), an index into a pointer to an array (the implicit
// dereference stays addressable even when the pointer-producing operand
// is not), a field selected through a pointer (the implicit dereference
// stays addressable even when the pointer-producing operand is not), or
// a pointer dereference. Anything else keeps the checker's
// pointer-method error instead of a temporary.
func ctTupleAddressable(info *types2.Info, e syntax.Expr) bool {
	switch e := syntax.Unparen(e).(type) {
	case *syntax.Name:
		if e.Value == "_" {
			return false
		}
		_, ok := info.Uses[e].(*types2.Var)
		return ok
	case *syntax.SelectorExpr:
		if t := info.TypeOf(e.X); t != nil {
			if _, ok := types2.Unalias(t).(*types2.Pointer); ok {
				return true
			}
		}
		return ctTupleAddressable(info, e.X)
	case *syntax.IndexExpr:
		if t := info.TypeOf(e.X); t != nil {
			if v, ok := ctTupleContainer(t); ok {
				return v
			}
		}
		return ctTupleAddressable(info, e.X)
	case *syntax.Operation:
		return e.Op == syntax.Mul && e.Y == nil
	default:
		return false
	}
}

// ctTupleContainer reports whether an index into a value of type t is
// addressable without inspecting the indexed value itself: a map index
// never is, a slice index always is, and an index into a pointer to an
// array is through the implicit dereference. Named types report through
// their underlying container. The second result is false when the
// indexed value itself decides, as for an array value.
func ctTupleContainer(t types2.Type) (bool, bool) {
	u := types2.Unalias(t)
	if named, ok := u.(*types2.Named); ok {
		u = named.Underlying()
	}
	switch u := u.(type) {
	case *types2.Map:
		return false, true
	case *types2.Slice:
		return true, true
	case *types2.Pointer:
		elem := types2.Unalias(u.Elem())
		if named, ok := elem.(*types2.Named); ok {
			elem = named.Underlying()
		}
		if _, ok := elem.(*types2.Array); ok {
			return true, true
		}
	}
	return false, false
}

// ctGroupPathHasPointer reports whether the promotion path from recvType
// through fields already supplies the address a pointer method needs: the
// outer type is a pointer, a step passes through a pointer, or the
// effective receiver is a pointer. Only an all-value path needs the
// caller's address. It inspects types alone, so callers decide legality
// and address capture separately.
func ctGroupPathHasPointer(recvType types2.Type, fields []*types2.Var) bool {
	if _, ok := types2.Unalias(recvType).(*types2.Pointer); ok {
		return true
	}
	for _, field := range fields {
		if _, ok := types2.Unalias(field.Type()).(*types2.Pointer); ok {
			return true
		}
	}
	return false
}

// ctGroupProjAddressable reports whether the promoted projection of recv
// through fields can take &: a step through a pointer stays addressable
// through the implicit dereference even when the pointer-producing
// operand is not, and a pointer effective receiver already holds the
// address the pointer method needs, so only a pure value path falls
// back to the addressability of recv itself.
func ctGroupProjAddressable(info *types2.Info, recv syntax.Expr, recvType types2.Type, fields []*types2.Var) bool {
	return ctGroupPathHasPointer(recvType, fields) || ctTupleAddressable(info, recv)
}

// ctTupleNamer mints temporary names for one instance body, where no file
// counter is available. Main files use fileLower.cswName instead so the
// names stay unique across every lowering pass of the file.
type ctTupleNamer struct {
	seq int
}

func (m *ctTupleNamer) next(prefix string) string {
	m.seq++
	return fmt.Sprintf("_logos_%s%d", prefix, m.seq)
}

// desugarCtTupleCalls expands every comptime-method call of the file that
// holds a multi-result argument beside other arguments into statement
// temporaries in evaluation order: the receiver, every argument before the
// multi-result call, then the multi-result call itself, then the outer call
// with the temporaries. The tree keeps the selector form so the finish pass
// still recognizes the site; the recheck after lowering types the fresh
// names. It runs after comptime retirement (so ejected text already holds
// the original shape) and after const-for unrolling (so each copy is
// desugared with names unique to the file).
func (fl *fileLower) desugarCtTupleCalls() {
	fl.expandCtTuples(fl.file, fl.pkg.info, fl.cswName, fl.ctTupleSpellLowered)
}

func (fl *fileLower) expandCtTuples(root syntax.Node, info *types2.Info, fresh func(string) string, spell func(syntax.Pos, types2.Type) (syntax.Expr, bool)) {
	var sites []*ctTupleCall
	syntax.Inspect(root, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			if site, ok := ctTupleSiteOf(info, call); ok {
				sites = append(sites, site)
			}
		}
		return true
	})
	if len(sites) == 0 {
		return
	}
	original := cfParents(root)
	parents := original
	for _, site := range sites {
		if parents == nil {
			parents = cfParents(root)
		}
		place := ctTuplePlace(site.call, info, parents, nil)
		if place.inline() {
			if !ctTupleCanWrap(site.call, info, original) {
				fl.cfError(site.tup.Pos(), "tuple argument is not assignable here: expanding the call would move recover into a nested function; assign the results before the call")
				continue
			}
			if !site.wrap(info, fresh, spell) {
				continue
			}
		} else {
			site.hoist(place, fresh)
		}
		fl.changed = true
		parents = nil
	}
}

// ctTupleSpellLowered spells one result type of a wrapped tuple-argument
// call for the file recheck: the lowered shape the recheck derives for
// the rewritten call. A spelling that would need a new import or runtime
// helper past the import flush reports false, so the site keeps today's
// shape instead of failing the recheck on a missing import.
func (fl *fileLower) ctTupleSpellLowered(pos syntax.Pos, t types2.Type) (syntax.Expr, bool) {
	needRT := fl.needRT
	imports := len(fl.getGenImports().order)
	native, _, ok := fl.ctTupleResultSpelling(pos, t, nil)
	if !ok || fl.needRT != needRT || len(fl.getGenImports().order) != imports {
		return nil, false
	}
	return native, true
}

func (fl *fileLower) ctTupleResultSpelling(pos syntax.Pos, t types2.Type, origin *types2.Func) (syntax.Expr, string, bool) {
	scope, at := fl.ejectMethodScope(pos)
	native, text, ok := fl.spellLoweredBoth(t, pos)
	if !ok {
		if !spellableType(t, fl.pkg.tpkg) {
			return nil, "", false
		}
		text = fl.sourceTypeString(t, fl.caseTypeQualifier)
		native, ok = typeExprAt(text, pos)
		if !ok {
			return nil, "", false
		}
	}
	if scope == nil {
		return native, text, true
	}
	if n, ok := native.(*syntax.Name); ok && n.Value != text {
		return native, text, true
	}
	shadowed := func(obj *types2.TypeName) bool {
		return (obj.Pkg() == nil || obj.Pkg() == fl.pkg.tpkg) && !ctTupleBinds(scope, at, obj)
	}
	if target, found := embeddedCaseTarget(t, fl.caseTypeQualifier, shadowed); found {
		if obj := target.obj; obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() {
			if file := fl.pkg.info.Scopes[fl.file]; file == nil || !ctTupleBinds(file, syntax.Pos{}, obj) {
				return nil, "", false
			}
		}
		target.whole = text
		alias := fl.captureCaseTypeName(target)
		return nameOf(pos, alias), alias, true
	}
	bind := ctTupleBinding{fl: fl, scope: scope, pos: at, origin: origin}
	bind.typ(native, t)
	if bind.failed {
		return nil, "", false
	}
	if bind.changed {
		text = renderExpr(native)
	}
	return native, text, true
}

type ctTupleBinding struct {
	fl      *fileLower
	scope   *types2.Scope
	pos     syntax.Pos
	origin  *types2.Func
	changed bool
	failed  bool
}

func ctTupleBinds(scope *types2.Scope, pos syntax.Pos, obj *types2.TypeName) bool {
	got, ok := scope.LookupParent(obj.Name(), pos).(*types2.TypeName)
	return ok && (got == obj || types2.Identical(got.Type(), obj.Type()))
}

func (b *ctTupleBinding) name(expr syntax.Expr, obj *types2.TypeName) {
	if obj == nil {
		return
	}
	if sel, ok := expr.(*syntax.SelectorExpr); ok {
		q, ok := sel.X.(*syntax.Name)
		if ok && obj.Pkg() != nil {
			alias := b.fl.unshadowedQualifier(obj.Pkg(), q.Value, b.scope, b.pos)
			if alias != q.Value {
				q.Value, b.changed = alias, true
			}
		}
		return
	}
	n, ok := expr.(*syntax.Name)
	if !ok || n.Value != obj.Name() || ctTupleBinds(b.scope, b.pos, obj) {
		return
	}
	if pkg := obj.Pkg(); pkg != nil && pkg != b.fl.pkg.tpkg {
		return
	}
	if alias := b.capture(n, obj); alias != "" {
		n.Value, b.changed = alias, true
	} else {
		b.failed = true
	}
}

func (b *ctTupleBinding) capture(node *syntax.Name, obj *types2.TypeName) string {
	file := b.fl.pkg.info.Scopes[b.fl.file]
	if obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() || file != nil && ctTupleBinds(file, syntax.Pos{}, obj) {
		return b.fl.captureCaseTypeName(caseAliasTarget{obj: obj})
	}
	for scope := b.scope; scope != nil && scope != types2.Universe; scope = scope.Parent() {
		for _, name := range scope.Names() {
			alt, ok := scope.Lookup(name).(*types2.TypeName)
			if ok && alt.IsAlias() && types2.Identical(alt.Type(), obj.Type()) && ctTupleBinds(b.scope, b.pos, alt) {
				return name
			}
		}
	}
	if obj.Pkg() != nil {
		return ""
	}
	info := b.fl.pkg.info
	if info.LogosCtBuiltinTypes == nil {
		info.LogosCtBuiltinTypes = make(map[syntax.Expr]types2.Type)
	}
	info.LogosCtBuiltinTypes[node] = obj.Type()
	name := "_logos_tuple_type_" + obj.Name()
	if base.LogosEject == "" || b.origin == nil {
		return name
	}
	pkg := b.fl.pkg.tpkg
	if !ctTupleBinds(pkg.Scope(), syntax.Pos{}, obj) {
		alias, err := ctEjectBuiltinAlias(pkg, cmp.Or(base.LogosEjectImportPath, pkg.Path()), b.origin, obj)
		if err != nil {
			b.fl.cfError(b.pos, "%v", err)
			return ""
		}
		owner := b.origin.Pkg()
		q := b.fl.ensureEjectImport(owner.Path(), b.pos)
		if q == "" {
			return ""
		}
		return b.fl.unshadowedQualifier(owner, q, b.scope, b.pos) + "." + alias
	}
	if err := ctEjectLocalFile(pkg, b.fl.file, "type "+name+" = "+obj.Name()); err != nil {
		b.fl.cfError(b.pos, "%v", err)
		return ""
	}
	return name
}

func (b *ctTupleBinding) typ(expr syntax.Expr, t types2.Type) {
	expr = syntax.Unparen(expr)
	switch v := t.(type) {
	case *types2.ConstView:
		b.typ(expr, v.Elem)
	case *types2.ReadonlyDescendants:
		b.typ(expr, v.Elem)
	case *types2.Option:
		if idx, ok := expr.(*syntax.IndexExpr); ok && !types2.LogosOptionIsBare(v.Elem) {
			expr = idx.Index
		}
		b.typ(expr, v.Elem)
	case *types2.LogosTuple:
		b.typ(expr, v.Underlying())
	case *types2.Alias:
		b.alias(expr, v)
	default:
		b.goType(expr, t)
	}
}

func (b *ctTupleBinding) alias(expr syntax.Expr, a *types2.Alias) {
	base := expr
	idx, indexed := expr.(*syntax.IndexExpr)
	if indexed {
		base = idx.X
	}
	if sel, ok := base.(*syntax.SelectorExpr); ok {
		base = sel.Sel
	}
	n, named := base.(*syntax.Name)
	if named && n.Value == a.Obj().Name() && indexed == (a.TypeArgs().Len() != 0) {
		b.instance(expr, a.Obj(), a.TypeArgs())
		return
	}
	b.typ(expr, types2.Unalias(a))
}

func (b *ctTupleBinding) instance(expr syntax.Expr, obj *types2.TypeName, args *types2.TypeList) {
	idx, ok := expr.(*syntax.IndexExpr)
	if !ok {
		b.name(expr, obj)
		return
	}
	b.name(idx.X, obj)
	if list, ok := idx.Index.(*syntax.ListExpr); ok && len(list.ElemList) == args.Len() {
		for i, arg := range list.ElemList {
			b.typ(arg, args.At(i))
		}
	} else if args.Len() == 1 {
		b.typ(idx.Index, args.At(0))
	}
}

func (b *ctTupleBinding) goType(expr syntax.Expr, t types2.Type) {
	switch v := t.(type) {
	case *types2.Basic:
		obj, _ := types2.Universe.Lookup(v.Name()).(*types2.TypeName)
		if v.Kind() == types2.UnsafePointer {
			obj, _ = types2.Unsafe.Scope().Lookup("Pointer").(*types2.TypeName)
		}
		b.name(expr, obj)
	case *types2.TypeParam:
		b.name(expr, v.Obj())
	case *types2.Named:
		b.instance(expr, v.Obj(), v.TypeArgs())
	case *types2.Map:
		m := expr.(*syntax.MapType)
		b.typ(m.Key, v.Key())
		b.typ(m.Value, v.Elem())
	case interface{ Elem() types2.Type }:
		b.element(expr, v.Elem())
	default:
		b.fields(expr, t)
	}
}

func (b *ctTupleBinding) element(expr syntax.Expr, elem types2.Type) {
	switch e := expr.(type) {
	case *syntax.ArrayType:
		b.typ(e.Elem, elem)
	case *syntax.SliceType:
		b.typ(e.Elem, elem)
	case *syntax.DotsType:
		b.typ(e.Elem, elem)
	case *syntax.ChanType:
		b.typ(e.Elem, elem)
	case *syntax.Operation:
		b.typ(e.X, elem)
	}
}

func (b *ctTupleBinding) fields(expr syntax.Expr, t types2.Type) {
	switch v := t.(type) {
	case *types2.Struct:
		for i, field := range expr.(*syntax.StructType).FieldList {
			b.typ(field.Type, v.Field(i).Type())
		}
	case *types2.Interface:
		for i, field := range expr.(*syntax.InterfaceType).MethodList {
			if i < v.NumExplicitMethods() {
				b.typ(field.Type, v.ExplicitMethod(i).Type())
			} else {
				b.typ(field.Type, v.EmbeddedType(i-v.NumExplicitMethods()))
			}
		}
	case *types2.Signature:
		fn := expr.(*syntax.FuncType)
		for i, field := range fn.ParamList {
			b.typ(field.Type, v.Params().At(i).Type())
		}
		for i, field := range fn.ResultList {
			b.typ(field.Type, v.Results().At(i).Type())
		}
	}
}

// desugarCtTupleBody expands tuple-argument comptime-method calls in one
// reduced instance declaration and its helpers before the fresh check
// types them. Detection runs on the reducer's facts; the fresh check then
// assigns site keys to the plain calls as usual.
func desugarCtTupleBody(fl *fileLower, info *types2.Info, mint *ctTupleNamer, roots ...syntax.Node) {
	spell := func(pos syntax.Pos, t types2.Type) (syntax.Expr, bool) {
		if spellableType(t, fl.ct.consumer) {
			return fl.ctCaseTypeExpr(pos, t), true
		}
		return fl.ctTypeExpr(pos, t), true
	}
	for _, root := range roots {
		fl.expandCtTuples(root, info, mint.next, spell)
	}
}

func (site *ctTupleCall) hoist(place ctTuplePlacement, fresh func(string) string) {
	temps := ctTupleBindTemps(site, fresh, place.callbacksInsideOut)
	if place.block != nil {
		stmt := *place.block
		*place.block = blockEndingAt(stmt.Pos(), syntax.EndPos(stmt), append(temps, stmt))
	} else {
		*place.list = slices.Insert(*place.list, place.index, temps...)
	}
}

func ctTupleBindTemps(site *ctTupleCall, fresh func(string) string, callbacksInsideOut []*syntax.CallExpr) []syntax.Stmt {
	temps := make([]syntax.Stmt, 0, len(callbacksInsideOut)+len(site.pre)+2)
	for _, call := range slices.Backward(callbacksInsideOut) {
		pos := syntax.StartPos(call.Fun)
		name := fresh("mtupfun")
		temps = append(temps, defineOf(pos, []syntax.Expr{nameOf(pos, name)}, []syntax.Expr{call.Fun}))
		call.Fun = nameOf(pos, name)
	}
	pos := site.call.Pos()
	recvName := nameOf(pos, fresh("mtuprecv"))
	recvRHS := site.recv
	if site.recvAddr {
		recvRHS = addrOf(pos, site.recv)
	}
	temps = append(temps, defineOf(pos, []syntax.Expr{recvName}, []syntax.Expr{recvRHS}))
	newArgs := []syntax.Expr{recvName}
	for _, arg := range site.pre {
		name := nameOf(pos, fresh("mtup"))
		temps = append(temps, defineOf(pos, []syntax.Expr{name}, []syntax.Expr{arg}))
		newArgs = append(newArgs, name)
	}
	var lhs []syntax.Expr
	for k := 0; k < site.arity; k++ {
		lhs = append(lhs, nameOf(pos, fresh("mtup")))
	}
	temps = append(temps, defineOf(pos, lhs, []syntax.Expr{site.tup}))
	newArgs = append(newArgs, lhs...)
	if site.methodExpr {
		site.call.ArgList = newArgs
	} else {
		// The call is still a method call until the finish pass
		// prepends the receiver, so the receiver stays in the
		// selector and only the plain arguments carry over.
		site.sel.X = recvName
		site.call.ArgList = newArgs[1:]
	}
	return temps
}

// ctTupleTrivial reports whether evaluating e has no observable effects that
// hoisting ahead of the statement could reorder: a name, a literal, a
// selection on a trivial base, or a list of trivial operands. It guards only
// assignment targets evaluated before the expanded call.
func ctTupleTrivial(e syntax.Expr) bool {
	if e == nil {
		return true
	}
	switch e := syntax.Unparen(e).(type) {
	case *syntax.Name, *syntax.BasicLit:
		return true
	case *syntax.SelectorExpr:
		return ctTupleTrivial(e.X)
	case *syntax.ListExpr:
		for _, el := range e.ElemList {
			if !ctTupleTrivial(el) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// ctExprHasDirectRecover reports whether e calls the recover builtin
// outside any function literal. Wrapping e in a generated closure moves
// that call out of the directly deferred function, so it returns nil
// instead of stopping the panic. A recover nested in a function literal
// is already indirect, and a recover name shadowed by a local
// declaration is an ordinary call, so neither counts.
func ctExprHasDirectRecover(e syntax.Expr, info *types2.Info) bool {
	found := false
	syntax.Inspect(e, func(n syntax.Node) bool {
		if found {
			return false
		}
		switch n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		}
		call, ok := n.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if unsafeLayoutCall(call, info) {
			return false
		}
		name, ok := syntax.Unparen(call.Fun).(*syntax.Name)
		if !ok || name.Value != "recover" || len(call.ArgList) != 0 {
			return true
		}
		if obj := info.Uses[name]; obj != nil {
			if _, ok := obj.(*types2.Builtin); !ok {
				return true
			}
		}
		found = true
		return false
	})
	return found
}

func (site *ctTupleCall) wrap(info *types2.Info, fresh func(string) string, spell func(syntax.Pos, types2.Type) (syntax.Expr, bool)) bool {
	var results []types2.Type
	switch t := info.TypeOf(site.call).(type) {
	case *types2.Tuple:
		for i := range t.Len() {
			results = append(results, t.At(i).Type())
		}
	case nil:
		// A void call has no type; it still expands in place, with
		// the rewritten call as an expression statement.
	default:
		results = append(results, t)
	}
	pos := site.call.Pos()
	fields := make([]*syntax.Field, 0, len(results))
	for _, r := range results {
		e, ok := spell(pos, r)
		if !ok {
			return false
		}
		fields = append(fields, at(&syntax.Field{Type: e}, pos))
	}
	temps := ctTupleBindTemps(site, fresh, nil)
	cpy := *site.call
	inner := &cpy
	tail := syntax.Stmt(returnOf(pos, []syntax.Expr{inner}))
	if len(results) == 0 {
		tail = exprStmtOf(pos, inner)
	}
	lit := at(&syntax.FuncLit{
		Type: at(&syntax.FuncType{ResultList: fields}, pos),
		Body: blockOf(pos, append(temps, tail)),
	}, pos)
	site.call.Fun = lit
	site.call.ArgList = nil
	site.call.HasDots = false
	return true
}
