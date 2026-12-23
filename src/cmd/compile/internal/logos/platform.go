// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"go/token"
	"slices"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// This file lowers M3-S5 platform-pointer stores (SPEC T-202): every
// expression in info.LogosChecks held a platform pointer for a declared
// non-nil location, so it becomes _logos_rt.MustNonNil(expr, "<type>",
// &_logos_siteK), where "<type>" is the stored type's name as
// reflect.Type.String prints it, or "" when the type mentions a type
// parameter. The native tree gains a call node while the eject text
// gains an exact-span splice of the same call, preserving surrounding
// comments and formatting.

type platformJob struct {
	expr  syntax.Expr
	span  span
	set   func(syntax.Expr)
	store *syntax.AssignStmt
	pair  bool
}

// lowerPlatform wraps every recorded platform store of this file.
func (fl *fileLower) lowerPlatform() {
	checks := fl.pkg.info.LogosChecks
	if len(checks) == 0 {
		return
	}
	h := tryHoist{fl: fl}
	for e := range checks {
		if e.Pos().FileBase() == fl.file.Pos().FileBase() && h.hasSwitch(e) {
			fl.hoistTryInits()
			break
		}
	}
	captured := fl.capturePlatformBindings()
	var jobs []platformJob
	collect := func(e syntax.Expr, set func(syntax.Expr)) {
		if _, ok := checks[e]; !ok || captured[e] {
			return
		}
		sp, ok := fl.platformSpan(e)
		if !ok {
			return
		}
		jobs = append(jobs, platformJob{expr: e, span: sp, set: set})
	}
	collectList := func(list []syntax.Expr, set func(int, syntax.Expr)) {
		for i, e := range list {
			collect(e, func(n syntax.Expr) { set(i, n) })
		}
	}
	collectSingle := func(e syntax.Expr, set func(syntax.Expr)) {
		if l, ok := e.(*syntax.ListExpr); ok {
			collectList(l.ElemList, func(i int, n syntax.Expr) { l.ElemList[i] = n })
			return
		}
		collect(e, set)
	}
	syntax.Inspect(fl.file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.AssignStmt:
			collectSingle(n.Rhs, func(e syntax.Expr) { n.Rhs = e })
			if lhs := syntax.UnpackListExpr(n.Lhs); len(lhs) == 2 && len(jobs) != 0 && jobs[len(jobs)-1].expr == n.Rhs {
				jobs[len(jobs)-1].store = n
				jobs[len(jobs)-1].pair = true
			}
		case *syntax.VarDecl:
			collectSingle(n.Values, func(e syntax.Expr) { n.Values = e })
			if len(n.NameList) == 2 && len(jobs) != 0 && jobs[len(jobs)-1].expr == n.Values {
				jobs[len(jobs)-1].pair = true
			}
		case *syntax.TryExpr:
			call := syntax.Unparen(n.X)
			if _, ok := checks[call]; ok && !captured[call] {
				jobs = append(jobs, platformJob{expr: call, span: span{start: fl.exprStart(n.X), end: fl.off(n.Pos())}, set: func(e syntax.Expr) { n.X = e }, pair: true})
			}
		case *syntax.CallExpr:
			collectList(n.ArgList, func(i int, e syntax.Expr) { n.ArgList[i] = e })
		case *syntax.ReturnStmt:
			if n.Results != nil {
				collectSingle(n.Results, func(e syntax.Expr) { n.Results = e })
			}
		case *syntax.CompositeLit:
			for i, e := range n.ElemList {
				if kv, ok := e.(*syntax.KeyValueExpr); ok {
					collect(kv.Value, func(v syntax.Expr) { kv.Value = v })
					continue
				}
				collect(e, func(v syntax.Expr) { n.ElemList[i] = v })
			}
		case *syntax.SendStmt:
			collect(n.Value, func(e syntax.Expr) { n.Value = e })
		}
		return true
	})
	slices.SortStableFunc(jobs, func(a, b platformJob) int {
		if d := (a.span.end - a.span.start) - (b.span.end - b.span.start); d != 0 {
			return d
		}
		return a.span.start - b.span.start
	})
	for _, j := range jobs {
		pos := j.expr.Pos()
		site := fl.newSite(pos, pos.Line())
		tuple, isTuple := fl.pkg.info.TypeOf(j.expr).(*types2.Tuple)
		if !isTuple && j.pair {
			tuple, isTuple = fl.platformTryTuple(j.expr)
		}
		if isTuple {
			if _, call := syntax.Unparen(j.expr).(*syntax.CallExpr); call {
				fl.wrapPlatformCall(j, tuple, checks[j.expr], site)
			} else {
				fl.wrapPlatformComma(j, checks[j.expr], site)
			}
			continue
		}
		inner := fl.lazyText(j.span)
		name := staticTypeNameLit(fl.pkg.info.TypeOf(j.expr))
		wrapped := callOf(pos, rtSel(pos, "MustNonNil"), []syntax.Expr{
			j.expr,
			litOf(pos, name, syntax.StringLit),
			at(&syntax.Operation{Op: syntax.And, X: nameOf(pos, site)}, pos),
		})
		j.set(wrapped)
		fl.wrapSpan[wrapped] = j.span
		fl.addT(j.span.start, j.span.end, cat(
			gen(rtAlias+".MustNonNil("), inner, gen(", "+name+", &"+site+")")))
	}
}

func (fl *fileLower) platformTryTuple(e syntax.Expr) (*types2.Tuple, bool) {
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return nil, false
	}
	if _, ok := fl.pkg.info.TypeOf(e).(*types2.Tuple); ok {
		return nil, false
	}
	funTyp := fl.pkg.info.TypeOf(call.Fun)
	if funTyp == nil {
		return nil, false
	}
	sig, ok := funTyp.Underlying().(*types2.Signature)
	if !ok || sig.Results().Len() != 1 {
		return nil, false
	}
	errTyp := types2.Universe.Lookup("error").Type()
	result := sig.Results().At(0).Type()
	if types2.Identical(result, errTyp) {
		return nil, false
	}
	pos := e.Pos()
	return types2.NewTuple(
		types2.NewVar(pos, fl.pkg.tpkg, "", result),
		types2.NewVar(pos, fl.pkg.tpkg, "", errTyp),
	), true
}

