// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func (fl *fileLower) optTypeArgument(pos syntax.Pos, t types2.Type, fn *types2.Func) syntax.Expr {
	if fl.ct != nil {
		return fl.ctCaseTypeExpr(pos, t)
	}
	arg, _, ok := fl.ctTupleResultSpelling(pos, t, fn.Origin())
	if !ok {
		return nil
	}
	return arg
}

func (fl *fileLower) optInstance(fun syntax.Expr, fn *types2.Func, args *types2.TypeList) syntax.Expr {
	if args.Len() == 0 {
		return nil
	}
	var written []syntax.Expr
	if index, ok := fun.(*syntax.IndexExpr); ok {
		written, _ = unlist(index.Index)
		if len(written) == args.Len() {
			return fun
		}
		fun = index.X
	}
	for i := len(written); i < args.Len(); i++ {
		if !spellableType(args.At(i), fl.pkg.tpkg) {
			return nil
		}
	}
	pos := fun.Pos()
	types := make([]syntax.Expr, args.Len())
	for i := copy(types, written); i < len(types); i++ {
		types[i] = fl.optTypeArgument(pos, args.At(i), fn)
		if types[i] == nil {
			return nil
		}
	}
	return at(&syntax.IndexExpr{X: fun, Index: listOf(pos, types)}, pos)
}

type optBindTypes struct {
	types      []types2.Type
	names      []string
	pending    []types2.Type
	containers []types2.Type
	shapes     map[string]string
}

func (b *optBindTypes) lookup(t types2.Type) string {
	for i, known := range b.types {
		if types2.Identical(t, known) {
			return b.names[i]
		}
	}
	return ""
}

func (b *optBindTypes) add(t types2.Type) string {
	name := fmt.Sprintf("_T%d", len(b.types))
	b.types = append(b.types, t)
	b.names = append(b.names, name)
	return name
}

func (b *optBindTypes) spell(t types2.Type) string {
	for i := len(b.pending) - 1; i >= 0; i-- {
		if types2.Identical(t, b.pending[i]) {
			last := len(b.pending) - 1
			b.pending[i] = b.pending[last]
			b.pending = b.pending[:last]
		}
	}
	if len(b.pending) != 0 {
		b.noteContainer(t)
	}
	if name := b.lookup(t); name != "" {
		return name
	}
	return b.shape(t)
}

func (b *optBindTypes) shape(t types2.Type) string {
	switch u := types2.Unalias(t).(type) {
	case *types2.Slice:
		return "[]" + b.spell(u.Elem())
	case *types2.Pointer:
		return "*" + b.spell(u.Elem())
	case *types2.Signature:
		return b.signature(u, nil)
	case *types2.Array:
		return fmt.Sprintf("[%d]%s", u.Len(), b.spell(u.Elem()))
	}
	return b.add(t)
}

func (b *optBindTypes) noteContainer(t types2.Type) {
	switch t.Underlying().(type) {
	case *types2.Map:
	case *types2.Slice, *types2.Array, *types2.Pointer, *types2.Signature:
		if _, named := types2.Unalias(t).(*types2.Named); !named {
			return
		}
	default:
		return
	}
	for _, known := range b.containers {
		if types2.Identical(t, known) {
			return
		}
	}
	b.containers = append(b.containers, t)
}

func (b *optBindTypes) parameters() string {
	fields := make([]string, len(b.names))
	for i, name := range b.names {
		constraint := b.shapes[name]
		if constraint == "" {
			constraint = "interface{}"
		}
		fields[i] = name + " " + constraint
	}
	return strings.Join(fields, ", ")
}

func (b *optBindTypes) signature(sig *types2.Signature, recv types2.Type) string {
	var in, out []string
	if recv != nil {
		in = append(in, b.spell(recv))
	}
	for i := range sig.Params().Len() {
		t := sig.Params().At(i).Type()
		if sig.Variadic() && i == sig.Params().Len()-1 {
			in = append(in, "..."+b.spell(types2.Unalias(t).(*types2.Slice).Elem()))
		} else {
			in = append(in, b.spell(t))
		}
	}
	for i := range sig.Results().Len() {
		out = append(out, b.spell(sig.Results().At(i).Type()))
	}
	return "func(" + strings.Join(in, ", ") + ") (" + strings.Join(out, ", ") + ")"
}

