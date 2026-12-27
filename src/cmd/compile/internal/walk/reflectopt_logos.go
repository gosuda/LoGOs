// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"go/constant"
	"reflect"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/reflectdata"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
	"cmd/internal/obj"
	"cmd/internal/src"
)

// LogosOptimizeReflectPackage folds statically resolvable reflect queries
// across every function in pkg before inlining, devirtualization, and escape
// analysis so unused reflect.TypeFor/abi.TypeFor generic instantiations and
// interface conversions disappear before escape analysis and deadcode.
func LogosOptimizeReflectPackage(pkg *ir.Package) {
	if base.Debug.LogosReflectOpt == 0 || pkg == nil {
		return
	}
	if logosSkipReflectOptPkg() {
		return
	}
	prev := ir.CurFunc
	defer func() { ir.CurFunc = prev }()
	for _, fn := range pkg.Funcs {
		ir.CurFunc = fn
		logosOptimizeReflect(fn)
	}
}

func logosSkipReflectOptPkg() bool {
	if base.Ctxt == nil {
		return true
	}
	switch base.Ctxt.Pkgpath {
	case "reflect", "runtime", "internal/reflectlite", "internal/abi":
		return true
	}
	return false
}

type logosStaticReflectLocal struct {
	def     *ir.AssignStmt
	typ     *types.Type
	isValue bool
	sideEff ir.Node
}

type logosReflectOptPass struct {
	fn     *ir.Func
	locals map[*ir.Name]*logosStaticReflectLocal
	folded bool
}

func logosOptimizeReflect(fn *ir.Func) {
	if base.Debug.LogosReflectOpt == 0 || fn == nil || len(fn.Body) == 0 || logosSkipReflectOptPkg() {
		return
	}
	pass := &logosReflectOptPass{
		fn:     fn,
		locals: logosCollectStaticReflectLocals(fn),
	}
	var edit func(ir.Node) ir.Node
	edit = func(n ir.Node) ir.Node {
		if n == nil {
			return nil
		}
		if as, ok := n.(*ir.AssignStmt); ok && as.Op() == ir.OAS && as.Def {
			if nm, ok := as.X.(*ir.Name); ok && pass.locals[nm] != nil && pass.locals[nm].def == as {
				// Keep candidate local definitions intact until all uses are
				// folded; unused definitions are stripped below.
				return n
			}
		}
		if repl := pass.tryFold(n, edit); repl != nil {
			pass.folded = true
			return repl
		}
		ir.EditChildren(n, edit)
		if repl := pass.tryFold(n, nil); repl != nil {
			pass.folded = true
			return repl
		}
		return n
	}
	for i := range fn.Body {
		fn.Body[i] = edit(fn.Body[i])
	}
	if !pass.folded || len(pass.locals) == 0 {
		return
	}
	reads := make(map[*ir.Name]int, len(pass.locals))
	ir.Visit(fn, func(n ir.Node) {
		if as, ok := n.(*ir.AssignStmt); ok && as.Op() == ir.OAS && as.Def {
			if nm, ok := as.X.(*ir.Name); ok && pass.locals[nm] != nil && pass.locals[nm].def == as {
				if as.Y != nil {
					ir.Visit(as.Y, func(y ir.Node) {
						if yn, ok := y.(*ir.Name); ok && pass.locals[yn] != nil {
							reads[yn]++
						}
					})
				}
				return
			}
		}
		if nm, ok := n.(*ir.Name); ok && pass.locals[nm] != nil {
			reads[nm]++
		}
	})
	for nm, info := range pass.locals {
		if reads[nm] != 0 || info.def == nil {
			continue
		}
		pos := info.def.Pos()
		if info.sideEff != nil && !logosIsPureNoPanic(info.sideEff) {
			blank := typecheck.Stmt(ir.NewAssignStmt(pos, ir.BlankNode, info.sideEff))
			info.def.PtrInit().Append(blank)
		}
		info.def.Y = typecheck.Expr(ir.NewZero(pos, nm.Type()))
	}
}

func logosCollectStaticReflectLocals(fn *ir.Func) map[*ir.Name]*logosStaticReflectLocal {
	hasGoto := false
	assignCount := make(map[*ir.Name]int)
	defs := make(map[*ir.Name]*ir.AssignStmt)
	noteTarget := func(x ir.Node) {
		for x != nil {
			switch u := x.(type) {
			case *ir.Name:
				assignCount[u]++
				return
			case *ir.SelectorExpr:
				x = u.X
			case *ir.IndexExpr:
				x = u.X
			case *ir.ParenExpr:
				x = u.X
			default:
				return
			}
		}
	}
	ir.Visit(fn, func(n ir.Node) {
		switch s := n.(type) {
		case *ir.BranchStmt:
			if s.Op() == ir.OGOTO {
				hasGoto = true
			}
		case *ir.AssignStmt:
			noteTarget(s.X)
			if s.Op() == ir.OAS && s.Def {
				if nm, ok := s.X.(*ir.Name); ok && nm.Class == ir.PAUTO && nm.Curfn == fn && !nm.Addrtaken() && !nm.IsClosureVar() && !nm.Byval() {
					defs[nm] = s
				}
			}
		case *ir.AssignListStmt:
			for _, l := range s.Lhs {
				noteTarget(l)
			}
		case *ir.AssignOpStmt:
			noteTarget(s.X)
		case *ir.RangeStmt:
			noteTarget(s.Key)
			noteTarget(s.Value)
		case *ir.ClosureExpr:
			for _, cv := range s.Func.ClosureVars {
				assignCount[cv.Canonical()] += 2
			}
		}
	})
	if hasGoto || len(defs) == 0 {
		return nil
	}
	var out map[*ir.Name]*logosStaticReflectLocal
	for nm, def := range defs {
		if assignCount[nm] != 1 || def.Y == nil {
			continue
		}
		if t, se, ok := logosResolveReflectTypeExpr(def.Y, out); ok {
			if out == nil {
				out = make(map[*ir.Name]*logosStaticReflectLocal)
			}
			out[nm] = &logosStaticReflectLocal{def: def, typ: t, isValue: false, sideEff: se}
			continue
		}
		if t, inner, ok := logosResolveConcreteValueOf(def.Y); ok {
			if out == nil {
				out = make(map[*ir.Name]*logosStaticReflectLocal)
			}
			out[nm] = &logosStaticReflectLocal{def: def, typ: t, isValue: true, sideEff: inner}
		}
	}
	return out
}

