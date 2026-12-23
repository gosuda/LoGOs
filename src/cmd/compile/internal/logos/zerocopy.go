// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"cmd/compile/internal/base"
	"cmd/compile/internal/logos/facts"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

type zeroCopy struct {
	fl          *fileLower
	info        *types2.Info
	views       *ctPackageViews
	conversions map[*syntax.CallExpr]types2.BasicKind
}

func (fl *fileLower) lowerZeroCopy() {
	z := &zeroCopy{fl: fl, info: fl.pkg.info}
	z.conversions = fl.pkg.zeroCopyConversions
	syntax.Inspect(fl.file, func(n syntax.Node) bool { return z.visit(n) })
	z.eraseSurvivingConstFuns()
}

func (z *zeroCopy) eraseSurvivingConstFuns() {
	syntax.Inspect(z.fl.file, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			if _, ok := syntax.Unparen(call.Fun).(*syntax.ConstType); ok {
				call.Fun = z.eraseConstFun(call.Fun)
			}
		}
		return true
	})
}

func (z *zeroCopy) eraseConstFun(e syntax.Expr) syntax.Expr {
	for {
		c, ok := e.(*syntax.ConstType)
		if !ok {
			return e
		}
		start := z.fl.off(c.Pos())
		end := z.fl.off(c.Elem.Pos())
		if end > start {
			z.fl.add(start, end, "")
		}
		e = c.Elem
	}
}

func (z *zeroCopy) visit(n syntax.Node) bool {
	z.rewriteNode(n)
	return true
}

func (z *zeroCopy) rewriteNode(n syntax.Node) {
	switch n := n.(type) {
	case *syntax.VarDecl:
		if len(n.NameList) == 1 {
			if v, ok := z.info.Defs[n.NameList[0]].(*types2.Var); ok && z.isViewBytes(v.Type()) {
				n.Values = z.rewritePlainConv(n.Values)
			}
		}
	case *syntax.AssignStmt:
		if n.Op != 0 {
			break
		}
		lhs := unlistExpr(n.Lhs)
		vals := unlistExpr(n.Rhs)
		if len(lhs) != 1 || len(vals) != 1 {
			break
		}
		name, ok := syntax.Unparen(lhs[0]).(*syntax.Name)
		if !ok {
			break
		}
		if v, ok := z.info.ObjectOf(name).(*types2.Var); ok && z.isViewBytes(v.Type()) {
			n.Rhs = z.rewritePlainConv(n.Rhs)
		}
	}
	z.rewriteFields(n)
}

func (z *zeroCopy) rewritePlainConv(e syntax.Expr) syntax.Expr {
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return e
	}
	if _, ok := syntax.Unparen(call.Fun).(*syntax.SliceType); !ok {
		return e
	}
	if !z.isByteSlice(z.info.TypeOf(call)) || len(call.ArgList) != 1 {
		return e
	}
	arg := syntax.Unparen(call.ArgList[0])
	if !z.isStringType(z.info.TypeOf(arg)) {
		return e
	}
	return z.sliceOfString(call, arg)
}

func (z *zeroCopy) rewriteFields(n syntax.Node) {
	rv := reflect.ValueOf(n)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return
	}
	rv = rv.Elem()
	if rv.Kind() != reflect.Struct {
		return
	}
	rt := rv.Type()
	for i := range rt.NumField() {
		fv := rv.Field(i)
		if !fv.CanSet() {
			continue
		}
		ft := rt.Field(i).Type
		switch {
		case ft == reflect.TypeFor[syntax.Expr]():
			if e, _ := fv.Interface().(syntax.Expr); e != nil {
				if ne, ok := z.rewriteCall(e); ok {
					fv.Set(reflect.ValueOf(ne))
				}
			}
		case (ft.Kind() == reflect.Slice || ft.Kind() == reflect.Array) && ft.Elem() == reflect.TypeFor[syntax.Expr]():
			for j := range fv.Len() {
				ev := fv.Index(j)
				if e, _ := ev.Interface().(syntax.Expr); e != nil {
					if ne, ok := z.rewriteCall(e); ok {
						ev.Set(reflect.ValueOf(ne))
					}
				}
			}
		case ft == reflect.TypeFor[*syntax.CallExpr]():
			if e, _ := fv.Interface().(*syntax.CallExpr); e != nil {
				if ne, ok := z.rewriteCall(e); ok {
					fv.Set(reflect.ValueOf(ne))
				}
			}
		}
	}
}