func (b *optBindTypes) witness(t, recv types2.Type) string {
	if recv != nil {
		return b.signature(t.(*types2.Signature), recv)
	}
	return b.spell(t)
}

func (fl *fileLower) optBindFunc(pos syntax.Pos, binding *optBindTypes, body string) syntax.Expr {
	key := fl.baseName
	if fl.ct != nil {
		key = fl.ct.instanceName
	}
	name := "_logos_" + ownedAliasFor(fl.pkg.tpkg.Path(), key+fl.cswName("bind"), nil, "Bind")
	text := fmt.Sprintf("\nfunc %s[%s]%s\n", name, binding.parameters(), body)
	decl := parseGeneratedDecls(text, pos)[0].(*syntax.FuncDecl)
	if fl.ct == nil {
		fl.constText += text
	} else {
		fl.prepareOptBinder(decl, binding)
	}
	fl.constDecls = append(fl.constDecls, decl)
	return nameOf(pos, name)
}

func (fl *fileLower) prepareOptBinder(decl *syntax.FuncDecl, binding *optBindTypes) {
	info := fl.pkg.info
	if info.LogosCtEjectParams == nil {
		info.LogosCtEjectParams = make(map[*syntax.FuncDecl][]*syntax.Field)
	}
	info.LogosCtEjectParams[decl] = decl.TParamList
	decl.TParamList = nil
	if fl.ct.types == nil {
		fl.ct.types = make(map[syntax.Expr]types2.Type)
	}
	slots := make(map[string]types2.Type, len(binding.names))
	for i, name := range binding.names {
		slots[name] = binding.types[i]
	}
	syntax.Inspect(decl, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Name:
			if typ := slots[n.Value]; typ != nil {
				fl.ct.types[n] = typ
			}
		case *syntax.SelectorExpr:
			if id, ok := n.X.(*syntax.Name); ok && id.Value == rtAlias {
				n.X = fl.ctPkgSelector(id.Pos(), rtImportPath, n.Sel.Value).X
			}
		}
		return true
	})
}

func (fl *fileLower) inferOptMethod(sel *syntax.SelectorExpr, args []syntax.Expr, sig *types2.Signature) syntax.Expr {
	if inst := fl.instCallSig(sel); inst != nil {
		sig = inst
	}
	pos := sel.Pos()
	if sig == nil || sig.TypeParams().Len() != 0 {
		fl.cfError(pos, "cannot infer the signature of %s", sel.Sel.Value)
		return sel
	}
	producer := optProducer{
		fun:   sel,
		fn:    fl.pkg.info.Selections[sel].Obj().(*types2.Func),
		targs: fl.pkg.info.Instances[sel.Sel].TypeArgs,
		sig:   sig,
	}
	scope := optWitnessScope{fileLower: fl}
	return fl.bindOptProducer(scope.planOptProducer(producer, args))
}

type optProducer struct {
	fun   syntax.Expr
	fn    *types2.Func
	targs *types2.TypeList
	sig   *types2.Signature
	recv  types2.Type
}

type optWitnessScope struct {
	*fileLower
	inits map[types2.Object]syntax.Expr
	site  syntax.Pos
	scope *types2.Scope
}

type optBinding struct {
	optBindTypes
	explicit []syntax.Expr
	target   string
	formals  []string
	actuals  []syntax.Expr
	missing  bool
}

