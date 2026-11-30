// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

type groupOperand struct {
	expr  syntax.Expr
	span  span
	names []string
	decl  types2.Type
}

// ctGoMethodRenderable reports whether call is a direct comptime-method
// call that group lowering renders as an instance call: a site-keyed
// method-value call with plain arguments whose receiver holds no channel
// operation. Method expressions keep today's shape, tuple arguments belong
// to the tuple desugar, and a channel-carrying receiver keeps the
// method-value capture.
func ctGoMethodRenderable(fl *fileLower, call *syntax.CallExpr) (ctMethodCallee, bool) {
	mc, ok := ctMethodCalleeOf(fl.pkg.info, call)
	if !ok || mc.id == "" || mc.methodExpr {
		return ctMethodCallee{}, false
	}
	if _, ok := ctTupleSiteOf(fl.pkg.info, call); ok {
		return ctMethodCallee{}, false
	}
	if fl.groupNodesHaveRecv(mc.recv) {
		return ctMethodCallee{}, false
	}
	return mc, true
}

// ctWalkerGoMethod reports whether call is a direct comptime-method call
// in a reduced instance body that group lowering renders itself: the
// generic origin proves the call because the fresh check has not run yet,
// so no instance id is needed — the instance printer renames the kept
// selector call from the fresh site keys. Tuple arguments belong to the
// tuple desugar. The receiver must be a concrete value or pointer: an
// interface or type parameter cannot instantiate, and a channel-carrying
// receiver keeps the method-value capture.
func ctWalkerGoMethod(fl *fileLower, call *syntax.CallExpr) (ctMethodCallee, bool) {
	mc, ok := ctMethodCalleeOf(fl.pkg.info, call)
	if !ok || mc.methodExpr {
		return ctMethodCallee{}, false
	}
	if _, ok := ctTupleSiteOf(fl.pkg.info, call); ok {
		return ctMethodCallee{}, false
	}
	if fl.groupNodesHaveRecv(mc.recv) {
		return ctMethodCallee{}, false
	}
	got := fl.pkg.info.TypeOf(mc.recv)
	if got == nil {
		return ctMethodCallee{}, false
	}
	switch types2.Unalias(got).(type) {
	case *types2.Interface, *types2.TypeParam:
		return ctMethodCallee{}, false
	}
	return mc, true
}

// ctGroupRecvFields projects a promoted comptime-method receiver to the
// embedded field path that declares the method: the field names from the
// wrapper to the effective receiver, and the effective receiver type. It
// reports false when the call is not promoted, so callers use the
// receiver as written.
func ctGroupRecvFields(recvType types2.Type, sel *syntax.SelectorExpr, info *types2.Info, origin *types2.Func) (fields []string, eff types2.Type, ok bool) {
	s, ok := info.Selections[sel]
	if !ok || s == nil {
		return nil, nil, false
	}
	eff, path, ok := types2.LogosCtPromotedRecv(recvType, s, origin)
	if !ok || eff == nil {
		return nil, nil, false
	}
	cur := recvType
	for _, fi := range path {
		curUn := types2.Unalias(cur)
		if ptr, ok := curUn.(*types2.Pointer); ok {
			curUn = types2.Unalias(ptr.Elem())
		}
		if named, ok := curUn.(*types2.Named); ok {
			curUn = named.Underlying()
		}
		st, ok := curUn.(*types2.Struct)
		if !ok || fi < 0 || fi >= st.NumFields() {
			return nil, nil, false
		}
		fields = append(fields, st.Field(fi).Name())
		cur = st.Field(fi).Type()
	}
	return fields, eff, true
}

// ctWalkerRecvAdjust reports how a group child in a reduced instance body
// must capture the receiver of a direct comptime-method call: -1 binds
// the dereference for a value receiver called through a pointer, 1 binds
// the address for a pointer receiver called on an addressable value, and
// 0 copies the receiver as is. The origin receiver still holds type
// parameters here, so only pointer-ness is compared, not identity.
func ctWalkerRecvAdjust(mc ctMethodCallee, effType types2.Type) int {
	if effType == nil {
		return 0
	}
	recv := mc.origin.Signature().Recv()
	if recv == nil {
		return 0
	}
	_, wantPtr := types2.Unalias(recv.Type()).(*types2.Pointer)
	_, gotPtr := types2.Unalias(effType).(*types2.Pointer)
	switch {
	case !wantPtr && gotPtr:
		return -1
	case wantPtr && !gotPtr:
		return 1
	default:
		return 0
	}
}