func (fl *fileLower) wrapPlatformCall(j platformJob, tuple *types2.Tuple, check types2.LogosCheck, site string) {
	pos := j.expr.Pos()
	name := site + "_check"
	sig := at(&syntax.FuncType{}, pos)
	fn := at(&syntax.FuncDecl{Name: nameOf(pos, name), Type: sig}, pos)
	values := make([]syntax.Expr, tuple.Len())
	for i := range values {
		t := fmt.Sprintf("T%d", i)
		v := fmt.Sprintf("v%d", i)
		var bound syntax.Expr = at(&syntax.InterfaceType{}, pos)
		values[i] = nameOf(pos, v)
		if target := platformResult(check, i); target != nil {
			elem := fmt.Sprintf("E%d", i)
			fn.TParamList = append(fn.TParamList, at(&syntax.Field{Name: nameOf(pos, elem), Type: bound}, pos))
			ptr := at(&syntax.Operation{Op: syntax.Mul, X: nameOf(pos, elem)}, pos)
			bound = at(&syntax.Operation{Op: syntax.Tilde, X: ptr}, pos)
			values[i] = platformChecked(pos, values[i], target, site)
		}
		fn.TParamList = append(fn.TParamList, at(&syntax.Field{Name: nameOf(pos, t), Type: bound}, pos))
		sig.ParamList = append(sig.ParamList, at(&syntax.Field{Name: nameOf(pos, v), Type: nameOf(pos, t)}, pos))
		sig.ResultList = append(sig.ResultList, at(&syntax.Field{Type: nameOf(pos, t)}, pos))
	}
	fn.Body = blockOf(pos, []syntax.Stmt{returnOf(pos, values)})
	fl.addPlatformHelper(fn)
	out := callOf(pos, nameOf(pos, name), []syntax.Expr{j.expr})
	j.set(out)
	fl.wrapSpan[out] = j.span
	fl.carryType(out, j.expr)
	if tv, ok := fl.pkg.info.Types[out]; ok {
		tv.Type = tuple
		fl.pkg.info.Types[out] = tv
		if ntv := out.GetTypeInfo(); ntv.Type != nil {
			ntv.Type = tuple
			out.SetTypeInfo(ntv)
		}
	}
	var arg otext
	cgoPair := fl.cgoSource && tuple.Len() == 2 && fl.platformCgoCall(j.expr)
	if cgoPair {
		result := fl.sourceTypeString(tuple.At(0).Type(), fl.typeQualifier())
		errorType := site + "_error"
		fl.addGeneratedDecls(pos, "type "+errorType+" = error\n")
		params, ok := fl.platformCgoParamTexts(j.expr)
		if !ok {
			base.Fatalf("logos: cannot spell parameters of the C call at %s", pos.String())
		}
		if call, isCall := syntax.Unparen(j.expr).(*syntax.CallExpr); isCall {
			for _, argExpr := range call.ArgList {
				if plan, ok := fl.platformCgoAddrPlan(argExpr); ok {
					if plan.index != nil {
						fl.platformCgoTypeText(plan.basePassType, fl.typeQualifier(), site, pos)
						fl.platformCgoTypeText(plan.indexType, fl.typeQualifier(), site, pos)
					} else {
						fl.platformCgoTypeText(plan.ptrType, fl.typeQualifier(), site, pos)
					}
				}
			}
			arg = fl.platformCgoPairText(call, j.span, result, errorType, params, site)
		}
		fl.platformFills = append(fl.platformFills, func() {
			out.ArgList[0] = fl.platformCgoPair(out.ArgList[0], result, errorType, params, site)
		})
	}
	if arg.s == "" {
		arg = fl.lazyText(j.span)
	}
	fl.addT(j.span.start, j.span.end, cat(gen(name+"("), arg, gen(")")))
}

// platformCgoParamTexts spells the parameter types of a C call at the
// point where lowering emits its pair adapter. Forwarding the original
// arguments through adapter parameters keeps their evaluation in the
// enclosing function instead of inside that adapter.
func (fl *fileLower) platformCgoParamTexts(e syntax.Expr) ([]string, bool) {
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return nil, false
	}
	funTyp := fl.pkg.info.TypeOf(call.Fun)
	if funTyp == nil {
		return nil, false
	}
	sig, ok := funTyp.Underlying().(*types2.Signature)
	if !ok {
		return nil, false
	}
	params := sig.Params()
	if len(call.ArgList) == 1 {
		if tup, ok := fl.pkg.info.TypeOf(call.ArgList[0]).(*types2.Tuple); ok {
			if sig.Variadic() || tup.Len() != params.Len() {
				return nil, false
			}
			texts := make([]string, tup.Len())
			for i := range texts {
				texts[i] = fl.sourceTypeString(params.At(i).Type(), fl.typeQualifier())
			}
			return texts, true
		}
	}
	texts := make([]string, len(call.ArgList))
	last := params.Len() - 1
	for i := range call.ArgList {
		if last < 0 || i >= params.Len() && !sig.Variadic() {
			return nil, false
		}
		pi := i
		if pi > last {
			pi = last
		}
		typ := params.At(pi).Type()
		if sig.Variadic() && pi == last {
			if slice, ok := typ.(*types2.Slice); ok && (!call.HasDots || i != len(call.ArgList)-1) {
				typ = slice.Elem()
			}
		}
		texts[i] = fl.sourceTypeString(typ, fl.typeQualifier())
	}
	return texts, true
}

func (fl *fileLower) platformCgoIsConversion(fun syntax.Expr) bool {
	if fl.isTypeExpr(fun) {
		return true
	}
	switch x := syntax.Unparen(fun).(type) {
	case *syntax.SelectorExpr:
		_, ok := fl.pkg.info.Uses[x.Sel].(*types2.TypeName)
		return ok
	case *syntax.Name:
		_, ok := fl.pkg.info.Uses[x].(*types2.TypeName)
		return ok
	}
	return false
}

func (fl *fileLower) platformCgoAddrArg(e syntax.Expr) (*syntax.Operation, types2.Type, bool) {
	x := syntax.Unparen(e)
	for {
		call, ok := x.(*syntax.CallExpr)
		if !ok || len(call.ArgList) != 1 || call.HasDots || !fl.platformCgoIsConversion(call.Fun) {
			break
		}
		x = syntax.Unparen(call.ArgList[0])
	}
	op, ok := x.(*syntax.Operation)
	if !ok || op.Op != syntax.And || op.Y != nil {
		return nil, nil, false
	}
	ptr := fl.pkg.info.TypeOf(op)
	if ptr == nil {
		return nil, nil, false
	}
	return op, ptr, true
}