func (p *logosReflectOptPass) tryFold(n ir.Node, editChild func(ir.Node) ir.Node) ir.Node {
	switch n := n.(type) {
	case *ir.TypeAssertExpr:
		if n.Op() == ir.ODOTTYPE {
			return p.tryFoldTypeAssert(n, editChild)
		}
	case *ir.BinaryExpr:
		if n.Op() == ir.OEQ || n.Op() == ir.ONE {
			return p.tryFoldTypeEq(n, editChild)
		}
	case *ir.SelectorExpr:
		if n.Op() == ir.ODOT {
			return p.tryFoldStructFieldSel(n, editChild)
		}
	case *ir.CallExpr:
		return p.tryFoldCall(n, editChild)
	}
	return nil
}

func (p *logosReflectOptPass) tryFoldTypeAssert(ta *ir.TypeAssertExpr, editChild func(ir.Node) ir.Node) ir.Node {
	target := ta.Type()
	if target == nil || target.IsInterface() || target.HasShape() {
		return nil
	}
	icall, ok := logosPeelConvNop(ta.X).(*ir.CallExpr)
	if !ok {
		return nil
	}
	recv, mname, args, ok := logosReflectMethodCall(icall, "Value")
	if !ok || mname != "Interface" || len(args) != 0 {
		return nil
	}
	pos := ta.Pos()
	var init ir.Nodes
	init.Append(ta.Init()...)
	init.Append(icall.Init()...)

	// Pattern 1: reflect.New(tExpr).Interface().(*T) -> new(T)
	if target.IsPtr() && !target.Elem().NotInHeap() {
		if rcall, ok := logosPeelConvNop(recv).(*ir.CallExpr); ok && logosIsReflectPkgFunc(rcall, "New") && len(rcall.Args) == 1 {
			if t, se, ok := logosResolveReflectTypeExpr(rcall.Args[0], p.locals); ok && types.Identical(logosFormalType(t), logosFormalType(target.Elem())) {
				init.Append(rcall.Init()...)
				logosAppendSideEffect(&init, pos, se, editChild)
				nw := typecheck.Expr(ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(target.Elem())))
				if !types.Identical(nw.Type(), target) {
					nw = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONVNOP, target, nw))
				}
				return ir.InitExpr(init, nw)
			}
		}
	}

	// Pattern 2: reflect.Zero(tExpr).Interface().(T) -> zero value of T
	if rcall, ok := logosPeelConvNop(recv).(*ir.CallExpr); ok && logosIsReflectPkgFunc(rcall, "Zero") && len(rcall.Args) == 1 {
		if t, se, ok := logosResolveReflectTypeExpr(rcall.Args[0], p.locals); ok && types.Identical(logosFormalType(t), logosFormalType(target)) {
			init.Append(rcall.Init()...)
			logosAppendSideEffect(&init, pos, se, editChild)
			z := typecheck.Expr(ir.NewZero(pos, target))
			return ir.InitExpr(init, z)
		}
	}

	// Pattern 3: reflect.ValueOf(x).Interface().(T) -> x
	if t, inner, ok := logosResolveConcreteValueOf(recv); ok && types.Identical(logosFormalType(t), logosFormalType(target)) {
		if rcall, ok := logosPeelConvNop(recv).(*ir.CallExpr); ok {
			init.Append(rcall.Init()...)
		}
		if editChild != nil {
			inner = editChild(inner)
		}
		out := inner
		if !types.Identical(out.Type(), target) {
			out = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONVNOP, target, out))
		}
		return ir.InitExpr(init, out)
	}
	return nil
}

func (p *logosReflectOptPass) tryFoldTypeEq(b *ir.BinaryExpr, editChild func(ir.Node) ir.Node) ir.Node {
	if b.X == nil || b.Y == nil || !isReflectType(b.X.Type(), "Type") || !isReflectType(b.Y.Type(), "Type") {
		return nil
	}
	tx, sex, okx := logosResolveReflectTypeExpr(b.X, p.locals)
	if !okx {
		return nil
	}
	ty, sey, oky := logosResolveReflectTypeExpr(b.Y, p.locals)
	if !oky {
		return nil
	}
	eq := types.Identical(logosFormalType(tx), logosFormalType(ty))
	if b.Op() == ir.ONE {
		eq = !eq
	}
	pos := b.Pos()
	var init ir.Nodes
	init.Append(b.Init()...)
	logosAppendSideEffect(&init, pos, sex, editChild)
	logosAppendSideEffect(&init, pos, sey, editChild)
	lit := logosTypedConst(pos, b.Type(), constant.MakeBool(eq))
	return ir.InitExpr(init, lit)
}

func (p *logosReflectOptPass) tryFoldStructFieldSel(sel *ir.SelectorExpr, editChild func(ir.Node) ir.Node) ir.Node {
	if sel == nil || sel.Sel == nil || sel.X == nil {
		return nil
	}
	f, se, innerInit, ok := logosResolveStructFieldExpr(sel.X, p.locals)
	if !ok {
		return nil
	}
	pos := sel.Pos()
	var val constant.Value
	switch sel.Sel.Name {
	case "Name":
		if f.Sym == nil {
			return nil
		}
		val = constant.MakeString(f.Sym.Name)
	case "PkgPath":
		if f.Sym == nil {
			return nil
		}
		pkgPath := ""
		if !types.IsExported(f.Sym.Name) && f.Sym.Pkg != nil {
			pkgPath = f.Sym.Pkg.Path
		}
		val = constant.MakeString(pkgPath)
	case "Tag":
		val = constant.MakeString(f.Note)
	case "Offset":
		val = constant.MakeUint64(uint64(f.Offset))
	case "Anonymous":
		val = constant.MakeBool(f.Embedded != 0)
	default:
		return nil
	}
	var init ir.Nodes
	init.Append(sel.Init()...)
	init.Append(innerInit...)
	logosAppendSideEffect(&init, pos, se, editChild)
	return ir.InitExpr(init, logosTypedConst(pos, sel.Type(), val))
}