func (fl optWitnessScope) producerSignature(p optProducer) optBinding {
	var b optBinding
	var pending []types2.Type
	for i := range p.targs.Len() {
		t := p.targs.At(i)
		if b.lookup(t) != "" {
			continue
		}
		if spellableType(t, fl.pkg.tpkg) {
			if arg := fl.optTypeArgument(p.fun.Pos(), t, p.fn); arg != nil {
				b.add(t)
				b.explicit = append(b.explicit, arg)
				continue
			}
		}
		pending = append(pending, t)
	}
	b.target = b.signature(p.sig, p.recv)
	b.pending = pending
	b.formals = []string{"fn " + b.target}
	b.actuals = []syntax.Expr{p.fun}
	return b
}

func (fl optWitnessScope) planOptProducer(p optProducer, args []syntax.Expr) optBinding {
	b := fl.producerSignature(p)
	for _, arg := range args {
		witness, t, recv := fl.optTypeWitness(arg)
		if witness == nil {
			b.missing = true
			continue
		}
		b.formals = append(b.formals, "_ "+b.witness(t, recv))
		b.actuals = append(b.actuals, witness)
		if len(b.pending) == 0 && p.targs.Len() != 0 {
			break
		}
	}
	fl.linkContainerTypes(&b, p.fun.Pos())
	return b
}

func (fl *fileLower) bindOptProducer(b optBinding) syntax.Expr {
	pos := b.actuals[0].Pos()
	body := fmt.Sprintf("(%s) %s { return fn }", strings.Join(b.formals, ", "), b.target)
	fn := fl.optBindFunc(pos, &b.optBindTypes, body)
	if len(b.explicit) != 0 {
		if fl.ct == nil {
			fn = at(&syntax.IndexExpr{X: fn, Index: listOf(pos, b.explicit)}, pos)
		} else {
			info := fl.pkg.info
			if info.LogosCtEjectArgs == nil {
				info.LogosCtEjectArgs = make(map[*syntax.Name][]types2.Type)
			}
			info.LogosCtEjectArgs[fn.(*syntax.Name)] = b.types[:len(b.explicit)]
		}
	}
	return callOf(pos, fn, b.actuals)
}

func (fl optWitnessScope) optWitnessVariable(expr syntax.Expr) *types2.Var {
	info := fl.pkg.info
	switch x := syntax.Unparen(expr).(type) {
	case *syntax.Name:
		v, _ := info.Uses[x].(*types2.Var)
		if fl.inits[v] != nil || fl.scope != nil && fl.scope.LookupParent(x.Value, fl.site) != v {
			return nil
		}
		return v
	case *syntax.SelectorExpr:
		v, _ := info.Uses[x.Sel].(*types2.Var)
		if v == nil {
			return nil
		}
		s := info.Selections[x]
		if s == nil {
			name, _ := syntax.Unparen(x.X).(*syntax.Name)
			if _, pkg := info.Uses[name].(*types2.PkgName); pkg {
				return v
			}
			return nil
		}
		if !s.Indirect() && fl.optWitnessVariable(x.X) != nil {
			return v
		}
	}
	return nil
}

func (fl optWitnessScope) optFieldWitness(sel *syntax.SelectorExpr) (syntax.Expr, types2.Type, types2.Type) {
	s := fl.pkg.info.Selections[sel]
	if s == nil || s.Kind() != types2.FieldVal {
		return nil, nil, nil
	}
	root, current := s.Recv(), s.Recv()
	for _, i := range s.Index() {
		current = stripTypeWrappers(current)
		if ptr, ok := current.Underlying().(*types2.Pointer); ok {
			current = stripTypeWrappers(ptr.Elem())
			root = current
		}
		st, ok := structUnderlying(current).(*types2.Struct)
		if !ok {
			return nil, nil, nil
		}
		current = st.Field(i).Type()
	}
	zero := fl.optWitnessZero(sel.X, root)
	if zero == nil {
		return nil, nil, nil
	}
	return selOf(sel.Pos(), zero, sel.Sel.Value), s.Obj().Type(), nil
}