// ctMethodRecvSpan is the source span of the receiver of a direct
// method-value call: the selector's receiver, which a dot always follows.
func (fl *fileLower) ctMethodRecvSpan(call *syntax.CallExpr, mc ctMethodCallee) span {
	probe := *call
	probe.Fun = mc.sel
	return fl.receiverSpan(&probe)
}

func (fc *funcLower) groupCapture(pos syntax.Pos, call *syntax.CallExpr) ([]syntax.Stmt, string, int) {
	fl := fc.fl
	if mc, ok := ctGoMethodRenderable(fl, call); ok {
		native, text, start := fc.groupCaptureMethodCall(pos, call, mc)
		return native, text, start
	}
	start := fl.callBodySpan(call).start
	fun, args := fc.groupOperands(call)
	var native []syntax.Stmt
	var text strings.Builder
	var list []syntax.Expr
	for _, op := range append([]groupOperand{fun}, args...) {
		list = append(list, groupUses(op)...)
		if len(op.names) == 0 {
			continue
		}
		mark := fl.moveRegion(op.span, strings.Join(op.names, ", "))
		head, tail := fl.drainBoundaries(op.span)
		stmts, stmtText := fc.groupBind(pos, op, cat(head, gen(mark), tail).s)
		native = append(native, stmts...)
		text.WriteString(stmtText)
		scanForLiterals(fl, op.expr)
	}
	call.Fun, call.ArgList = list[0], list[1:]
	return native, text.String(), start
}