// platformCgoTypeText spells a type inside a generated cgo adapter.
// Predeclared types go through a package-scope alias so a local variable
// cannot shadow them in the closure signature.
func (fl *fileLower) platformCgoTypeText(typ types2.Type, qualify types2.Qualifier, site string, pos syntax.Pos) string {
	text := fl.sourceTypeString(typ, qualify)
	switch t := typ.(type) {
	case *types2.Slice:
		return "[]" + fl.platformCgoTypeText(t.Elem(), qualify, site, pos)
	case *types2.Array:
		return fmt.Sprintf("[%d]", t.Len()) + fl.platformCgoTypeText(t.Elem(), qualify, site, pos)
	case *types2.Pointer:
		return "*" + fl.platformCgoTypeText(t.Elem(), qualify, site, pos)
	case *types2.Basic:
	default:
		return text
	}
	if fl.platformTypeAliases == nil {
		fl.platformTypeAliases = make(map[types2.Type]string)
	}
	if alias := fl.platformTypeAliases[typ]; alias != "" {
		return alias
	}
	alias := fmt.Sprintf("%s_t%d", site, len(fl.platformTypeAliases))
	fl.platformTypeAliases[typ] = alias
	fl.addGeneratedDecls(pos, "type "+alias+" = "+text+"\n")
	return alias
}

func platformDefinedPointer(typ types2.Type) bool {
	switch typ.(type) {
	case *types2.Named, *types2.Alias:
		return true
	}
	return false
}

// platformCgoAddrPlan describes an address passed to C. Indexed addresses
// are split into backing and index operands so the adapter can rebuild the
// index expression where cgo can recognize its backing slice or array while
// the original operands still evaluate once in the caller.
type platformCgoAddrPlan struct {
	op            *syntax.Operation
	ptrType       types2.Type
	index         *syntax.IndexExpr
	basePassType  types2.Type
	indexType     types2.Type
	basePtr       bool
	explicitBase  syntax.Expr
	explicitDeref bool
	arrayValue    bool
	baseConvert   bool
	baseUnsafe    bool
}

func (fl *fileLower) platformCgoAddrPlan(e syntax.Expr) (platformCgoAddrPlan, bool) {
	op, ptrType, ok := fl.platformCgoAddrArg(e)
	if !ok {
		return platformCgoAddrPlan{}, false
	}
	plan := platformCgoAddrPlan{op: op, ptrType: ptrType}
	if fl.pkg.info.LogosAddrFresh[op] {
		return plan, true
	}
	index, ok := syntax.Unparen(op.X).(*syntax.IndexExpr)
	if !ok {
		return plan, true
	}
	baseType := fl.pkg.info.TypeOf(index.X)
	indexType := fl.pkg.info.TypeOf(index.Index)
	if baseType == nil || indexType == nil {
		return plan, true
	}
	indexType = types2.Default(indexType)
	if star, ok := syntax.Unparen(index.X).(*syntax.Operation); ok && star.Op == syntax.Mul && star.Y == nil {
		if ptrType := fl.pkg.info.TypeOf(star.X); ptrType != nil {
			if ptr, ok := types2.CoreType(ptrType).(*types2.Pointer); ok {
				switch elem := types2.CoreType(ptr.Elem()).(type) {
				case *types2.Slice:
					plan.index = index
					plan.basePassType = elem
					if !types2.Identical(baseType, elem) {
						plan.baseConvert = true
					}
					plan.indexType = indexType
					plan.explicitBase = star.X
					plan.explicitDeref = true
					return plan, true
				case *types2.Array:
					plan.index = index
					if _, ok := types2.Unalias(ptr.Elem()).(*types2.Named); ok {
						plan.basePassType = types2.NewPointer(elem)
						plan.baseConvert = true
						plan.baseUnsafe = platformDefinedPointer(ptrType)
					} else {
						plan.basePassType = ptrType
					}
					plan.indexType = indexType
					plan.basePtr = true
					plan.explicitBase = star.X
					return plan, true
				}
			}
		}
	}
	switch t := types2.CoreType(baseType).(type) {
	case *types2.Slice:
		plan.basePassType = t
		if !types2.Identical(baseType, t) {
			plan.baseConvert = true
		}
	case *types2.Array:
		if _, ok := types2.Unalias(baseType).(*types2.Named); ok {
			plan.basePassType = types2.NewPointer(t)
			plan.baseConvert = true
		} else {
			plan.basePassType = types2.NewPointer(baseType)
		}
		plan.basePtr = true
		plan.arrayValue = true
	case *types2.Pointer:
		elem, ok := types2.CoreType(t.Elem()).(*types2.Array)
		if !ok {
			return plan, true
		}
		if _, ok := types2.Unalias(t.Elem()).(*types2.Named); ok {
			plan.basePassType = types2.NewPointer(elem)
			plan.baseConvert = true
			plan.baseUnsafe = platformDefinedPointer(baseType)
		} else {
			plan.basePassType = baseType
		}
		plan.basePtr = true
	default:
		return plan, true
	}
	plan.index = index
	plan.indexType = indexType
	return plan, true
}

func platformCgoInnerIndexedAddr(e syntax.Expr, addr *syntax.Operation, pairName string, basePtr bool, pos syntax.Pos) syntax.Expr {
	switch x := e.(type) {
	case *syntax.ParenExpr:
		return at(&syntax.ParenExpr{X: platformCgoInnerIndexedAddr(x.X, addr, pairName, basePtr, pos)}, x.Pos())
	case *syntax.CallExpr:
		if len(x.ArgList) == 1 && !x.HasDots {
			return at(&syntax.CallExpr{Fun: x.Fun, ArgList: []syntax.Expr{platformCgoInnerIndexedAddr(x.ArgList[0], addr, pairName, basePtr, pos)}, HasDots: x.HasDots}, x.Pos())
		}
	case *syntax.Operation:
		if x == addr {
			var base syntax.Expr = at(&syntax.SelectorExpr{X: nameOf(pos, pairName), Sel: nameOf(pos, "base")}, pos)
			if basePtr {
				base = at(&syntax.ParenExpr{X: at(&syntax.Operation{Op: syntax.Mul, X: base}, pos)}, pos)
			}
			index := at(&syntax.IndexExpr{X: base, Index: at(&syntax.SelectorExpr{X: nameOf(pos, pairName), Sel: nameOf(pos, "index")}, pos)}, pos)
			return at(&syntax.Operation{Op: syntax.And, X: index}, pos)
		}
	}
	return at(&syntax.SelectorExpr{X: nameOf(pos, pairName), Sel: nameOf(pos, "base")}, pos)
}

func platformCgoInnerAddr(e syntax.Expr, addr *syntax.Operation, name string, pos syntax.Pos) syntax.Expr {
	switch x := e.(type) {
	case *syntax.ParenExpr:
		return at(&syntax.ParenExpr{X: platformCgoInnerAddr(x.X, addr, name, pos)}, x.Pos())
	case *syntax.CallExpr:
		if len(x.ArgList) == 1 && !x.HasDots {
			return at(&syntax.CallExpr{Fun: x.Fun, ArgList: []syntax.Expr{platformCgoInnerAddr(x.ArgList[0], addr, name, pos)}, HasDots: x.HasDots}, x.Pos())
		}
	case *syntax.Operation:
		if x == addr {
			return at(&syntax.Operation{Op: syntax.And, X: at(&syntax.Operation{Op: syntax.Mul, X: nameOf(pos, name)}, pos)}, pos)
		}
	}
	return nameOf(pos, name)
}