func (z *zeroCopy) rewriteCall(e syntax.Expr) (syntax.Expr, bool) {
	call, ok := syntax.Unparen(e).(*syntax.CallExpr)
	if !ok {
		return nil, false
	}
	switch fun := syntax.Unparen(call.Fun).(type) {
	case *syntax.ConstType:
		if !z.isViewBytesCall(call) || len(call.ArgList) != 1 {
			return nil, false
		}
		arg := syntax.Unparen(call.ArgList[0])
		if !z.isStringType(z.info.TypeOf(arg)) {
			return nil, false
		}
		return z.sliceOfString(call, arg), true
	case *syntax.Name:
		if fun.Value != "string" || !z.bareStringName(fun) {
			return nil, false
		}
		if !z.isStringType(z.info.TypeOf(call)) || len(call.ArgList) != 1 {
			return nil, false
		}
		arg := syntax.Unparen(call.ArgList[0])
		if z.conversions[call] != types2.String || !z.isViewBytes(z.info.TypeOf(arg)) {
			return nil, false
		}
		return z.stringOfSlice(call, arg), true
	}
	return nil, false
}

func (z *zeroCopy) bareStringName(name *syntax.Name) bool {
	if obj := z.info.ObjectOf(name); obj != nil {
		_, ok := obj.(*types2.TypeName)
		return ok
	}
	return true
}

func (z *zeroCopy) sliceOfString(call *syntax.CallExpr, arg syntax.Expr) syntax.Expr {
	return z.runtimeConvert(call, arg, types2.Uint8)
}

func (z *zeroCopy) stringOfSlice(call *syntax.CallExpr, arg syntax.Expr) syntax.Expr {
	return z.runtimeConvert(call, arg, types2.String)
}

func (z *zeroCopy) runtimeConvert(call *syntax.CallExpr, arg syntax.Expr, target types2.BasicKind) syntax.Expr {
	pos := call.Pos()
	split, ok := splitCall(z.fl.src, z.fl.off(pos))
	if !ok || len(split.args) != 1 {
		base.Fatalf("logos: conversion at %s has no single operand", pos.String())
	}
	start := z.fl.off(syntax.Unparen(call.Fun).Pos())
	text := z.fl.lazyText(split.args[0])
	qual := z.fl.synthQualifier(types2.Unsafe)
	name := fmt.Sprintf("_logos_zeroCopy_%x", pos.String())
	header := "struct { data " + qual + ".Pointer; length Length }"
	decl := "func " + name + "[Source, Result, Length interface{}](source Source, result Result, _ Length) Result {\n" +
		"header := *(*" + header + ")(" + qual + ".Pointer(&source))\n"
	zero := qual + ".String(" + qual + ".StringData(\"\"), 0)"
	if target == types2.Uint8 {
		sliceHeader := "struct { data " + qual + ".Pointer; length, capacity Length }"
		decl += "*(*" + sliceHeader + ")(" + qual + ".Pointer(&result)) = " + sliceHeader + "{header.data, header.length, header.length}\n"
		zero = qual + ".Slice(" + qual + ".StringData(\"\"), 0)"
	} else {
		decl += "*(*" + header + ")(" + qual + ".Pointer(&result)) = header\n"
	}
	decl += "return result\n}\n"
	z.fl.constDecls = append(z.fl.constDecls, parseGeneratedDecls(decl, pos)...)
	z.fl.constText += "\n" + decl
	z.fl.addT(start, split.end, cat(gen(name+"("), text, gen(", "+zero+", 0)")))
	generated, ok := parseConstMapEntryExpr(name+"(operand, "+zero+", 0)", pos)
	if !ok {
		base.Fatalf("logos: cannot generate zero-copy conversion at %s", pos.String())
	}
	converted := generated.(*syntax.CallExpr)
	converted.ArgList[0] = arg
	return converted
}