func (p *logosReflectOptPass) tryFoldCall(call *ir.CallExpr, editChild func(ir.Node) ir.Node) ir.Node {
	pos := call.Pos()

	// Top-level reflect.DeepEqual(x, y) on identical value-comparable concrete types.
	if logosIsReflectPkgFunc(call, "DeepEqual") && len(call.Args) == 2 {
		if x, okx := logosUnboxConcreteIface(call.Args[0]); okx {
			if y, oky := logosUnboxConcreteIface(call.Args[1]); oky {
				if types.Identical(x.Type(), y.Type()) && logosDeepEqualIsValueEq(x.Type()) {
					var init ir.Nodes
					init.Append(call.Init()...)
					if editChild != nil {
						x = editChild(x)
						y = editChild(y)
					}
					cmp := typecheck.DefaultLit(typecheck.Expr(ir.NewBinaryExpr(pos, ir.OEQ, x, y)), call.Type())
					if !types.Identical(cmp.Type(), call.Type()) {
						cmp = typecheck.Conv(cmp, call.Type())
					}
					return ir.InitExpr(init, cmp)
				}
			}
		}
	}

	// StructTag.Get(constKey) on a static StructField.Tag or constant StructTag.
	if recv, mname, args, ok := logosReflectMethodCall(call, "StructTag"); ok && (mname == "Get" || mname == "Lookup") && len(args) == 1 {
		if key, ok := logosConstString(args[0]); ok {
			if tagStr, se, innerInit, ok := logosResolveStructTag(recv, p.locals); ok && mname == "Get" {
				var init ir.Nodes
				init.Append(call.Init()...)
				init.Append(innerInit...)
				logosAppendSideEffect(&init, pos, se, editChild)
				got := reflect.StructTag(tagStr).Get(key)
				return ir.InitExpr(init, logosTypedConst(pos, call.Type(), constant.MakeString(got)))
			}
		}
	}

	// StructField.IsExported() on a static StructField.
	if recv, mname, args, ok := logosReflectMethodCall(call, "StructField"); ok && mname == "IsExported" && len(args) == 0 {
		if f, se, innerInit, ok := logosResolveStructFieldExpr(recv, p.locals); ok && f.Sym != nil {
			var init ir.Nodes
			init.Append(call.Init()...)
			init.Append(innerInit...)
			logosAppendSideEffect(&init, pos, se, editChild)
			return ir.InitExpr(init, logosTypedConst(pos, call.Type(), constant.MakeBool(types.IsExported(f.Sym.Name))))
		}
	}

	// Methods on reflect.Type (ODOTINTER or devirtualized OMETHEXPR).
	if recv, mname, args, ok := logosReflectTypeMethodCall(call); ok {
		if t, se, ok := logosResolveReflectTypeExpr(recv, p.locals); ok {
			if val, extraSE, ok := p.evalReflectTypeQuery(t, mname, args); ok {
				var init ir.Nodes
				init.Append(call.Init()...)
				logosAppendSideEffect(&init, pos, se, editChild)
				logosAppendSideEffect(&init, pos, extraSE, editChild)
				return ir.InitExpr(init, logosTypedConst(pos, call.Type(), val))
			}
		}
	}

	// Narrow statically indexed reflect.Value.Method(constIdx) to
	// reflect.Value.MethodByName("ExactName") so walk's usemethod and
	// classifyCallReceiver emit R_USENAMEDMETHOD instead of AttrReflectMethod.
	if recv, mname, args, ok := logosReflectMethodCall(call, "Value"); ok && mname == "Method" && len(args) == 1 {
		if dot, isDot := call.Fun.(*ir.SelectorExpr); isDot && dot.Op() == ir.ODOTMETH && recv.Type() != nil && isReflectType(recv.Type(), "Value") {
			if targetMethod, ok := logosIndexedMethodName(call); ok && targetMethod != "" {
				var init ir.Nodes
				init.Append(call.Init()...)
				if editChild != nil {
					recv = editChild(recv)
				}
				sel := typecheck.Expr(ir.NewSelectorExpr(pos, ir.ODOT, recv, typecheck.Lookup("MethodByName")))
				nameLit := logosTypedConst(pos, types.Types[types.TSTRING], constant.MakeString(targetMethod))
				repl := typecheck.Call(pos, sel, []ir.Node{nameLit}, false)
				return ir.InitExpr(init, repl)
			}
		}
	}

	// Methods on reflect.Value (inline reflect.ValueOf(concrete) or tracked local).
	if recv, mname, args, ok := logosReflectMethodCall(call, "Value"); ok && len(args) == 0 {
		if repl := p.tryFoldReflectValueMethod(call, recv, mname, editChild); repl != nil {
			return repl
		}
	}

	return nil
}