func (fl *fileLower) ensurePlatformUnsafeImport(pos syntax.Pos) {
	insertAt := 0
	for i, decl := range fl.file.DeclList {
		imp, ok := decl.(*syntax.ImportDecl)
		if !ok {
			break
		}
		if imp.LocalPkgName != nil && imp.LocalPkgName.Value == interpUnsafePkg {
			return
		}
		insertAt = i + 1
	}
	fl.file.DeclList = slices.Insert(fl.file.DeclList, insertAt, syntax.Decl(interpUnsafeImport(pos)))
}

func (fl *fileLower) platformCgoPair(call syntax.Expr, result, errorType string, params []string, site string) syntax.Expr {
	cinner, ok := syntax.Unparen(call).(*syntax.CallExpr)
	if !ok {
		return call
	}
	pos := call.Pos()
	actual := slices.Clone(params)
	tupleFed := len(cinner.ArgList) == 1 && len(actual) > 1
	if !tupleFed && len(actual) != len(cinner.ArgList) {
		return call
	}
	type pairArg struct {
		plan      platformCgoAddrPlan
		hasAddr   bool
		valueName string
		pairName  string
	}
	plans := make([]pairArg, len(cinner.ArgList))
	names := make([]string, len(actual))
	sig := at(&syntax.FuncType{}, pos)
	addParam := func(name, typ string) {
		sig.ParamList = append(sig.ParamList, at(&syntax.Field{Name: nameOf(pos, name), Type: mustTypeExprAt(typ, pos)}, pos))
	}
	if tupleFed {
		for i := range actual {
			names[i] = fmt.Sprintf("%s_a%d", site, i)
			addParam(names[i], actual[i])
		}
	} else {
		for i := range cinner.ArgList {
			plan, ok := fl.platformCgoAddrPlan(cinner.ArgList[i])
			if ok {
				plans[i].plan = plan
				plans[i].hasAddr = true
			}
			if ok && plan.index != nil {
				plans[i].pairName = fmt.Sprintf("%s_p%d", site, i)
				addParam(plans[i].pairName, fmt.Sprintf("%s_pair[%s,%s]", site, fl.platformCgoTypeText(plan.basePassType, fl.typeQualifier(), site, pos), fl.platformCgoTypeText(plan.indexType, fl.typeQualifier(), site, pos)))
				continue
			}
			typ := actual[i]
			if ok {
				typ = fl.platformCgoTypeText(plan.ptrType, fl.typeQualifier(), site, pos)
			}
			plans[i].valueName = fmt.Sprintf("%s_a%d", site, i)
			addParam(plans[i].valueName, typ)
		}
	}
	sig.ResultList = []*syntax.Field{
		at(&syntax.Field{Type: mustTypeExprAt(result, pos)}, pos),
		at(&syntax.Field{Type: nameOf(pos, errorType)}, pos),
	}
	var innerArgs []syntax.Expr
	if tupleFed {
		innerArgs = make([]syntax.Expr, len(actual))
		for i := range innerArgs {
			innerArgs[i] = nameOf(pos, names[i])
		}
	} else {
		innerArgs = make([]syntax.Expr, len(cinner.ArgList))
		for i := range innerArgs {
			if plans[i].hasAddr && plans[i].plan.index != nil {
				innerArgs[i] = platformCgoInnerIndexedAddr(cinner.ArgList[i], plans[i].plan.op, plans[i].pairName, plans[i].plan.basePtr, pos)
			} else if plans[i].hasAddr {
				innerArgs[i] = platformCgoInnerAddr(cinner.ArgList[i], plans[i].plan.op, plans[i].valueName, pos)
			} else {
				innerArgs[i] = nameOf(pos, plans[i].valueName)
			}
		}
	}
	inner := at(&syntax.CallExpr{Fun: cinner.Fun, ArgList: innerArgs, HasDots: cinner.HasDots}, pos)
	values := []syntax.Expr{nameOf(pos, "v0"), nameOf(pos, "v1")}
	body := blockOf(pos, []syntax.Stmt{
		defineOf(pos, []syntax.Expr{nameOf(pos, "v0"), nameOf(pos, "v1")}, []syntax.Expr{inner}),
		returnOf(pos, values),
	})
	lit := at(&syntax.FuncLit{Type: sig, Body: body}, pos)
	var outerArgs []syntax.Expr
	if tupleFed {
		outerArgs = cinner.ArgList
	} else {
		for i := range cinner.ArgList {
			if plans[i].hasAddr && plans[i].plan.index != nil {
				plan := plans[i].plan
				base := plan.index.X
				switch {
				case plan.explicitBase != nil:
					base = plan.explicitBase
					if plan.explicitDeref {
						base = at(&syntax.Operation{Op: syntax.Mul, X: base}, pos)
					}
				case plan.arrayValue:
					base = at(&syntax.Operation{Op: syntax.And, X: base}, pos)
				}
				if plan.baseConvert {
					if plan.baseUnsafe {
						fl.interpNeedUnsafe = true
						fl.ensurePlatformUnsafeImport(pos)
						base = at(&syntax.CallExpr{Fun: selOf(pos, nameOf(pos, interpUnsafePkg), "Pointer"), ArgList: []syntax.Expr{base}}, pos)
					}
					base = at(&syntax.CallExpr{Fun: mustTypeExprAt(fl.platformCgoTypeText(plan.basePassType, fl.typeQualifier(), site, pos), pos), ArgList: []syntax.Expr{base}}, pos)
				}
				fun := at(&syntax.IndexExpr{X: nameOf(pos, fmt.Sprintf("%s_capPair", site)), Index: at(&syntax.ListExpr{ElemList: []syntax.Expr{mustTypeExprAt(fl.platformCgoTypeText(plan.basePassType, fl.typeQualifier(), site, pos), pos), mustTypeExprAt(fl.platformCgoTypeText(plan.indexType, fl.typeQualifier(), site, pos), pos)}}, pos), LogosTypeArgs: true}, pos)
				outerArgs = append(outerArgs, callOf(pos, fun, []syntax.Expr{base, plan.index.Index}))
			} else if plans[i].hasAddr {
				outerArgs = append(outerArgs, callOf(pos, nameOf(pos, fmt.Sprintf("%s_cap%d", site, i)), []syntax.Expr{plans[i].plan.op}))
			} else {
				outerArgs = append(outerArgs, cinner.ArgList[i])
			}
		}
	}
	return callOf(pos, lit, outerArgs)
}