func (z *zeroCopy) isViewBytesCall(call *syntax.CallExpr) bool {
	return z.isViewBytes(z.info.TypeOf(call))
}

func (z *zeroCopy) isViewBytes(t types2.Type) bool {
	c := constAsView(t)
	return c != nil && z.isByteSlice(c.Elem)
}

func (z *zeroCopy) isByteSlice(t types2.Type) bool {
	s, ok := types2.Unalias(t).(*types2.Slice)
	if !ok {
		return false
	}
	b, ok := types2.Unalias(s.Elem()).(*types2.Basic)
	return ok && b.Kind() == types2.Uint8
}

func (z *zeroCopy) isStringType(t types2.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types2.Basic)
	return ok && (b.Kind() == types2.String || b.Kind() == types2.UntypedString)
}

type ctByteOrigin struct {
	defined bool
	blocked bool
	inputs  []*types2.Var
}

type ctPackageViews struct {
	pkg            *packageLower
	instances      map[*types2.Var]ctByteOrigin
	stable         map[*types2.Var]bool
	ownerPath      string
	importedStable map[string]bool
}

func (exp *cfExpander) blockPackageWrites(pkg *packageLower, lhs syntax.Expr) {
	z := zeroCopy{info: pkg.info}
	for _, dst := range unlistExpr(lhs) {
		id, ok := syntax.Unparen(dst).(*syntax.Name)
		if !ok {
			continue
		}
		obj := pkg.info.ObjectOf(id)
		if obj == nil {
			obj = pkg.tpkg.Scope().Lookup(id.Value)
		}
		if v, ok := obj.(*types2.Var); ok && v.Parent() == pkg.tpkg.Scope() && z.isViewBytes(v.Type()) {
			if exp.externalWrites == nil {
				exp.externalWrites = make(map[*types2.Var]ctByteOrigin)
			}
			exp.externalWrites[v] = ctByteOrigin{blocked: true}
		}
	}
}

func (exp *cfExpander) collectExternalViews(pkg *packageLower) {
	defs := slices.Clone(exp.defs)
	known := make(map[*types2.Func]bool, len(defs))
	for _, def := range defs {
		known[def.obj] = true
	}
	for _, file := range pkg.files {
		for _, node := range file.DeclList {
			fn, ok := node.(*syntax.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			obj, _ := pkg.info.Defs[fn.Name].(*types2.Func)
			if obj == nil || known[obj] {
				continue
			}
			sig := obj.Signature()
			if sig.TypeParams().Len()+sig.RecvTypeParams().Len() == 0 {
				continue
			}
			known[obj] = true
			defs = append(defs, &cfGenericDef{decl: fn, obj: obj, file: file, forward: true})
		}
	}
	var pending []*cfGenericDef
	enqueue := func(def *cfGenericDef) {
		if !exp.external[def.obj] {
			if exp.external == nil {
				exp.external = make(map[*types2.Func]bool)
			}
			exp.external[def.obj] = true
			pending = append(pending, def)
		}
	}
	for _, def := range defs {
		if def.obj.Exported() {
			enqueue(def)
		}
	}
	if len(pending) == 0 {
		return
	}
	byName := make(map[string][]*cfGenericDef)
	for _, def := range defs {
		byName[def.obj.Name()] = append(byName[def.obj.Name()], def)
	}
	followed := make(map[*types2.Func]bool)
	var follow func(obj *types2.Func)
	follow = func(obj *types2.Func) {
		generic, ok := pkg.info.LogosCtGenerics[obj]
		if !ok || followed[obj] {
			return
		}
		followed[obj] = true
		for _, edge := range generic.Edges {
			if callee := exp.byObj[edge.Origin]; callee != nil {
				enqueue(callee)
			}
			follow(edge.Origin)
		}
	}
	for len(pending) != 0 {
		def := pending[0]
		pending = pending[1:]
		syntax.Inspect(def.decl.Body, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.Name:
				for _, callee := range byName[n.Value] {
					enqueue(callee)
				}
				if obj, ok := pkg.info.ObjectOf(n).(*types2.Func); ok {
					follow(obj)
				}
			case *syntax.AssignStmt:
				if !def.forward {
					if n.Op != syntax.Def {
						exp.blockPackageWrites(pkg, n.Lhs)
					}
				}
			case *syntax.RangeClause:
				if !def.forward {
					if !n.Def {
						exp.blockPackageWrites(pkg, n.Lhs)
					}
				}
			case *syntax.Operation:
				if !def.forward {
					if n.Op == syntax.And && n.Y == nil {
						exp.blockPackageWrites(pkg, n.X)
					}
				}
			}
			return true
		})
	}
}