func (p *logosReflectOptPass) evalReflectTypeQuery(t *types.Type, mname string, args []ir.Node) (constant.Value, ir.Node, bool) {
	t = logosFormalType(t)
	if t == nil || t.HasShape() {
		return nil, nil, false
	}
	if len(args) == 1 && mname == "Implements" {
		ut, se, ok := logosResolveReflectTypeExpr(args[0], p.locals)
		if !ok || ut == nil || ut.HasShape() || !ut.IsInterface() {
			return nil, nil, false
		}
		if t.Underlying() == nil || ut.Underlying() == nil {
			return nil, nil, false
		}
		return constant.MakeBool(typecheck.Implements(t, ut)), se, true
	}
	if len(args) != 0 {
		return nil, nil, false
	}
	switch mname {
	case "Kind":
		return constant.MakeUint64(uint64(reflectdata.ABIKindOfType(t))), nil, true
	case "Size":
		types.CalcSize(t)
		return constant.MakeUint64(uint64(t.Size())), nil, true
	case "Align", "FieldAlign":
		types.CalcSize(t)
		align := uint8(t.Alignment())
		if align == 0 {
			align = 1
		}
		return constant.MakeInt64(int64(align)), nil, true
	case "Bits":
		if !t.IsInteger() && !t.IsFloat() && !t.IsComplex() {
			return nil, nil, false
		}
		types.CalcSize(t)
		return constant.MakeInt64(t.Size() * 8), nil, true
	case "String":
		return constant.MakeString(t.NameString()), nil, true
	case "Name":
		if t.Sym() == nil || t.Sym().Name == "" {
			return constant.MakeString(""), nil, true
		}
		return constant.MakeString(logosReflectNameFromString(t.NameString())), nil, true
	case "PkgPath":
		if t.Sym() == nil || t.Sym().Name == "" || t.Sym().Pkg == nil || t.Sym().Pkg == types.BuiltinPkg {
			return constant.MakeString(""), nil, true
		}
		return constant.MakeString(t.Sym().Pkg.Path), nil, true
	case "Comparable":
		return constant.MakeBool(types.IsComparable(t)), nil, true
	case "NumField":
		if !t.IsStruct() {
			return nil, nil, false
		}
		return constant.MakeInt64(int64(t.NumFields())), nil, true
	case "NumIn":
		if t.Kind() != types.TFUNC {
			return nil, nil, false
		}
		return constant.MakeInt64(int64(t.NumParams())), nil, true
	case "NumOut":
		if t.Kind() != types.TFUNC {
			return nil, nil, false
		}
		return constant.MakeInt64(int64(t.NumResults())), nil, true
	case "IsVariadic":
		if t.Kind() != types.TFUNC {
			return nil, nil, false
		}
		return constant.MakeBool(t.IsVariadic()), nil, true
	case "Len":
		if !t.IsArray() {
			return nil, nil, false
		}
		return constant.MakeInt64(t.NumElem()), nil, true
	case "NumMethod":
		return constant.MakeInt64(int64(logosReflectNumMethod(t))), nil, true
	}
	return nil, nil, false
}

func (p *logosReflectOptPass) tryFoldReflectValueMethod(call *ir.CallExpr, recv ir.Node, mname string, editChild func(ir.Node) ir.Node) ir.Node {
	pos := call.Pos()
	var (
		t       *types.Type
		inner   ir.Node
		inlineV bool
	)
	if ct, inExpr, ok := logosResolveConcreteValueOf(recv); ok {
		t = logosFormalType(ct)
		inner = inExpr
		inlineV = true
	} else if nm, ok := logosPeelConvNop(recv).(*ir.Name); ok && p.locals[nm] != nil && p.locals[nm].isValue {
		t = logosFormalType(p.locals[nm].typ)
	}
	if t == nil || t.HasShape() {
		return nil
	}

	var init ir.Nodes
	init.Append(call.Init()...)
	if inlineV {
		if rcall, ok := logosPeelConvNop(recv).(*ir.CallExpr); ok {
			init.Append(rcall.Init()...)
		}
	}

	// Type-only metadata queries on concrete reflect.Value.
	var val constant.Value
	switch mname {
	case "Kind":
		val = constant.MakeUint64(uint64(reflectdata.ABIKindOfType(t)))
	case "IsValid":
		val = constant.MakeBool(true)
	case "CanAddr", "CanSet":
		val = constant.MakeBool(false)
	case "NumField":
		if t.IsStruct() {
			val = constant.MakeInt64(int64(t.NumFields()))
		}
	case "NumMethod":
		val = constant.MakeInt64(int64(len(logosConcreteExportedMethods(t))))
	case "Len":
		if t.IsArray() {
			val = constant.MakeInt64(t.NumElem())
		}
	case "Cap":
		if t.IsArray() {
			val = constant.MakeInt64(t.NumElem())
		}
	}
	if val != nil {
		if inlineV {
			logosAppendSideEffect(&init, pos, inner, editChild)
		}
		return ir.InitExpr(init, logosTypedConst(pos, call.Type(), val))
	}

	// Direct value extractions on inline reflect.ValueOf(x).<Method>().
	if !inlineV || inner == nil {
		return nil
	}
	if editChild != nil {
		inner = editChild(inner)
	}
	var out ir.Node
	switch mname {
	case "Len":
		switch t.Kind() {
		case types.TSLICE, types.TSTRING, types.TMAP, types.TCHAN:
			out = typecheck.Expr(ir.NewUnaryExpr(pos, ir.OLEN, inner))
		}
	case "Cap":
		switch t.Kind() {
		case types.TSLICE, types.TCHAN:
			out = typecheck.Expr(ir.NewUnaryExpr(pos, ir.OCAP, inner))
		}
	case "Bool":
		if t.IsBoolean() {
			out = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONVNOP, call.Type(), inner))
		}
	case "Int":
		if t.IsInteger() && t.IsSigned() {
			out = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONV, call.Type(), inner))
		}
	case "Uint":
		if t.IsInteger() && !t.IsSigned() {
			out = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONV, call.Type(), inner))
		}
	case "Float":
		if t.IsFloat() {
			out = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONV, call.Type(), inner))
		}
	case "String":
		if t.IsString() {
			out = typecheck.Expr(ir.NewConvExpr(pos, ir.OCONVNOP, call.Type(), inner))
		}
	case "IsNil":
		switch t.Kind() {
		case types.TPTR, types.TMAP, types.TSLICE, types.TCHAN, types.TFUNC:
			out = typecheck.DefaultLit(typecheck.Expr(ir.NewBinaryExpr(pos, ir.OEQ, inner, typecheck.NodNil())), call.Type())
		}
	case "IsZero":
		if logosIsZeroIsValueEq(t) {
			z := typecheck.Expr(ir.NewZero(pos, inner.Type()))
			out = typecheck.DefaultLit(typecheck.Expr(ir.NewBinaryExpr(pos, ir.OEQ, inner, z)), call.Type())
		}
	}
	if out == nil {
		return nil
	}
	if !types.Identical(out.Type(), call.Type()) {
		out = typecheck.Conv(out, call.Type())
	}
	return ir.InitExpr(init, out)
}