func (fl *fileLower) platformCgoPairText(call *syntax.CallExpr, whole span, result, errorType string, params []string, site string) otext {
	pos := call.Pos()
	h := tryHoist{fl: fl}
	innerArea := h.peel(whole)
	lparen, rparen := h.lastOpen(innerArea, token.LPAREN, token.RPAREN)
	var argSpans []span
	if len(call.ArgList) > 0 {
		argSpans = h.argSpans(call, fl.tokenSpan(lparen+1, rparen))
	}
	if len(argSpans) != len(call.ArgList) {
		base.Fatalf("logos: cannot span arguments of the C call at %s", call.Pos().String())
	}
	actual := slices.Clone(params)
	tupleFed := len(call.ArgList) == 1 && len(actual) > 1
	if !tupleFed && len(actual) != len(call.ArgList) {
		base.Fatalf("logos: cannot spell parameters of the C call at %s", call.Pos().String())
	}
	type textArg struct {
		plan       platformCgoAddrPlan
		hasAddr    bool
		opStart    int
		opEnd      int
		valueName  string
		pairName   string
		outerBase  otext
		outerIndex otext
	}
	args := make([]textArg, len(call.ArgList))
	pairHelperAdded := false
	var paramParts []otext
	names := make([]string, len(actual))
	addParam := func(name, typ string) {
		if len(paramParts) != 0 {
			paramParts = append(paramParts, gen(", "))
		}
		paramParts = append(paramParts, gen(name+" "+typ))
	}
	if tupleFed {
		for i := range actual {
			names[i] = fmt.Sprintf("%s_a%d", site, i)
			addParam(names[i], actual[i])
		}
	} else {
		for i := range call.ArgList {
			plan, ok := fl.platformCgoAddrPlan(call.ArgList[i])
			if !ok {
				args[i].valueName = fmt.Sprintf("%s_a%d", site, i)
				addParam(args[i].valueName, actual[i])
				continue
			}
			start := fl.off(plan.op.Pos())
			end := fl.unaryOperandEnd(start)
			if start < argSpans[i].start || end > argSpans[i].end {
				args[i].valueName = fmt.Sprintf("%s_a%d", site, i)
				addParam(args[i].valueName, actual[i])
				continue
			}
			args[i].plan = plan
			args[i].hasAddr = true
			args[i].opStart = start
			args[i].opEnd = end
			if plan.index != nil {
				args[i].pairName = fmt.Sprintf("%s_p%d", site, i)
				addParam(args[i].pairName, fmt.Sprintf("%s_pair[%s,%s]", site, fl.platformCgoTypeText(plan.basePassType, fl.typeQualifier(), site, pos), fl.platformCgoTypeText(plan.indexType, fl.typeQualifier(), site, pos)))
				if !pairHelperAdded {
					pairHelperAdded = true
					fl.addGeneratedDecls(pos, "type "+site+"_pair[B,I interface{}] struct { base B; index I }\nfunc "+site+"_capPair[B,I interface{}](base B, index I) "+site+"_pair[B,I] { return "+site+"_pair[B,I]{base: base, index: index} }\n")
				}
				baseStart := fl.exprStart(plan.index.X)
				baseEnd := fl.off(plan.index.Pos())
				baseText := fl.lazyText(span{start: baseStart, end: baseEnd}).trim()
				if plan.explicitBase != nil {
					start := fl.exprStart(plan.explicitBase)
					baseText = fl.lazyText(span{start: start, end: fl.unaryOperandEnd(start)}).trim()
					if plan.explicitDeref {
						baseText = cat(gen("*("), baseText, gen(")"))
					}
				} else if plan.arrayValue {
					baseText = cat(gen("&("), baseText, gen(")"))
				}
				if plan.baseConvert {
					if plan.baseUnsafe {
						fl.interpNeedUnsafe = true
						if fl.ejectSites == nil {
							fl.ejectSites = make(map[syntax.Node]bool)
						}
						baseText = cat(gen("("+interpUnsafePkg+".Pointer)("), baseText, gen(")"))
					}
					baseText = cat(gen("("+fl.platformCgoTypeText(plan.basePassType, fl.typeQualifier(), site, pos)+")("), baseText, gen(")"))
				}
				args[i].outerBase = baseText
				indexStart := fl.exprStart(plan.index.Index)
				indexEnd := fl.findRbrack(fl.off(plan.index.Pos()) + 1)
				args[i].outerIndex = fl.lazyText(span{start: indexStart, end: indexEnd}).trim()
				continue
			}
			args[i].valueName = fmt.Sprintf("%s_a%d", site, i)
			addParam(args[i].valueName, fl.platformCgoTypeText(plan.ptrType, fl.typeQualifier(), site, pos))
		}
	}
	callee := fl.lazyText(fl.tokenSpan(innerArea.start, lparen)).trim()
	parts := []otext{gen("func(")}
	parts = append(parts, paramParts...)
	parts = append(parts, gen(") ("+result+", "+errorType+") { v0, v1 := "), callee, gen("("))
	if tupleFed {
		for i := range names {
			if i > 0 {
				parts = append(parts, gen(", "))
			}
			parts = append(parts, gen(names[i]))
		}
	} else {
		for i := range call.ArgList {
			if i > 0 {
				parts = append(parts, gen(", "))
			}
			if args[i].hasAddr && args[i].plan.index != nil {
				prefix := fl.lazyText(span{start: argSpans[i].start, end: args[i].opStart}).trim()
				suffix := fl.lazyText(span{start: args[i].opEnd, end: argSpans[i].end}).trim()
				var indexed otext
				if args[i].plan.basePtr {
					indexed = gen("&(*" + args[i].pairName + ".base)[" + args[i].pairName + ".index]")
				} else {
					indexed = gen("&" + args[i].pairName + ".base[" + args[i].pairName + ".index]")
				}
				parts = append(parts, cat(prefix, indexed, suffix))
			} else if args[i].hasAddr {
				prefix := fl.lazyText(span{start: argSpans[i].start, end: args[i].opStart}).trim()
				suffix := fl.lazyText(span{start: args[i].opEnd, end: argSpans[i].end}).trim()
				parts = append(parts, cat(prefix, gen("&(*"+args[i].valueName+")"), suffix))
			} else {
				parts = append(parts, gen(args[i].valueName))
			}
		}
	}
	if call.HasDots && len(paramParts) != 0 {
		parts = append(parts, gen("..."))
	}
	parts = append(parts, gen("); return v0, v1 }("))
	var outer []otext
	if tupleFed {
		for _, part := range argSpans {
			outer = append(outer, fl.lazyText(part).trim())
		}
	} else {
		for i, part := range argSpans {
			if args[i].hasAddr && args[i].plan.index != nil {
				outer = append(outer, cat(gen(site+"_capPair["+fl.platformCgoTypeText(args[i].plan.basePassType, fl.typeQualifier(), site, pos)+","+fl.platformCgoTypeText(args[i].plan.indexType, fl.typeQualifier(), site, pos)+"]("), args[i].outerBase, gen(", "), args[i].outerIndex, gen(")")))
			} else if args[i].hasAddr {
				captureName := fmt.Sprintf("%s_cap%d", site, i)
				fl.addGeneratedDecls(call.Pos(), "func "+captureName+"[A interface{}](_a A) A { return _a }\n")
				outerExpr := fl.lazyText(span{start: args[i].opStart, end: args[i].opEnd}).trim()
				outer = append(outer, cat(gen(captureName+"("), outerExpr, gen(")")))
			} else {
				outer = append(outer, fl.lazyText(part).trim())
			}
		}
	}
	for i, arg := range outer {
		if i > 0 {
			parts = append(parts, gen(", "))
		}
		parts = append(parts, arg)
	}
	parts = append(parts, gen(")"))
	return cat(parts...)
}