func (p *ctPackageViews) prove() map[*types2.Var]bool {
	origins := make(map[*types2.Var]ctByteOrigin, len(p.instances))
	for id, origin := range p.instances {
		origin.inputs = origin.inputs[:len(origin.inputs):len(origin.inputs)]
		origins[id] = origin
	}
	maps.Copy(origins, p.pkg.ctExp.externalWrites)
	z := zeroCopy{info: p.pkg.info}
	for _, file := range p.pkg.files {
		for _, decl := range file.DeclList {
			if fn, ok := decl.(*syntax.FuncDecl); ok && p.pkg.ctExp.byDecl[fn] != nil {
				continue
			}
			z.collectByteOrigins([]syntax.Node{decl}, origins, nil)
		}
	}
	stable := immutableByteViews(origins)
	recordStableByteViews(p.pkg.tpkg.Path(), stable)
	return stable
}

func recordStableByteViews(path string, stable map[*types2.Var]bool) {
	f := facts.Current()
	if f == nil {
		return
	}
	seen := make(map[string]bool, len(f.StableViews))
	for _, name := range f.StableViews {
		seen[name] = true
	}
	for v, ok := range stable {
		if !ok || v.Pkg() == nil || v.Pkg().Path() != path || v.Parent() != v.Pkg().Scope() || seen[v.Name()] {
			continue
		}
		seen[v.Name()] = true
		f.StableViews = append(f.StableViews, v.Name())
	}
	slices.Sort(f.StableViews)
}

func importedStableByteViews(path string) map[string]bool {
	f, ok := facts.Lookup(path)
	if !ok || len(f.StableViews) == 0 {
		return nil
	}
	out := make(map[string]bool, len(f.StableViews))
	for _, name := range f.StableViews {
		out[name] = true
	}
	return out
}

func (z *zeroCopy) replacesIncoming(body *syntax.BlockStmt, v *types2.Var) bool {
	for _, stmt := range body.List {
		var dst *syntax.Name
		switch s := stmt.(type) {
		case *syntax.AssignStmt:
			dst = z.byteDestination(s, v)
		case *syntax.DeclStmt, *syntax.ExprStmt:
		default:
			return false
		}
		readsIncoming := false
		syntax.Inspect(stmt, func(n syntax.Node) bool {
			if name, ok := n.(*syntax.Name); ok && name != dst && z.info.Uses[name] == v {
				readsIncoming = true
			}
			return !readsIncoming
		})
		if readsIncoming || dst != nil {
			return !readsIncoming
		}
	}
	return false
}

func (z *zeroCopy) byteDestination(assign *syntax.AssignStmt, v *types2.Var) *syntax.Name {
	for _, lhs := range unlistExpr(assign.Lhs) {
		if id, ok := syntax.Unparen(lhs).(*syntax.Name); ok && z.info.Uses[id] == v {
			return id
		}
	}
	return nil
}

func packageByteConversions(pkg *packageLower, origins map[*types2.Var]ctByteOrigin) map[*syntax.CallExpr]types2.BasicKind {
	maps.Copy(origins, pkg.ctExp.externalWrites)
	z := zeroCopy{info: pkg.info}
	roots := make([]syntax.Node, len(pkg.files))
	for i, file := range pkg.files {
		roots[i] = file
	}
	return z.byteConversionsProven(roots, origins)
}

func collectInstanceByteOrigins(info *types2.Info, origins map[*types2.Var]ctByteOrigin) {
	for _, inst := range info.LogosCtInst {
		if inst.Decl != nil && inst.Info != nil {
			z := zeroCopy{info: inst.Info}
			z.collectByteOrigins([]syntax.Node{inst.Decl}, origins, nil)
		}
	}
}