func logosResolveReflectTypeExpr(expr ir.Node, locals map[*ir.Name]*logosStaticReflectLocal) (*types.Type, ir.Node, bool) {
	return logosResolveReflectTypeDepth(expr, locals, 0)
}

func logosResolveReflectTypeDepth(expr ir.Node, locals map[*ir.Name]*logosStaticReflectLocal, depth int) (*types.Type, ir.Node, bool) {
	if expr == nil || depth > 8 {
		return nil, nil, false
	}
	expr = logosPeelConvNop(expr)
	switch e := expr.(type) {
	case *ir.Name:
		if info := locals[e]; info != nil && !info.isValue && info.typ != nil && !info.typ.HasShape() {
			return logosFormalType(info.typ), nil, true
		}
		if ir.IsAutoTmp(e) {
			if as, ok := e.Defn.(*ir.AssignStmt); ok && as.X == e && as.Y != nil {
				return logosResolveReflectTypeDepth(as.Y, locals, depth+1)
			}
		}
	case *ir.InlinedCallExpr:
		if t := logosTypeFromInlinedTypeFor(e); t != nil {
			return logosFormalType(t), nil, true
		}
	case *ir.SelectorExpr:
		if e.Op() == ir.ODOT && e.Sel.Name == "Type" {
			if f, se, _, ok := logosResolveStructFieldDepth(e.X, locals, depth+1); ok && f.Type != nil && !f.Type.HasShape() {
				return logosFormalType(f.Type), se, true
			}
		}
	case *ir.CallExpr:
		if t := logosTypeFromTypeForCall(e); t != nil {
			return logosFormalType(t), nil, true
		}
		if logosIsReflectPkgFunc(e, "TypeOf") && len(e.Args) == 1 {
			if inner, ok := logosUnboxConcreteIface(e.Args[0]); ok {
				return logosFormalType(inner.Type()), inner, true
			}
			return nil, nil, false
		}
		if (logosIsReflectPkgFunc(e, "PointerTo") || logosIsReflectPkgFunc(e, "PtrTo")) && len(e.Args) == 1 {
			if t, se, ok := logosResolveReflectTypeDepth(e.Args[0], locals, depth+1); ok {
				return types.NewPtr(t), se, true
			}
			return nil, nil, false
		}
		if recv, mname, args, ok := logosReflectMethodCall(e, "Value"); ok && mname == "Type" && len(args) == 0 {
			if t, inner, ok := logosResolveConcreteValueOf(recv); ok {
				return logosFormalType(t), inner, true
			}
			if nm, ok := logosPeelConvNop(recv).(*ir.Name); ok && locals[nm] != nil && locals[nm].isValue {
				return logosFormalType(locals[nm].typ), nil, true
			}
			return nil, nil, false
		}
		if recv, mname, args, ok := logosReflectTypeMethodCall(e); ok {
			t, se, ok := logosResolveReflectTypeDepth(recv, locals, depth+1)
			if !ok {
				return nil, nil, false
			}
			switch mname {
			case "Elem":
				if len(args) == 0 {
					switch t.Kind() {
					case types.TPTR, types.TARRAY, types.TSLICE, types.TCHAN, types.TMAP:
						return logosFormalType(t.Elem()), se, true
					}
				}
			case "Key":
				if len(args) == 0 && t.IsMap() {
					return logosFormalType(t.Key()), se, true
				}
			case "In":
				if len(args) == 1 && t.Kind() == types.TFUNC {
					if idx, ok := logosConstInt(args[0]); ok && 0 <= idx && idx < int64(t.NumParams()) {
						return logosFormalType(t.Param(int(idx)).Type), se, true
					}
				}
			case "Out":
				if len(args) == 1 && t.Kind() == types.TFUNC {
					if idx, ok := logosConstInt(args[0]); ok && 0 <= idx && idx < int64(t.NumResults()) {
						return logosFormalType(t.Result(int(idx)).Type), se, true
					}
				}
			}
		}
	}
	return nil, nil, false
}

func logosResolveStructFieldExpr(expr ir.Node, locals map[*ir.Name]*logosStaticReflectLocal) (*types.Field, ir.Node, ir.Nodes, bool) {
	return logosResolveStructFieldDepth(expr, locals, 0)
}

func logosResolveStructFieldDepth(expr ir.Node, locals map[*ir.Name]*logosStaticReflectLocal, depth int) (*types.Field, ir.Node, ir.Nodes, bool) {
	if expr == nil || depth > 8 {
		return nil, nil, nil, false
	}
	call, ok := logosPeelConvNop(expr).(*ir.CallExpr)
	if !ok {
		return nil, nil, nil, false
	}
	recv, mname, args, ok := logosReflectTypeMethodCall(call)
	if !ok || mname != "Field" || len(args) != 1 {
		return nil, nil, nil, false
	}
	idx, ok := logosConstInt(args[0])
	if !ok {
		return nil, nil, nil, false
	}
	t, se, ok := logosResolveReflectTypeDepth(recv, locals, depth+1)
	if !ok || !t.IsStruct() || idx < 0 || idx >= int64(t.NumFields()) {
		return nil, nil, nil, false
	}
	types.CalcSize(t)
	return t.Field(int(idx)), se, call.Init(), true
}

func logosResolveStructTag(expr ir.Node, locals map[*ir.Name]*logosStaticReflectLocal) (string, ir.Node, ir.Nodes, bool) {
	expr = logosPeelConvNop(expr)
	if s, ok := logosConstString(expr); ok {
		return s, nil, nil, true
	}
	if sel, ok := expr.(*ir.SelectorExpr); ok && sel.Op() == ir.ODOT && sel.Sel.Name == "Tag" {
		if f, se, innerInit, ok := logosResolveStructFieldExpr(sel.X, locals); ok {
			var allInit ir.Nodes
			allInit.Append(sel.Init()...)
			allInit.Append(innerInit...)
			return f.Note, se, allInit, true
		}
	}
	return "", nil, nil, false
}