func (fl optWitnessScope) optWitnessZero(base syntax.Expr, recv types2.Type) syntax.Expr {
	pos := base.Pos()
	if spellableType(recv, fl.pkg.tpkg) {
		var typ syntax.Expr
		if fl.ct != nil {
			typ = fl.ctCaseTypeExpr(pos, recv)
		} else {
			var ok bool
			typ, _, ok = fl.ctTupleResultSpelling(pos, recv, nil)
			if !ok {
				return nil
			}
		}
		return at(&syntax.CompositeLit{Type: typ, Rbrace: pos}, pos)
	}
	return fl.witnessZero(base, recv)
}

func (fl optWitnessScope) witnessZero(base syntax.Expr, typ types2.Type) syntax.Expr {
	witness, t, receiver := fl.optTypeWitness(base)
	if witness == nil {
		return nil
	}
	pos := base.Pos()
	var binding optBindTypes
	result := binding.add(typ)
	binding.pending = []types2.Type{typ}
	input := binding.witness(t, receiver)
	if len(binding.pending) != 0 {
		return nil
	}
	body := "(_ " + input + ") (_zero " + result + ") { return }"
	fn := fl.optBindFunc(pos, &binding, body)
	return callOf(pos, fn, []syntax.Expr{witness})
}

func (fl optWitnessScope) optTypeWitness(arg syntax.Expr) (syntax.Expr, types2.Type, types2.Type) {
	info := fl.pkg.info
	arg = syntax.Unparen(arg)
	if zero := fl.switchZeros[arg]; zero != nil {
		return zero, info.TypeOf(arg), nil
	}
	if v := fl.optWitnessVariable(arg); v != nil {
		return addrOf(arg.Pos(), arg), types2.NewPointer(v.Type()), nil
	}
	switch x := arg.(type) {
	case *syntax.SwitchExpr:
		return fl.switchZero(x), info.TypeOf(x), nil
	case *syntax.Name:
		return fl.optObjectWitness(x, info.Uses[x])
	case *syntax.SelectorExpr:
		return fl.optObjectWitness(x, info.Uses[x.Sel])
	case *syntax.IndexExpr:
		return fl.optTypeWitness(x.X)
	case *syntax.SliceExpr:
		return fl.optTypeWitness(x.X)
	case *syntax.Operation:
		return fl.optOperandWitness(x)
	case *syntax.CallExpr:
		return fl.optFuncWitness(x.Fun, x.ArgList)
	}
	return nil, nil, nil
}

func (fl optWitnessScope) optObjectWitness(expr syntax.Expr, obj types2.Object) (syntax.Expr, types2.Type, types2.Type) {
	if rhs := fl.inits[obj]; rhs != nil {
		return fl.optTypeWitness(rhs)
	}
	switch obj := obj.(type) {
	case *types2.Func:
		return fl.optFuncWitness(expr, nil)
	case *types2.Const:
		if !spellableType(obj.Type(), fl.pkg.tpkg) {
			return expr, obj.Type(), nil
		}
	case *types2.Var:
		if sel, ok := expr.(*syntax.SelectorExpr); ok {
			return fl.optFieldWitness(sel)
		}
	}
	return nil, nil, nil
}

func (fl optWitnessScope) optOperandWitness(x *syntax.Operation) (syntax.Expr, types2.Type, types2.Type) {
	if x.Y == nil && (x.Op == syntax.Mul || x.Op == syntax.And) {
		return fl.optTypeWitness(x.X)
	}
	info := fl.pkg.info
	result := info.TypeOf(x)
	for _, operand := range [...]syntax.Expr{x.X, x.Y} {
		if operand == nil || !types2.Identical(info.TypeOf(operand), result) {
			continue
		}
		if witness, t, recv := fl.optTypeWitness(operand); witness != nil {
			return witness, t, recv
		}
	}
	return nil, nil, nil
}