func (z *zeroCopy) byteConversions(root syntax.Node) map[*syntax.CallExpr]types2.BasicKind {
	return z.byteConversionsIn([]syntax.Node{root})
}

func (z *zeroCopy) byteConversionsIn(roots []syntax.Node) map[*syntax.CallExpr]types2.BasicKind {
	return z.byteConversionsProven(roots, make(map[*types2.Var]ctByteOrigin))
}

func (z *zeroCopy) recordPackageView(name *syntax.Name, origins map[*types2.Var]ctByteOrigin) {
	obj := z.info.ObjectOf(name)
	v, ok := obj.(*types2.Var)
	if !ok {
		return
	}
	imported := z.views.importedStable != nil
	view := z.isViewBytes(v.Type())
	if imported && !view && z.views.importedStable[v.Name()] && z.isByteSlice(v.Type()) {
		view = true
	}
	if !view {
		return
	}
	if imported {
		if v.Pkg() == nil || v.Pkg().Path() != z.views.ownerPath || v.Parent() != v.Pkg().Scope() {
			return
		}
	} else if v.Parent() != z.views.pkg.tpkg.Scope() {
		return
	}
	origin := origins[v]
	if origin.defined || origin.blocked {
		return
	}
	stable := false
	if imported {
		stable = z.views.importedStable[v.Name()]
	} else {
		if z.views.stable == nil {
			z.views.stable = z.views.prove()
		}
		stable = z.views.stable[v]
	}
	if stable {
		origin.defined = true
		origin.inputs = append(origin.inputs, nil)
	} else {
		origin.blocked = true
	}
	origins[v] = origin
}

func (z *zeroCopy) collectReturnWrites(body *syntax.BlockStmt, results []syntax.Expr, writeList func([]syntax.Expr, []syntax.Expr)) {
	syntax.Inspect(body, func(n syntax.Node) bool {
		if stmt, ok := n.(syntax.Stmt); ok && z.info.LogosConstIfDead[stmt] {
			return false
		}
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.ReturnStmt:
			if n.Results != nil {
				writeList(results, unlistExpr(n.Results))
			}
		}
		return true
	})
}