func (fl *fileLower) platformCgoCall(e syntax.Expr) bool {
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return false
	}
	sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*syntax.Name)
	if !ok || x.Value != "C" {
		return false
	}
	_, ok = fl.pkg.info.Uses[x].(*types2.PkgName)
	return ok
}

func (fl *fileLower) addPlatformHelper(fn *syntax.FuncDecl) {
	fl.constDecls = append(fl.constDecls, fn)
	var buf strings.Builder
	buf.WriteByte('\n')
	_, _ = syntax.Fprint(&buf, fn, 0)
	buf.WriteByte('\n')
	fl.constText += buf.String()
}

func platformChecked(pos syntax.Pos, value syntax.Expr, target types2.Type, site string) syntax.Expr {
	return callOf(pos, rtSel(pos, "MustNonNil"), []syntax.Expr{
		value, litOf(pos, staticTypeNameLit(target), syntax.StringLit), addrOf(pos, nameOf(pos, site)),
	})
}

func platformOK(pos syntax.Pos, value syntax.Expr) syntax.Expr {
	one := litOf(pos, "1", syntax.IntLit)
	truth := at(&syntax.Operation{Op: syntax.Eql, X: one, Y: litOf(pos, "1", syntax.IntLit)}, pos)
	return at(&syntax.Operation{Op: syntax.Eql, X: value, Y: at(&syntax.ParenExpr{X: truth}, pos)}, pos)
}

func (fl *fileLower) capturePlatformBindings() map[syntax.Expr]bool {
	checks := fl.pkg.info.LogosChecks
	captured := make(map[syntax.Expr]bool)
	syntax.Inspect(fl.file, func(n syntax.Node) bool {
		clause, ok := n.(*syntax.CommClause)
		if !ok {
			return true
		}
		s, ok := clause.Comm.(*syntax.AssignStmt)
		if !ok {
			return true
		}
		if check, ok := checks[s.Rhs]; ok {
			captured[s.Rhs] = true
			clause.Body = slices.Insert(clause.Body, 0, syntax.Stmt(fl.capturePlatformBinding(s, clause, check)))
		}
		return true
	})
	return captured
}

func (fl *fileLower) capturePlatformBinding(s *syntax.AssignStmt, clause *syntax.CommClause, check types2.LogosCheck) *syntax.AssignStmt {
	pos := s.Rhs.Pos()
	site := fl.newSite(pos, pos.Line())
	lhs := syntax.UnpackListExpr(s.Lhs)
	names := make([]string, len(lhs))
	temps := make([]syntax.Expr, len(lhs))
	values := make([]syntax.Expr, len(lhs))
	for i := range lhs {
		names[i] = fmt.Sprintf("%s_value%d", site, i)
		temps[i] = nameOf(pos, names[i])
		values[i] = nameOf(pos, names[i])
	}
	values[0] = platformChecked(pos, values[0], platformResult(check, 0), site)
	if len(values) == 2 {
		values[1] = platformOK(pos, values[1])
	}
	start := fl.off(syntax.StartPos(s))
	op := fl.off(s.Pos())
	lhsText := fl.lazyText(span{start: start, end: op})
	store := at(&syntax.AssignStmt{Lhs: s.Lhs, Op: s.Op, Rhs: listOf(pos, values)}, pos)
	opText := "= "
	width := 1
	if s.Op == syntax.Def {
		opText = ":= "
		width = 2
	}
	s.Lhs, s.Op = listOf(pos, temps), syntax.Def
	fl.add(start, op+width, strings.Join(names, ", ")+" :=")
	body := fl.off(clause.Colon) + 1
	fl.addT(body, body, cat(gen(" "), lhsText, gen(opText+renderExpr(store.Rhs)+"; ")))
	return store
}

type commaShape struct {
	value    string
	tparams  []*syntax.Field
	params   []*syntax.Field
	op       syntax.Expr
	operand  syntax.Expr
	key      syntax.Expr
	asserted syntax.Expr
}

type commaOK struct {
	truth, falsity syntax.Expr
	typeArg        syntax.Expr
	typeText       string
	witness        *syntax.Operation
}

type platformSyntax struct{ pos syntax.Pos }

func (b platformSyntax) name(s string) syntax.Expr { return nameOf(b.pos, s) }

func (b platformSyntax) field(name string, typ syntax.Expr) *syntax.Field {
	f := at(&syntax.Field{Type: typ}, b.pos)
	if name != "" {
		f.Name = nameOf(b.pos, name)
	}
	return f
}

func (b platformSyntax) anyType() syntax.Expr { return at(&syntax.InterfaceType{}, b.pos) }

func (b platformSyntax) tilde(x syntax.Expr) syntax.Expr {
	return at(&syntax.Operation{Op: syntax.Tilde, X: x}, b.pos)
}

func (b platformSyntax) pointer() syntax.Expr {
	return b.tilde(at(&syntax.Operation{Op: syntax.Mul, X: b.name("E")}, b.pos))
}