func logosResolveConcreteValueOf(expr ir.Node) (*types.Type, ir.Node, bool) {
	return logosResolveConcreteValueDepth(expr, 0)
}

func logosResolveConcreteValueDepth(expr ir.Node, depth int) (*types.Type, ir.Node, bool) {
	if expr == nil || depth > 8 {
		return nil, nil, false
	}
	call, ok := logosPeelConvNop(expr).(*ir.CallExpr)
	if !ok {
		return nil, nil, false
	}
	if logosIsReflectPkgFunc(call, "ValueOf") && len(call.Args) == 1 {
		inner, ok := logosUnboxConcreteIface(call.Args[0])
		if !ok {
			return nil, nil, false
		}
		return logosFormalType(inner.Type()), inner, true
	}
	recv, mname, args, ok := logosReflectMethodCall(call, "Value")
	if !ok || len(args) != 1 {
		return nil, nil, false
	}
	switch mname {
	case "Field":
		idx, ok := logosConstInt(args[0])
		if !ok || idx < 0 {
			return nil, nil, false
		}
		rt, inner, ok := logosResolveConcreteValueDepth(recv, depth+1)
		if !ok || !rt.IsStruct() || idx >= int64(rt.NumFields()) {
			return nil, nil, false
		}
		f := rt.Field(int(idx))
		if f.Sym == nil || f.Sym.IsBlank() || !types.IsExported(f.Sym.Name) {
			return nil, nil, false
		}
		sel := typecheck.Expr(ir.NewSelectorExpr(call.Pos(), ir.ODOT, inner, f.Sym))
		if len(call.Init()) > 0 {
			var init ir.Nodes
			init.Append(call.Init()...)
			sel = ir.InitExpr(init, sel)
		}
		return logosFormalType(f.Type), sel, true
	case "FieldByName":
		name, ok := logosConstString(args[0])
		if !ok || name == "" || name == "_" || !types.IsExported(name) {
			return nil, nil, false
		}
		rt, inner, ok := logosResolveConcreteValueDepth(recv, depth+1)
		if !ok || !rt.IsStruct() {
			return nil, nil, false
		}
		for _, f := range rt.Fields() {
			if f.Sym != nil && f.Sym.Name == name {
				sel := typecheck.Expr(ir.NewSelectorExpr(call.Pos(), ir.ODOT, inner, f.Sym))
				if len(call.Init()) > 0 {
					var init ir.Nodes
					init.Append(call.Init()...)
					sel = ir.InitExpr(init, sel)
				}
				return logosFormalType(f.Type), sel, true
			}
		}
	}
	return nil, nil, false
}

func logosIsZeroIsValueEq(t *types.Type) bool {
	if t == nil || t.HasShape() || !types.IsComparable(t) {
		return false
	}
	switch t.Kind() {
	case types.TBOOL,
		types.TINT, types.TINT8, types.TINT16, types.TINT32, types.TINT64,
		types.TUINT, types.TUINT8, types.TUINT16, types.TUINT32, types.TUINT64, types.TUINTPTR,
		types.TSTRING,
		types.TPTR, types.TUNSAFEPTR, types.TCHAN:
		return true
	case types.TARRAY:
		if t.NumElem() == 0 {
			return true
		}
		return logosIsZeroIsValueEq(t.Elem())
	case types.TSTRUCT:
		for _, f := range t.Fields() {
			if !logosIsZeroIsValueEq(f.Type) {
				return false
			}
		}
		return true
	}
	return false
}

func logosUnboxConcreteIface(arg ir.Node) (ir.Node, bool) {
	arg = logosPeelConvNop(arg)
	conv, ok := arg.(*ir.ConvExpr)
	if !ok || conv.Op() != ir.OCONVIFACE || conv.X == nil {
		return nil, false
	}
	t := conv.X.Type()
	if t == nil || t.IsInterface() || t.HasShape() || t.IsUntyped() {
		return nil, false
	}
	return conv.X, true
}

func logosTypeFromTypeForCall(call *ir.CallExpr) *types.Type {
	if call == nil || call.Fun == nil {
		return nil
	}
	fn := ir.StaticCalleeName(call.Fun)
	if fn == nil || fn.Sym() == nil || fn.Sym().Pkg == nil || fn.Sym().Pkg.Path != "reflect" {
		return nil
	}
	name := fn.Sym().Name
	if name != "TypeFor" && !strings.HasPrefix(name, "TypeFor[") {
		return nil
	}
	if len(call.Args) != 1 {
		return nil
	}
	return logosTypeFromDictArg(call.Args[0])
}

func logosTypeFromInlinedTypeFor(inl *ir.InlinedCallExpr) *types.Type {
	if inl == nil || base.Ctxt == nil {
		return nil
	}
	pos := base.Ctxt.PosTable.Pos(inl.Pos())
	if pos.Base() == nil {
		return nil
	}
	// Look for &.dict.TypeFor[...] inside the inlined prologue assignments.
	var found *types.Type
	for _, st := range inl.Body {
		ir.Visit(st, func(n ir.Node) {
			if found != nil {
				return
			}
			if addr, ok := n.(*ir.AddrExpr); ok {
				if nm, ok := addr.X.(*ir.Name); ok && nm.Sym() != nil && strings.Contains(nm.Sym().Name, ".TypeFor[") {
					found = logosTypeFromDictName(nm)
				}
			}
		})
		if found != nil {
			return found
		}
	}
	return nil
}

func logosTypeFromDictArg(arg ir.Node) *types.Type {
	arg = logosPeelConvNop(arg)
	addr, ok := arg.(*ir.AddrExpr)
	if !ok {
		return nil
	}
	nm, ok := addr.X.(*ir.Name)
	if !ok {
		return nil
	}
	return logosTypeFromDictName(nm)
}