func (fl optWitnessScope) optFuncWitness(fun syntax.Expr, args []syntax.Expr) (syntax.Expr, types2.Type, types2.Type) {
	info := fl.pkg.info
	fun = syntax.Unparen(fun)
	sig, _ := info.TypeOf(fun).(*types2.Signature)
	if sig == nil {
		return nil, nil, nil
	}
	base := syntax.Unparen(unindexedCallee(fun))
	var name *syntax.Name
	var selection *types2.Selection
	switch f := base.(type) {
	case *syntax.CallExpr:
		return fl.optTypeWitness(f)
	case *syntax.Name:
		name = f
	case *syntax.SelectorExpr:
		name, selection = f.Sel, info.Selections[f]
	default:
		return nil, nil, nil
	}
	fn, ok := info.Uses[name].(*types2.Func)
	if !ok {
		return fl.optTypeWitness(base)
	}
	p := optProducer{fun: fun, fn: fn, sig: sig}
	if selection != nil && selection.Kind() == types2.MethodVal {
		p.fun, p.recv = fl.optMethodExpr(fun, selection, fn)
		if p.fun == nil {
			return nil, nil, nil
		}
	}
	if inst, ok := info.Instances[name]; ok {
		p.sig = inst.Type.(*types2.Signature)
		p.targs = inst.TypeArgs
		p.fun = fl.producerInstance(p, args)
	}
	return p.fun, p.sig, p.recv
}

func (fl optWitnessScope) producerInstance(p optProducer, args []syntax.Expr) syntax.Expr {
	if indexed := fl.optInstance(p.fun, p.fn, p.targs); indexed != nil {
		return indexed
	}
	b := fl.planOptProducer(p, args)
	if b.missing && len(b.pending) != 0 {
		return nil
	}
	return fl.bindOptProducer(b)
}

func (fl optWitnessScope) linkContainerTypes(b *optBinding, pos syntax.Pos) {
	for i := 0; i < len(b.containers) && len(b.pending) != 0; i++ {
		t := b.containers[i]
		name := b.lookup(t)
		if m, ok := t.Underlying().(*types2.Map); ok {
			key, elem := b.spell(m.Key()), b.spell(m.Elem())
			formal := "_ func(" + name + ", " + key + ") " + rtAlias + ".Option[" + elem + "]"
			b.formals = append(b.formals, formal)
			b.actuals = append(b.actuals, fl.optLookupWitness(pos))
			continue
		}
		if b.shapes == nil {
			b.shapes = make(map[string]string)
		}
		b.shapes[name] = "~" + b.shape(t.Underlying())
	}
}

func (fl *fileLower) optLookupWitness(pos syntax.Pos) syntax.Expr {
	if fl.ct != nil {
		return fl.ctPkgSelector(pos, rtImportPath, "Lookup")
	}
	fl.needRT = true
	return selOf(pos, nameOf(pos, rtAlias), "Lookup")
}

func (fl *fileLower) optMethodExpr(fun syntax.Expr, s *types2.Selection, fn *types2.Func) (syntax.Expr, types2.Type) {
	recv := s.Recv()
	_, ptr := types2.Unalias(recv).(*types2.Pointer)
	_, pointerMethod := types2.Unalias(fn.Signature().Recv().Type()).(*types2.Pointer)
	if !ptr && !s.Indirect() && pointerMethod {
		recv = types2.NewPointer(recv)
	}
	if !spellableType(recv, fl.pkg.tpkg) {
		return nil, nil
	}
	pos := fun.Pos()
	typ := fl.optTypeArgument(pos, recv, fn)
	if typ == nil {
		return nil, nil
	}
	method := selOf(pos, at(&syntax.ParenExpr{X: typ}, pos), fn.Name())
	if index, ok := fun.(*syntax.IndexExpr); ok {
		instance := *index
		instance.X = method
		return &instance, recv
	}
	return method, recv
}

type optReceiverCapture struct {
	owner *types2.Package
	name  string
	arg   syntax.Expr
}

var capturedOptReceivers map[syntax.Expr]optReceiverCapture