func platformCommaShape(e syntax.Expr, b platformSyntax) commaShape {
	switch e := e.(type) {
	case *syntax.AssertExpr:
		return commaShape{
			value:    "T",
			tparams:  []*syntax.Field{b.field("T", b.pointer()), b.field("O", b.anyType()), b.field("E", b.anyType())},
			params:   []*syntax.Field{b.field("x", b.anyType())},
			op:       at(&syntax.AssertExpr{X: b.name("x"), Type: b.name("T")}, b.pos),
			operand:  e.X,
			asserted: e.Type,
		}
	case *syntax.Operation:
		if e.Op != syntax.Recv || e.Y != nil {
			base.Fatalf("%s: logos: unexpected comma-ok operation %v", b.pos.String(), e.Op)
		}
		return commaShape{
			value:   "V",
			tparams: []*syntax.Field{b.field("O", b.anyType()), b.field("V", b.pointer()), b.field("E", b.anyType())},
			params:  []*syntax.Field{b.field("c", at(&syntax.ChanType{Dir: syntax.RecvOnly, Elem: b.name("V")}, b.pos))},
			op:      at(&syntax.Operation{Op: syntax.Recv, X: b.name("c")}, b.pos),
			operand: e.X,
		}
	case *syntax.IndexExpr:
		// Infer K from the map through rt.Lookup before passing a key
		// that may be assignable to K without being identical to it.
		option := at(&syntax.IndexExpr{X: rtSel(b.pos, "Option"), Index: b.name("V")}, b.pos)
		lookup := at(&syntax.FuncType{
			ParamList:  []*syntax.Field{b.field("", b.name("M")), b.field("", b.name("K"))},
			ResultList: []*syntax.Field{b.field("", option)},
		}, b.pos)
		return commaShape{
			value:   "V",
			tparams: []*syntax.Field{b.field("O", b.anyType()), b.field("M", b.anyType()), b.field("K", b.anyType()), b.field("V", b.pointer()), b.field("E", b.anyType())},
			params:  []*syntax.Field{b.field("m", b.name("M")), b.field("lookup", lookup)},
			op:      callOf(b.pos, b.name("lookup"), []syntax.Expr{b.name("m"), b.name("k")}),
			operand: e.X,
			key:     e.Index,
		}
	}
	base.Fatalf("%s: logos: unexpected comma-ok operand %T", b.pos.String(), e)
	return commaShape{}
}

func (fl *fileLower) platformCommaHelper(shape commaShape, check types2.LogosCheck, site string, b platformSyntax) string {
	name := site + "_check"
	pos := b.pos
	sig := at(&syntax.FuncType{ParamList: append(shape.params, b.field("t", b.name("O")), b.field("f", b.name("O")))}, pos)
	fn := at(&syntax.FuncDecl{Name: nameOf(pos, name), TParamList: shape.tparams, Type: sig}, pos)
	results := func() []*syntax.Field {
		return []*syntax.Field{b.field("", b.name(shape.value)), b.field("", b.name("O"))}
	}
	body := make([]syntax.Stmt, 0, 5)
	values := []syntax.Expr{shape.op}
	if shape.key != nil {
		body = append(body, defineOf(pos, []syntax.Expr{b.name("entry")}, []syntax.Expr{shape.op}))
		values = []syntax.Expr{
			at(&syntax.SelectorExpr{X: b.name("entry"), Sel: nameOf(pos, "Value")}, pos),
			at(&syntax.SelectorExpr{X: b.name("entry"), Sel: nameOf(pos, "Present")}, pos),
		}
	}
	body = append(body,
		defineOf(pos, []syntax.Expr{b.name("v"), b.name("ok")}, values),
		at(&syntax.AssignStmt{Lhs: b.name("v"), Rhs: platformChecked(pos, b.name("v"), platformResult(check, 0), site)}, pos),
		ifOf(pos, nil, b.name("ok"), []syntax.Stmt{returnOf(pos, []syntax.Expr{b.name("v"), b.name("t")})}),
		returnOf(pos, []syntax.Expr{b.name("v"), b.name("f")}),
	)
	sig.ResultList = results()
	if shape.key != nil {
		lookup := func() *syntax.FuncType {
			return at(&syntax.FuncType{ParamList: []*syntax.Field{b.field("k", b.name("K"))}, ResultList: results()}, pos)
		}
		sig.ResultList = []*syntax.Field{b.field("", lookup())}
		body = []syntax.Stmt{returnOf(pos, []syntax.Expr{at(&syntax.FuncLit{Type: lookup(), Body: blockOf(pos, body)}, pos)})}
	}
	fn.Body = blockOf(pos, body)
	fl.addPlatformHelper(fn)
	return name
}

// wrapPlatformComma keeps comma-ok operands at their original site and
// passes them to a generic helper that returns both checked results, so
// scope, evaluation order, recover and error propagation are unchanged.
func (fl *fileLower) wrapPlatformComma(j platformJob, check types2.LogosCheck, site string) {
	b := platformSyntax{pos: j.expr.Pos()}
	var dest syntax.Expr
	if j.store != nil {
		dest = syntax.UnpackListExpr(j.store.Lhs)[1]
	}
	ok, spelled := fl.platformCommaOK(dest, b.pos)
	if !spelled {
		base.Errorf("%s: logos: cannot name comma-ok result type %s for non-nil store", b.pos.String(), fl.pkg.info.TypeOf(dest))
		return
	}
	comma := syntax.Unparen(j.expr)
	shape := platformCommaShape(comma, b)
	name := fl.platformCommaHelper(shape, check, site, b)
	var typeArgs []syntax.Expr
	var typeTexts []string
	if shape.asserted != nil {
		typeArgs = append(typeArgs, shape.asserted)
		typeTexts = append(typeTexts, fl.copyRegion(fl.exprSpan(shape.asserted)))
	}
	if ok.typeArg != nil {
		typeArgs = append(typeArgs, ok.typeArg)
		typeTexts = append(typeTexts, ok.typeText)
	}
	fun := b.name(name)
	head := name
	if len(typeArgs) != 0 {
		fun = at(&syntax.IndexExpr{X: fun, Index: listOf(b.pos, typeArgs)}, b.pos)
		head += "[" + strings.Join(typeTexts, ", ") + "]"
	}
	args := []syntax.Expr{shape.operand}
	text := []otext{gen(head + "("), fl.lazyText(fl.platformOperandSpan(comma, shape.operand))}
	if shape.key != nil {
		args = append(args, rtSel(b.pos, "Lookup"))
		text = append(text, gen(", "+rtAlias+".Lookup"))
	}
	truth := renderExpr(ok.truth)
	if ok.witness != nil {
		truth = renderExpr(ok.witness.X) + " || " + fl.platformWitness(j.store, ok.witness)
	}
	text = append(text, gen(", "+truth+", "+renderExpr(ok.falsity)+")"))
	out := callOf(b.pos, fun, append(args, ok.truth, ok.falsity))
	if shape.key != nil {
		text = append(text, gen("("), fl.lazyText(fl.exprSpan(shape.key)), gen(")"))
		out = callOf(b.pos, out, []syntax.Expr{shape.key})
	}
	j.set(out)
	fl.wrapSpan[out] = j.span
	fl.carryType(out, j.expr)
	fl.addT(j.span.start, j.span.end, cat(text...))
}