func logosTypeFromDictName(nm *ir.Name) *types.Type {
	if nm == nil || nm.Sym() == nil {
		return nil
	}
	lsym := nm.Linksym()
	if lsym == nil {
		return nil
	}
	for _, r := range lsym.R {
		if r.Sym == nil {
			continue
		}
		// reflect..dict.TypeFor[T] points to internal/abi..dict.TypeFor[T],
		// whose rtypes[0] points to TypeLinksym(*T).
		for _, r2 := range r.Sym.R {
			if r2.Sym == nil || r2.Sym.TypeInfo() == nil {
				continue
			}
			if pt, ok := r2.Sym.TypeInfo().Type.(*types.Type); ok && pt != nil && pt.IsPtr() && !pt.Elem().HasShape() {
				return pt.Elem()
			}
		}
		if r.Sym.TypeInfo() != nil {
			if t, ok := r.Sym.TypeInfo().Type.(*types.Type); ok && t != nil && !t.HasShape() {
				return t
			}
		}
	}
	return nil
}

func logosIsReflectPkgFunc(call *ir.CallExpr, want string) bool {
	if call == nil || call.Fun == nil {
		return false
	}
	fn := ir.StaticCalleeName(call.Fun)
	if fn == nil || fn.Sym() == nil || fn.Sym().Pkg == nil || fn.Sym().Pkg.Path != "reflect" {
		return false
	}
	return fn.Sym().Name == want
}

func logosReflectMethodCall(call *ir.CallExpr, recvTypeName string) (recv ir.Node, method string, args []ir.Node, ok bool) {
	if call == nil || call.Fun == nil {
		return nil, "", nil, false
	}
	dot, isDot := call.Fun.(*ir.SelectorExpr)
	if !isDot || dot.Sel == nil || dot.X == nil {
		return nil, "", nil, false
	}
	checkRecvType := func(rt *types.Type) bool {
		if rt == nil {
			return false
		}
		if rt.IsPtr() {
			rt = rt.Elem()
		}
		return isReflectType(rt, recvTypeName)
	}
	switch dot.Op() {
	case ir.ODOTMETH, ir.ODOTINTER:
		if checkRecvType(dot.X.Type()) {
			return dot.X, dot.Sel.Name, call.Args, true
		}
	case ir.OMETHEXPR:
		if len(call.Args) >= 1 && checkRecvType(dot.X.Type()) {
			return call.Args[0], dot.Sel.Name, call.Args[1:], true
		}
	}
	return nil, "", nil, false
}

func logosReflectTypeMethodCall(call *ir.CallExpr) (recv ir.Node, method string, args []ir.Node, ok bool) {
	if recv, method, args, ok := logosReflectMethodCall(call, "Type"); ok {
		return recv, method, args, true
	}
	if recv, method, args, ok := logosReflectMethodCall(call, "rtype"); ok {
		return recv, method, args, true
	}
	return nil, "", nil, false
}

func logosFormalType(t *types.Type) *types.Type {
	switch t {
	case types.AnyType, types.ByteType, types.RuneType:
		return types.Types[t.Kind()]
	}
	return t
}

func logosReflectNameFromString(s string) string {
	i := len(s) - 1
	sqBrackets := 0
	for i >= 0 && (s[i] != '.' || sqBrackets != 0) {
		switch s[i] {
		case ']':
			sqBrackets++
		case '[':
			sqBrackets--
		}
		i--
	}
	return s[i+1:]
}

func logosReflectNumMethod(t *types.Type) int {
	if t.IsInterface() {
		types.CalcSize(t)
		n := 0
		for _, f := range t.AllMethods() {
			if f.Type.Kind() == types.TFUNC && f.Sym != nil {
				n++
			}
		}
		return n
	}
	return len(logosConcreteExportedMethods(t))
}

func logosConcreteExportedMethods(t *types.Type) []*types.Field {
	if t == nil || t.IsInterface() || t.HasShape() {
		return nil
	}
	mt := types.ReceiverBaseType(t)
	if mt == nil {
		return nil
	}
	typecheck.CalcMethods(mt)
	var out []*types.Field
	for _, f := range mt.AllMethods() {
		if f.Sym == nil || !f.IsMethod() || f.Nointerface() || !types.IsMethodApplicable(t, f) {
			continue
		}
		if types.IsExported(f.Sym.Name) {
			out = append(out, f)
		}
	}
	return out
}

// logosDeepEqualIsValueEq reports whether reflect.DeepEqual(a, b) is
// semantically identical to Go's built-in a == b for all values of concrete
// type t (no pointers, unsafe.Pointer, slices, maps, funcs, or interfaces at
// any depth).
func logosDeepEqualIsValueEq(t *types.Type) bool {
	if t == nil || t.HasShape() || !types.IsComparable(t) {
		return false
	}
	switch t.Kind() {
	case types.TBOOL,
		types.TINT, types.TINT8, types.TINT16, types.TINT32, types.TINT64,
		types.TUINT, types.TUINT8, types.TUINT16, types.TUINT32, types.TUINT64, types.TUINTPTR,
		types.TFLOAT32, types.TFLOAT64,
		types.TCOMPLEX64, types.TCOMPLEX128,
		types.TSTRING,
		types.TCHAN:
		return true
	case types.TARRAY:
		if t.NumElem() == 0 {
			return true
		}
		return logosDeepEqualIsValueEq(t.Elem())
	case types.TSTRUCT:
		for _, f := range t.Fields() {
			if !logosDeepEqualIsValueEq(f.Type) {
				return false
			}
		}
		return true
	}
	return false
}

func logosPeelConvNop(n ir.Node) ir.Node {
	for n != nil && n.Op() == ir.OCONVNOP {
		n = n.(*ir.ConvExpr).X
	}
	return n
}

func logosConstString(n ir.Node) (string, bool) {
	n = logosPeelConvNop(n)
	if n != nil && ir.IsConst(n, constant.String) {
		return constant.StringVal(n.Val()), true
	}
	return "", false
}

func logosConstInt(n ir.Node) (int64, bool) {
	n = logosPeelConvNop(n)
	if n != nil && ir.IsSmallIntConst(n) {
		return ir.Int64Val(n), true
	}
	return 0, false
}