func (z *zeroCopy) collectByteOrigins(roots []syntax.Node, origins map[*types2.Var]ctByteOrigin, readonlyCalls map[*syntax.CallExpr]types2.BasicKind) []*syntax.CallExpr {
	info := z.info
	var strings []*syntax.CallExpr
	write := func(lhs *syntax.Name, rhs syntax.Expr, unknown bool) {
		v, ok := info.ObjectOf(lhs).(*types2.Var)
		if !ok || !z.isViewBytes(v.Type()) {
			return
		}
		origin := origins[v]
		origin.defined = origin.defined || info.Defs[lhs] == v
		origin.blocked = origin.blocked || unknown
		if !unknown && (rhs == nil || info.Types[rhs].IsNil()) {
			// A zero declaration or nil assignment borrows no backing storage.
			origin.inputs = append(origin.inputs, nil)
		} else if rhs != nil {
			dep, stable := z.byteSource(rhs)
			if call, ok := syntax.Unparen(rhs).(*syntax.CallExpr); ok && z.ctStringBytes(call, true) {
				stable = true
				if readonlyCalls != nil {
					readonlyCalls[call] = types2.Uint8
				}
			}
			origin.blocked = origin.blocked || !stable
			origin.inputs = append(origin.inputs, dep)
		}
		origins[v] = origin
	}
	writeList := func(lhs, rhs []syntax.Expr) {
		paired := len(lhs) == len(rhs)
		for i, dst := range lhs {
			id, ok := syntax.Unparen(dst).(*syntax.Name)
			if !ok {
				continue
			}
			var src syntax.Expr
			if paired {
				src = rhs[i]
			}
			write(id, src, !paired)
		}
	}
	entry := func(ft *syntax.FuncType, body *syntax.BlockStmt) {
		if body == nil {
			return
		}
		for _, param := range ft.ParamList {
			v, ok := info.Defs[param.Name].(*types2.Var)
			if ok && z.isViewBytes(v.Type()) && z.replacesIncoming(body, v) {
				origin := origins[v]
				origin.defined = true
				origins[v] = origin
			}
		}
		var results []syntax.Expr
		for i, result := range ft.ResultList {
			if v, ok := info.Defs[result.Name].(*types2.Var); ok && z.isViewBytes(v.Type()) {
				write(result.Name, nil, false)
				if results == nil {
					results = make([]syntax.Expr, len(ft.ResultList))
				}
				results[i] = result.Name
			}
		}
		if results != nil {
			z.collectReturnWrites(body, results, writeList)
		}
	}
	collect := func(n syntax.Node) bool {
		if stmt, ok := n.(syntax.Stmt); ok && info.LogosConstIfDead[stmt] {
			return false
		}
		switch n := n.(type) {
		case *syntax.ConstForStmt:
			loop := info.LogosConstFor[n]
			if loop == nil || loop.Struct == nil {
				return true
			}
			for _, iteration := range loop.Iterations {
				if iteration != nil {
					iter := zeroCopy{info: iteration}
					iter.collectByteOrigins([]syntax.Node{n.Body}, origins, nil)
				}
			}
			return false
		case *syntax.FuncDecl:
			entry(n.Type, n.Body)
		case *syntax.FuncLit:
			entry(n.Type, n.Body)
		case *syntax.Name:
			if z.views != nil {
				z.recordPackageView(n, origins)
			}
		case *syntax.VarDecl:
			rhs := unlistExpr(n.Values)
			for i, id := range n.NameList {
				var src syntax.Expr
				if len(rhs) == len(n.NameList) {
					src = rhs[i]
				}
				write(id, src, len(rhs) != 0 && src == nil)
			}
		case *syntax.AssignStmt:
			writeList(unlistExpr(n.Lhs), unlistExpr(n.Rhs))
		case *syntax.RangeClause:
			writeList(unlistExpr(n.Lhs), nil)
		case *syntax.Operation:
			if id, ok := syntax.Unparen(n.X).(*syntax.Name); ok && n.Op == syntax.And && n.Y == nil {
				write(id, nil, true)
			}
		case *syntax.CallExpr:
			if readonlyCalls == nil {
				return true
			}
			if z.ctStringBytes(n, false) {
				readonlyCalls[n] = types2.Uint8
			} else if z.isStringType(info.TypeOf(n.Fun)) && len(n.ArgList) == 1 && !n.HasDots {
				strings = append(strings, n)
			}
		}
		return true
	}
	for _, root := range roots {
		syntax.Inspect(root, collect)
	}
	return strings
}

func (z *zeroCopy) byteSource(e syntax.Expr) (*types2.Var, bool) {
	switch x := syntax.Unparen(e).(type) {
	case *syntax.Name:
		switch obj := z.info.ObjectOf(x).(type) {
		case *types2.Nil:
			return nil, true
		case *types2.Const:
			return nil, z.isViewBytes(obj.Type()) || z.isByteSlice(obj.Type())
		case *types2.Var:
			return obj, true
		}
	case *syntax.CompositeLit:
		return nil, z.isByteSlice(z.info.TypeOf(x)) || z.isViewBytes(z.info.TypeOf(x))
	case *syntax.CallExpr:
		if z.ctStringBytes(x, false) {
			return nil, true
		}
		if len(x.ArgList) == 1 && z.isViewBytes(z.info.TypeOf(x.Fun)) {
			return z.byteSource(x.ArgList[0])
		}
	case *syntax.SliceExpr:
		return z.byteSource(x.X)
	}
	return nil, false
}

func (z *zeroCopy) byteConversionsProven(roots []syntax.Node, origins map[*types2.Var]ctByteOrigin) map[*syntax.CallExpr]types2.BasicKind {
	readonlyCalls := make(map[*syntax.CallExpr]types2.BasicKind)
	strings := z.collectByteOrigins(roots, origins, readonlyCalls)
	stable := immutableByteViews(origins)
	for _, call := range strings {
		v, ok := z.byteSource(call.ArgList[0])
		if ok && (v == nil || stable[v]) {
			readonlyCalls[call] = types2.String
		}
	}
	return readonlyCalls
}