// platformOperandSpan is the operand's own span: the generic end scanner
// runs on through the index or assertion the operand heads, which would
// splice the whole comma-ok expression in as the map or interface operand.
func (fl *fileLower) platformOperandSpan(comma, operand syntax.Expr) span {
	if _, recv := comma.(*syntax.Operation); recv {
		return fl.exprSpan(operand)
	}
	if ws, ok := fl.wrapSpan[operand]; ok {
		return ws
	}
	start := fl.exprStart(operand)
	return span{start: start, end: lastTokenEnd(fl.src, start, fl.off(comma.Pos()))}
}

// platformCommaOK types the ok result as its destination without spelling
// a shadowable type unless no destination variable can witness it.
func (fl *fileLower) platformCommaOK(dest syntax.Expr, pos syntax.Pos) (commaOK, bool) {
	untyped := func(op syntax.Operator) syntax.Expr {
		return at(&syntax.Operation{Op: op, X: litOf(pos, "1", syntax.IntLit), Y: litOf(pos, "1", syntax.IntLit)}, pos)
	}
	plain := commaOK{truth: untyped(syntax.Eql), falsity: untyped(syntax.Neq)}
	if dest == nil {
		return plain, true
	}
	info := fl.pkg.info
	name, isName := syntax.Unparen(dest).(*syntax.Name)
	if isName && (name.Value == "_" || info.Defs[name] != nil) {
		return plain, true
	}
	t := info.TypeOf(dest)
	_, param := types2.Unalias(t).(*types2.TypeParam)
	if types2.Identical(t, types2.Typ[types2.Bool]) || !param && types2.IsInterface(t) {
		return plain, true
	}
	if isName {
		// The unreachable operand supplies the type without reading the
		// destination before a receive has synchronized with its sender.
		plain.truth = at(&syntax.Operation{Op: syntax.OrOr, X: plain.truth, Y: nameOf(pos, name.Value)}, pos)
		plain.falsity = at(&syntax.Operation{Op: syntax.AndAnd, X: plain.falsity, Y: nameOf(pos, name.Value)}, pos)
		return plain, true
	}
	typeArg, typeText, ok := fl.unionCaseType(t, pos)
	if ok {
		plain.typeArg, plain.typeText = typeArg, typeText
		return plain, true
	}
	witness := at(&syntax.Operation{Op: syntax.OrOr, X: plain.truth, Y: untyped(syntax.Eql)}, pos)
	plain.truth, plain.witness = witness, witness
	return plain, true
}

func (fl *fileLower) platformWitness(store *syntax.AssignStmt, truth *syntax.Operation) string {
	start := fl.exprStart(syntax.UnpackListExpr(store.Lhs)[1])
	r := span{start: start, end: lastTokenEnd(fl.src, start, fl.off(store.Pos()))}
	mark := fl.copyRegion(r)
	fl.add(r.start, r.end, mark)
	fl.platformFills = append(fl.platformFills, func() {
		truth.Y = platformOKDest(syntax.UnpackListExpr(store.Lhs)[1], truth.Pos())
	})
	return mark
}

func platformOKDest(dest syntax.Expr, pos syntax.Pos) syntax.Expr {
	switch dest := syntax.Unparen(dest).(type) {
	case *syntax.Name:
		return nameOf(pos, dest.Value)
	case *syntax.IndexExpr:
		return at(&syntax.IndexExpr{X: dest.X, Index: dest.Index}, pos)
	case *syntax.SelectorExpr:
		return at(&syntax.SelectorExpr{X: dest.X, Sel: nameOf(pos, dest.Sel.Value)}, pos)
	case *syntax.Operation:
		if dest.Op == syntax.Mul && dest.Y == nil {
			return at(&syntax.Operation{Op: syntax.Mul, X: dest.X}, pos)
		}
	}
	return dest
}

func (w ctWalker) ctPlatformOperand(original, lowered syntax.Expr) syntax.Expr {
	fl := w.fl
	check, checked := fl.pkg.info.LogosChecks[original]
	if !checked {
		return lowered
	}
	if tuple, ok := fl.pkg.info.TypeOf(original).(*types2.Tuple); ok {
		return w.ctPlatformTuple(original.Pos(), lowered, tuple, check)
	}
	pos := original.Pos()
	return callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "MustNonNil"), []syntax.Expr{
		lowered,
		litOf(pos, staticTypeNameLit(fl.pkg.info.TypeOf(original)), syntax.StringLit),
		addrOf(pos, fl.ctTrySite(pos)),
	})
}

func (w ctWalker) ctPlatformTuple(pos syntax.Pos, lowered syntax.Expr, tuple *types2.Tuple, check types2.LogosCheck) syntax.Expr {
	fl := w.fl
	n := tuple.Len()
	params := make([]*syntax.Field, n)
	results := make([]*syntax.Field, n)
	lhs := make([]syntax.Expr, n)
	values := make([]syntax.Expr, n)
	for i := range n {
		typ := types2.Default(tuple.At(i).Type())
		results[i] = at(&syntax.Field{Type: fl.ctTypeExpr(pos, typ)}, pos)
		name := w.nextArg()
		lhs[i] = nameOf(pos, name)
		params[i] = at(&syntax.Field{Name: lhs[i].(*syntax.Name), Type: fl.ctTypeExpr(pos, typ)}, pos)
		values[i] = nameOf(pos, name)
		if target := platformResult(check, i); target != nil {
			values[i] = callOf(pos, fl.ctPkgSelector(pos, rtImportPath, "MustNonNil"), []syntax.Expr{values[i], litOf(pos, staticTypeNameLit(target), syntax.StringLit), addrOf(pos, fl.ctTrySite(pos))})
		}
	}
	return platformTupleCall(lowered, params, results, values)
}

func platformTupleCall(expr syntax.Expr, params, results []*syntax.Field, values []syntax.Expr) syntax.Expr {
	pos := expr.Pos()
	sig := at(&syntax.FuncType{ParamList: params, ResultList: results}, pos)
	body := blockOf(pos, []syntax.Stmt{returnOf(pos, values)})
	return callOf(pos, at(&syntax.FuncLit{Type: sig, Body: body}, pos), []syntax.Expr{syntax.Unparen(expr)})
}

func platformResult(check types2.LogosCheck, i int) types2.Type {
	if i == 0 && check.Target != nil {
		return check.Target
	}
	return check.Results[i]
}

// platformSpan resolves the exact source span of a recorded expression.
// The end is the expression's own end: the generic scanner stops before
// a depth-zero brace, so a for-post check cannot swallow the loop body.
func (fl *fileLower) platformSpan(e syntax.Expr) (span, bool) {
	if ws, ok := fl.wrapSpan[syntax.Unparen(e)]; ok {
		return ws, true
	}
	start := fl.exprStart(e)
	end := fl.exprEndOf(e)
	if end <= start {
		return span{}, false
	}
	return span{start: start, end: end}, true
}