func logosTypedConst(pos src.XPos, typ *types.Type, val constant.Value) ir.Node {
	lit := ir.NewBasicLit(pos, typ, val)
	return typecheck.Expr(lit)
}

func logosIsPureNoPanic(n ir.Node) bool {
	if n == nil {
		return true
	}
	if len(n.Init()) > 0 {
		return false
	}
	switch n := n.(type) {
	case *ir.Name:
		return n.Class == ir.PAUTO || n.Class == ir.PPARAM || n.Class == ir.PPARAMOUT || n.Class == ir.PEXTERN || n.Class == ir.PFUNC
	case *ir.BasicLit, *ir.NilExpr:
		return true
	case *ir.ConvExpr:
		if n.Op() == ir.OCONVNOP || n.Op() == ir.OCONV {
			return logosIsPureNoPanic(n.X)
		}
	case *ir.AddrExpr:
		if nm, ok := n.X.(*ir.Name); ok {
			return logosIsPureNoPanic(nm)
		}
	case *ir.SelectorExpr:
		if n.Op() == ir.ODOT && n.X != nil && n.X.Type() != nil && !n.X.Type().IsPtr() && !n.X.Type().IsInterface() {
			return logosIsPureNoPanic(n.X)
		}
	case *ir.CompLitExpr:
		for _, el := range n.List {
			v := el
			if kv, ok := el.(*ir.StructKeyExpr); ok {
				v = kv.Value
			} else if kv, ok := el.(*ir.KeyExpr); ok {
				if !logosIsPureNoPanic(kv.Key) {
					return false
				}
				v = kv.Value
			}
			if !logosIsPureNoPanic(v) {
				return false
			}
		}
		return true
	}
	return false
}

func logosAppendSideEffect(init *ir.Nodes, pos src.XPos, se ir.Node, editChild func(ir.Node) ir.Node) {
	if se == nil || logosIsPureNoPanic(se) {
		return
	}
	if editChild != nil {
		se = editChild(se)
	}
	init.Append(typecheck.Stmt(ir.NewAssignStmt(pos, ir.BlankNode, se)))
}

// logosIndexedMethodName resolves reflect.Type.Method(constIdx) or
// reflect.Value.Method(constIdx) to the exact method name when the receiver
// type and constant method index are statically known, allowing usemethod and
// classifyCallReceiver to emit R_USENAMEDMETHOD instead of AttrReflectMethod.
func logosIndexedMethodName(call *ir.CallExpr) (string, bool) {
	if base.Debug.LogosReflectOpt == 0 || call == nil {
		return "", false
	}
	dot, ok := call.Fun.(*ir.SelectorExpr)
	if !ok || dot.Sel == nil || dot.Sel.Name != "Method" {
		return "", false
	}
	var recv, idxArg ir.Node
	switch dot.Op() {
	case ir.ODOTINTER, ir.ODOTMETH:
		if len(call.Args) != 1 {
			return "", false
		}
		recv, idxArg = dot.X, call.Args[0]
	case ir.OMETHEXPR:
		if len(call.Args) != 2 {
			return "", false
		}
		recv, idxArg = call.Args[0], call.Args[1]
	default:
		return "", false
	}
	idx, ok := logosConstInt(idxArg)
	if !ok || idx < 0 {
		return "", false
	}
	t := logosResolveMethodLookupReceiverType(recv, call)
	if t == nil || t.HasShape() {
		return "", false
	}
	if t.IsInterface() {
		types.CalcSize(t)
		var ims []*types.Field
		for _, f := range t.AllMethods() {
			if f.Type.Kind() == types.TFUNC && f.Sym != nil {
				ims = append(ims, f)
			}
		}
		if idx >= int64(len(ims)) {
			return "", false
		}
		return ims[idx].Sym.Name, true
	}
	ms := logosConcreteExportedMethods(t)
	if idx >= int64(len(ms)) {
		return "", false
	}
	return ms[idx].Sym.Name, true
}

func logosResolveMethodLookupReceiverType(recv, at ir.Node) *types.Type {
	if recv == nil {
		return nil
	}
	recv = logosPeelConvNop(recv)
	// Value receiver: reflect.ValueOf(concrete) or local assigned from it.
	if arg, _ := valueOfArgument(recv, at); arg != nil {
		if t := valueOfConcreteType(arg); t != nil && !t.IsInterface() && !t.HasShape() {
			return logosFormalType(t)
		}
	}
	if nm, ok := recv.(*ir.Name); ok && nm.Class == ir.PAUTO && !nm.Addrtaken() && !nm.IsClosureVar() {
		if rhs, assign := findAssignRHS(nm, at); rhs != nil {
			if arg, _ := valueOfArgument(rhs, assign); arg != nil {
				if t := valueOfConcreteType(arg); t != nil && !t.IsInterface() && !t.HasShape() {
					return logosFormalType(t)
				}
			}
			if t, _, ok := logosResolveReflectTypeExpr(rhs, nil); ok {
				return t
			}
		}
	}
	if t, _, ok := logosResolveReflectTypeExpr(recv, nil); ok {
		return t
	}
	// After inlining reflect.TypeOf(concrete), an OMAKEFACE or OCONVIFACE of
	// *reflect.rtype / *abi.Type may carry the original TypeFor/TypeOf source.
	if inlName, ok := recv.(*ir.Name); ok && inlName.InlFormal() {
		if rhs, _ := findAssignRHS(inlName, at); rhs != nil {
			if t, _, ok := logosResolveReflectTypeExpr(rhs, nil); ok {
				return t
			}
		}
	}
	return nil
}

func logosFixedIndexedMethodLookup(x ir.Node) bool {
	if base.Debug.LogosReflectOpt == 0 {
		return false
	}
	call, ok := x.(*ir.CallExpr)
	if !ok {
		return false
	}
	name, ok := logosIndexedMethodName(call)
	if !ok {
		return false
	}
	if isInvokingMethodName(name) {
		return len(call.Args) == 2 && unrelatedMethodsLookup(call, name)
	}
	return true
}

func logosMarkUnusedReflectSym(_ *obj.LSym) {}