// groupCaptureMethodCall captures the operands of a go statement that calls
// a comptime generic method directly. Forming the method value would name
// the retired shape method, so the receiver is captured instead and the
// selector call is kept for the finish pass, which rewrites it to the
// instance with the receiver first. The ejected text renders the same
// shape: an instance call of the captured operands.
func (fc *funcLower) groupCaptureMethodCall(pos syntax.Pos, call *syntax.CallExpr, mc ctMethodCallee) ([]syntax.Stmt, string, int) {
	fl := fc.fl
	info := fl.pkg.info
	recv := mc.recv
	recvTemp := fc.nextFun()
	rspan := fl.ctMethodRecvSpan(call, mc)
	callEnd := fl.callBodySpan(call).end
	methods := ctMethodSiteNames(info)
	sites := fl.ctMethodSites(methods, cfParents(fl.file))
	ctx := cfCtx{buf: fl.srcMap, starts: fl.start}
	// A value-receiver method copies its receiver when the go statement
	// runs, so the capture copies a pointer receiver at the parent: a
	// later mutation must not leak into the goroutine. A pointer method
	// on an addressable value captures the address at the parent:
	// capturing the value and taking the address of the temporary would
	// mutate a copy instead of the caller's variable. A promoted
	// receiver captures the embedded field that declares the method,
	// not a copy of the wrapper the finish pass would project inside
	// the goroutine. Take the receiver kind from the instance
	// signature against the checked receiver type.
	recvType := info.TypeOf(recv)
	bindRecv := syntax.Expr(recv)
	bindType := recvType
	var projFields []string
	operandSuffix := ""
	if fields, eff, ok := ctGroupRecvFields(recvType, mc.sel, info, mc.origin); ok {
		r := syntax.Expr(recv)
		for _, f := range fields {
			r = selOf(recv.Pos(), r, f)
		}
		bindRecv = r
		bindType = eff
		projFields = fields
		operandSuffix = "." + strings.Join(fields, ".")
	}
	adjust := 0
	if rec := ctInstByID(info, mc.id); rec != nil && rec.Sig != nil && rec.Sig.Params().Len() > 0 && bindType != nil {
		adjust = ctMethodRecvAdjust(rec.Sig.Params().At(0).Type(), bindType)
	}
	bindPrefix := ""
	switch {
	case adjust < 0:
		bindPrefix = "*"
		if ptr, ok := types2.Unalias(bindType).(*types2.Pointer); ok {
			bindType = types2.Unalias(ptr.Elem())
		}
	case adjust > 0:
		// Anything but an addressable projection keeps today's shape,
		// so the checker reports the invalid call instead of the
		// lowering minting an untakable address. A projection step
		// through a pointer stays addressable even when the receiver
		// itself is a call result.
		if ctGroupProjAddressable(info, recv, recvType, projFields) {
			bindPrefix = "&"
			bindType = types2.NewPointer(bindType)
		}
	}
	var native []syntax.Stmt
	var text strings.Builder
	if bindPrefix != "" || operandSuffix != "" {
		// The moved copy would spell the bare receiver, so bind the
		// adjusted projection explicitly: the temporary replaces the
		// receiver range with the captured value in the ejected text.
		bindRHS := bindRecv
		if bindPrefix == "*" {
			bindRHS = at(&syntax.Operation{Op: syntax.Mul, X: bindRecv}, bindRecv.Pos())
		} else if bindPrefix == "&" {
			bindRHS = addrOf(bindRecv.Pos(), bindRecv)
		}
		fl.add(rspan.start, rspan.end, recvTemp)
		head, tail := fl.drainBoundaries(rspan)
		text.WriteString(recvTemp + " := " + head.s + bindPrefix + fl.ejectMethodOperand(recv, sites, ctx) + operandSuffix + tail.s + "; ")
		native = append(native, defineOf(pos, []syntax.Expr{nameOf(syntax.StartPos(recv), recvTemp)}, []syntax.Expr{bindRHS}))
	} else {
		mark := fl.moveRegion(rspan, recvTemp)
		head, tail := fl.drainBoundaries(rspan)
		stmts, stmtText := fc.groupBind(pos, groupOperand{expr: recv, span: rspan, names: []string{recvTemp}}, cat(head, gen(mark), tail).s)
		native = append(native, stmts...)
		text.WriteString(stmtText)
	}
	scanForLiterals(fl, recv)
	mc.sel.X = nameOf(syntax.StartPos(recv), recvTemp)
	lparen := fl.off(call.Pos())
	split, ok := splitCall(fl.src, lparen)
	if !ok || len(split.args) != len(call.ArgList) {
		base.Fatalf("logos: cannot split the operands of the group call at %s", call.Pos().String())
	}
	args := fc.groupCallArgs(call, split)
	var list []syntax.Expr
	var rendered []string
	for _, op := range args {
		list = append(list, groupUses(op)...)
		if len(op.names) == 0 {
			for _, u := range groupUses(op) {
				rendered = append(rendered, fl.ejectMethodOperand(u, sites, ctx))
			}
			continue
		}
		mark := fl.moveRegion(op.span, strings.Join(op.names, ", "))
		head, tail := fl.drainBoundaries(op.span)
		stmts, stmtText := fc.groupBind(pos, op, cat(head, gen(mark), tail).s)
		native = append(native, stmts...)
		text.WriteString(stmtText)
		scanForLiterals(fl, op.expr)
		rendered = append(rendered, op.names...)
	}
	call.ArgList = list
	eject := fl.pkg.ctEjectNames()[mc.id]
	site := &ctMethodSite{call: call, sel: mc.sel, id: mc.id}
	// The capture above already bound the embedded field that declares
	// the method, so the receiver must not project the promotion path a
	// second time; only any remaining receiver adjustment still applies.
	recvText, _ := fl.ejectMethodRecv(site, recvTemp, bindType, operandSuffix != "")
	var b strings.Builder
	b.WriteString(eject)
	b.WriteByte('(')
	b.WriteString(recvText)
	for _, arg := range rendered {
		b.WriteString(", ")
		b.WriteString(arg)
	}
	if call.HasDots {
		b.WriteString("...")
	}
	b.WriteByte(')')
	fl.add(rspan.start, callEnd, b.String())
	fl.markEjectSite(mc.sel.Sel)
	fl.changed = true
	return native, text.String(), rspan.start
}

func groupUses(op groupOperand) []syntax.Expr {
	if len(op.names) == 0 {
		return syntax.UnpackListExpr(op.expr)
	}
	uses := make([]syntax.Expr, len(op.names))
	for i, name := range op.names {
		uses[i] = nameOf(syntax.StartPos(op.expr), name)
	}
	return uses
}