func (fl *fileLower) optPromotion(sel *syntax.SelectorExpr, fields []*types2.Var, fn *types2.Func) (syntax.Expr, syntax.Expr) {
	value := sel.X
	selection := fl.pkg.info.Selections[sel]
	typ := selection.Recv()
	addressable := fl.pkg.info.Types[value].Addressable()
	var capture optReceiverCapture
	for i, field := range fields {
		access := selOf(sel.Pos(), value, field.Name())
		foreign := !spellableObject(field, fl.pkg.tpkg)
		if foreign && capture.owner == nil {
			if method := fl.optInstance(sel, fn, fl.pkg.info.Instances[sel.Sel].TypeArgs); method != nil {
				return nil, method
			}
			capture = optReceiverCapture{owner: field.Pkg(), arg: value}
			if base.LogosEject != "" {
				if !hasLogosFacts(capture.owner) {
					return nil, sel
				}
				_, ptr := types2.Unalias(typ).(*types2.Pointer)
				_, pointerMethod := types2.Unalias(fn.Signature().Recv().Type()).(*types2.Pointer)
				if !ptr && (addressable || pointerMethod && !selection.Indirect()) {
					capture.arg = addrOf(value.Pos(), value)
					typ = types2.NewPointer(typ)
				}
				fl.exportOptReceiver(&capture, typ, selection.Index()[i:], fn)
			}
		}
		if foreign {
			if fl.ct == nil {
				RegisterOwnedNode(access, types2.LogosOwnedType{})
			} else {
				fl.ct.bindOwnedSelector(access)
			}
		}
		if _, ptr := types2.Unalias(typ).(*types2.Pointer); ptr {
			addressable = true
		}
		value, typ = access, field.Type()
	}
	value = optReceiverValue(value, typ, fn)
	if capture.name != "" {
		if capturedOptReceivers == nil {
			capturedOptReceivers = make(map[syntax.Expr]optReceiverCapture)
		}
		capturedOptReceivers[value] = capture
	}
	return value, nil
}

func optReceiverValue(value syntax.Expr, typ types2.Type, fn *types2.Func) syntax.Expr {
	switch ctWalkerRecvAdjust(ctMethodCallee{origin: fn}, typ) {
	case -1:
		return at(&syntax.Operation{Op: syntax.Mul, X: value}, value.Pos())
	case 1:
		return addrOf(value.Pos(), value)
	}
	return value
}

func optTypeParams(list *types2.TypeParamList, spell func(types2.Type) string) (string, string) {
	if list.Len() == 0 {
		return "", ""
	}
	decl, args := make([]string, list.Len()), make([]string, list.Len())
	for i := range list.Len() {
		t := list.At(i)
		args[i] = spell(t)
		decl[i] = args[i] + " " + spell(t.Constraint())
	}
	if len(decl) == 1 {
		decl[0] += ","
	}
	return "[" + strings.Join(decl, ", ") + "]", "[" + strings.Join(args, ", ") + "]"
}

func optForwardMethod(holder string, fn *types2.Func, spell func(types2.Type) string) string {
	sig := fn.Origin().Signature()
	recvParams, recvArgs := optTypeParams(sig.RecvTypeParams(), spell)
	params, args := optTypeParams(sig.TypeParams(), spell)
	in := make([]string, sig.Params().Len())
	uses := make([]string, len(in))
	for i := range in {
		t := sig.Params().At(i).Type()
		uses[i] = fmt.Sprintf("_logos_arg%d", i)
		if sig.Variadic() && i == len(in)-1 {
			in[i] = uses[i] + " ..." + spell(t.(*types2.Slice).Elem())
			uses[i] += "..."
		} else {
			in[i] = uses[i] + " " + spell(t)
		}
	}
	var results, ret string
	if n := sig.Results().Len(); n != 0 {
		out := make([]string, n)
		for i := range out {
			out[i] = spell(sig.Results().At(i).Type())
		}
		results, ret = " ("+strings.Join(out, ", ")+")", "return "
	}
	return fmt.Sprintf("type %s%s struct{ _logos_recv %s }\nfunc (_logos_h %s%s) %s%s(%s)%s { %s_logos_h._logos_recv.%s%s(%s) }\n",
		holder, recvParams, spell(sig.Recv().Type()), holder, recvArgs, fn.Name(), params, strings.Join(in, ", "), results, ret, fn.Name(), args, strings.Join(uses, ", "))
}