func immutableByteViews(origins map[*types2.Var]ctByteOrigin) map[*types2.Var]bool {
	users := make(byteUsers)
	var immutable []*types2.Var
	for v, o := range origins {
		if !o.defined || o.blocked || v.Exported() && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			continue
		}
		for _, input := range o.inputs {
			if input == nil {
				immutable = append(immutable, v)
			} else {
				users[input] = append(users[input], v)
			}
		}
	}
	grounded := users.reachable(immutable)
	var unknown []*types2.Var
	for v := range users {
		if !grounded[v] {
			unknown = append(unknown, v)
		}
	}
	blocked := users.reachable(unknown)
	for v := range blocked {
		delete(grounded, v)
	}
	return grounded
}

type byteUsers map[*types2.Var][]*types2.Var

func (users byteUsers) reachable(queue []*types2.Var) map[*types2.Var]bool {
	seen := make(map[*types2.Var]bool)
	for len(queue) != 0 {
		v := queue[0]
		queue = queue[1:]
		if !seen[v] {
			seen[v] = true
			queue = append(queue, users[v]...)
		}
	}
	return seen
}

func (z *zeroCopy) ctStringBytes(call *syntax.CallExpr, readonlySink bool) bool {
	if len(call.ArgList) != 1 || call.HasDots {
		return false
	}
	fun := z.info.TypeOf(call.Fun)
	if !(z.isViewBytes(fun) || readonlySink && z.isByteSlice(fun)) {
		return false
	}
	return z.isStringType(z.info.TypeOf(call.ArgList[0]))
}

func (w ctWalker) ctZeroCopy(call *syntax.CallExpr) (syntax.Expr, []syntax.Stmt, bool) {
	direction := w.fl.ct.byteConversions[call]
	if direction != types2.Uint8 && direction != types2.String {
		return nil, nil, false
	}
	pos := call.Pos()
	target := w.fl.pkg.info.TypeOf(call.Fun)
	var source types2.Type = types2.Typ[types2.String]
	data, result := "StringData", "Slice"
	operand := call.ArgList[0]
	arg, pre := w.expr(operand)
	if direction == types2.String {
		source = types2.NewSlice(types2.Typ[types2.Uint8])
		data, result = "SliceData", "String"
	} else if t := w.fl.pkg.info.TypeOf(operand); !types2.Identical(types2.Default(t), source) {
		arg = callOf(pos, w.fl.ctBuiltin(pos, "string"), []syntax.Expr{arg})
	}
	id := nameOf(pos, "_logos_bytes_source")
	length := callOf(pos, w.fl.ctBuiltin(pos, "len"), []syntax.Expr{nameOf(pos, id.Value)})
	ptr := callOf(pos, w.fl.ctPkgSelector(pos, "unsafe", data), []syntax.Expr{nameOf(pos, id.Value)})
	var view syntax.Expr = callOf(pos, w.fl.ctPkgSelector(pos, "unsafe", result), []syntax.Expr{ptr, length})
	if direction == types2.String && !types2.Identical(target, types2.Typ[types2.String]) {
		view = callOf(pos, w.fl.ctTypeExpr(pos, target), []syntax.Expr{view})
	}
	ft := at(&syntax.FuncType{
		ParamList:  []*syntax.Field{at(&syntax.Field{Name: id, Type: w.fl.ctTypeExpr(pos, source)}, pos)},
		ResultList: []*syntax.Field{at(&syntax.Field{Type: w.fl.ctTypeExpr(pos, target)}, pos)},
	}, pos)
	lit := at(&syntax.FuncLit{Type: ft, Body: blockOf(pos, []syntax.Stmt{returnOf(pos, []syntax.Expr{view})})}, pos)
	return callOf(pos, lit, []syntax.Expr{arg}), pre, true
}

func unlistExpr(e syntax.Expr) []syntax.Expr {
	if e == nil {
		return nil
	}
	if l, ok := syntax.Unparen(e).(*syntax.ListExpr); ok {
		return l.ElemList
	}
	return []syntax.Expr{e}
}