func (fc *funcLower) groupOperands(call *syntax.CallExpr) (groupOperand, []groupOperand) {
	fl := fc.fl
	src := fl.src
	lparen := fl.off(call.Pos())
	split, ok := splitCall(src, lparen)
	if !ok || len(split.args) != len(call.ArgList) {
		if ok && len(call.ArgList) == 0 {
			return groupOperand{expr: call.Fun}, nil
		}
		base.Fatalf("logos: cannot split the operands of the group call at %s", call.Pos().String())
	}
	start := fl.off(leftmostOf(call.Fun))
	fun := groupOperand{expr: call.Fun, span: fl.groupOperandSpan(call.Fun, span{start: start, end: lastTokenEnd(src, start, lparen)})}
	if !isBuiltinExpr(fc, call.Fun) && !fc.groupStaticFunc(call.Fun) {
		fun.names = []string{fc.nextFun()}
	}
	args := fc.groupCallArgs(call, split)
	return fun, args
}

// groupCallArgs computes one operand per call argument with the group's
// capture rules: static and constant arguments stay inline, multi-result
// arguments keep their own declaration, and the rest are bound to
// temporaries in the parent.
func (fc *funcLower) groupCallArgs(call *syntax.CallExpr, split callSplit) []groupOperand {
	fl := fc.fl
	src := fl.src
	args := make([]groupOperand, len(call.ArgList))
	for i, raw := range call.ArgList {
		arg := groupOperand{expr: raw, span: fl.groupOperandSpan(raw, trimSpan(src, split.args[i]))}
		switch kind := argKind(fc, raw); {
		case kind == argInline || fc.groupStaticFunc(raw):
		case kind == argMulti:
			arg.names = fc.multiNames(raw)
		default:
			arg.names = []string{fc.nextArg()}
			arg.decl = fc.groupDeclaredType(raw)
		}
		args[i] = arg
	}
	return args
}
func (fl *fileLower) groupOperandSpan(e syntax.Expr, source span) span {
	if ws, ok := fl.wrapSpan[syntax.Unparen(e)]; ok {
		return ws
	}
	return source
}

func (fc *funcLower) groupStaticFunc(e syntax.Expr) bool {
	info := fc.fl.pkg.info
	switch n := syntax.Unparen(e).(type) {
	case *syntax.Name:
		_, ok := info.ObjectOf(n).(*types2.Func)
		return ok
	case *syntax.SelectorExpr:
		if _, selected := info.Selections[n]; selected {
			return false
		}
		_, ok := info.ObjectOf(n.Sel).(*types2.Func)
		return ok
	case *syntax.IndexExpr:
		return fc.groupStaticFunc(n.X)
	}
	return false
}

func (fc *funcLower) groupDeclaredType(raw syntax.Expr) types2.Type {
	info := fc.fl.pkg.info
	typ := info.TypeOf(raw)
	if typ == nil {
		return nil
	}
	op, ok := syntax.Unparen(raw).(*syntax.Operation)
	if !ok {
		return nil
	}
	var natural types2.Type
	switch {
	case op.Y == nil && op.Op == syntax.Not:
		natural = types2.Typ[types2.UntypedBool]
	case op.Y != nil && (op.Op == syntax.Eql || op.Op == syntax.Neq || op.Op == syntax.Lss ||
		op.Op == syntax.Leq || op.Op == syntax.Gtr || op.Op == syntax.Geq ||
		op.Op == syntax.AndAnd || op.Op == syntax.OrOr):
		natural = types2.Typ[types2.UntypedBool]
	case op.Y != nil && (op.Op == syntax.Shl || op.Op == syntax.Shr):
		if _, constant := typeConst(info, op.X); !constant {
			return nil
		}
		natural = types2.Typ[types2.UntypedInt]
	default:
		return nil
	}
	if types2.Identical(types2.Default(typ), types2.Default(natural)) {
		return nil
	}
	return typ
}

func (fc *funcLower) groupBind(pos syntax.Pos, op groupOperand, mark string) ([]syntax.Stmt, string) {
	list := strings.Join(op.names, ", ")
	lhs := make([]syntax.Expr, len(op.names))
	for i, name := range op.names {
		lhs[i] = nameOf(pos, name)
	}
	if op.decl != nil {
		if typ, spelled, ok := fc.fl.spellTypeBoth(op.decl, pos); ok {
			native := []syntax.Stmt{
				typedVarDecl(pos, nameOf(pos, op.names[0]), typ),
				assignOf(pos, lhs, []syntax.Expr{op.expr}),
			}
			return native, "var " + list + " " + spelled + "; " + list + " = " + mark + "; "
		}
	}
	return []syntax.Stmt{defineOf(pos, lhs, []syntax.Expr{op.expr})}, list + " := " + mark + "; "
}