func (fl *fileLower) exportOptReceiver(c *optReceiverCapture, typ types2.Type, index []int, fn *types2.Func) {
	pos, owner := c.arg.Pos(), c.owner
	names := make(map[*types2.TypeName]string)
	bind := func(list *types2.TypeParamList) {
		for i := range list.Len() {
			names[list.At(i).Obj()] = fmt.Sprintf("_logos_type%d", len(names))
		}
	}
	sig := fn.Origin().Signature()
	bind(sig.RecvTypeParams())
	bind(sig.TypeParams())
	spell := func(t types2.Type) string {
		return types2.LogosTypeStringWithNames(t, func(pkg *types2.Package) string {
			if pkg == owner {
				return ""
			}
			return ownedOwnerImport(owner.Path(), pkg.Path())
		}, func(obj *types2.TypeName) string { return names[obj] })
	}
	outer := types2.Unalias(typ)
	ptr, pointer := outer.(*types2.Pointer)
	if pointer {
		outer = types2.Unalias(ptr.Elem())
	}
	input, params := "", ""
	if named, ok := outer.(*types2.Named); ok {
		outer = named.Origin()
		bind(named.TypeParams())
		var args string
		params, args = optTypeParams(named.TypeParams(), spell)
		input = named.Obj().Name() + args
	} else {
		input = spell(outer)
	}
	if pointer {
		input = "*" + input
	}
	var projected syntax.Expr = nameOf(pos, "_logos_outer")
	eff := outer
	for _, i := range index[:len(index)-1] {
		eff = stripTypeWrappers(eff)
		if p, ok := types2.Unalias(eff).(*types2.Pointer); ok {
			eff = p.Elem()
		}
		field := structUnderlying(eff).(*types2.Struct).Field(i)
		projected, eff = selOf(pos, projected, field.Name()), field.Type()
	}
	decls, known := ownedDeclsForTypes(outer, sig)
	if !known || !ctEjectWritable(owner) {
		fl.cfError(pos, "[comptime::unexported_in_exported] cannot capture receiver of %s in package %s", fn.Name(), owner.Path())
		return
	}
	value := renderExpr(optReceiverValue(projected, eff, fn))
	name := ownedAliasFor(owner.Path(), input+":"+value+":"+fn.Name(), nil, "Receiver")
	holder := "_logos_" + name
	output := holder
	if p, ok := types2.Unalias(eff).(*types2.Pointer); ok {
		eff = p.Elem()
	}
	if named, ok := types2.Unalias(eff).(*types2.Named); ok && named.TypeArgs().Len() != 0 {
		args := make([]string, named.TypeArgs().Len())
		for i := range args {
			args[i] = spell(named.TypeArgs().At(i))
		}
		output += "[" + strings.Join(args, ", ") + "]"
	}
	src := fmt.Sprintf("package %s\n%sfunc %s%s(_logos_outer %s) %s { return %s{%s} }\n",
		owner.Name(), optForwardMethod(holder, fn, spell), name, params, input, output, output, value)
	if fl.emitOwnedRequest(owner.Path(), owner.Name(), src, decls) {
		c.name = name
	}
}

func (c optReceiverCapture) call(pos syntax.Pos, qual string) syntax.Expr {
	fn := selOf(pos, nameOf(pos, qual), c.name)
	return callOf(pos, fn, []syntax.Expr{c.arg})
}

func (fl *fileLower) optBindingText(stmt *syntax.AssignStmt, pre []syntax.Stmt) otext {
	capture, ok := capturedOptReceivers[stmt.Rhs]
	if !ok {
		return renderText(pre, nil)
	}
	scope, pos := fl.ejectMethodScope(stmt.Pos())
	bind := *stmt
	bind.Rhs = capture.call(bind.Pos(), fl.caseTypeQualifierAt(capture.owner, scope, pos))
	return renderText([]syntax.Stmt{&bind}, nil)
}
