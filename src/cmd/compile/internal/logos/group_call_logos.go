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

func ctGoMethodRenderable(fl *fileLower, call *syntax.CallExpr) (ctMethodCallee, bool) {
	mc, ok := ctMethodCalleeOf(fl.pkg.info, call)
	if !ok || mc.id == "" || mc.methodExpr || fl.groupNodesHaveRecv(mc.recv) {
		return ctMethodCallee{}, false
	}
	return mc, true
}

func ctWalkerGoMethod(fl *fileLower, call *syntax.CallExpr) (ctMethodCallee, bool) {
	mc, ok := ctMethodCalleeOf(fl.pkg.info, call)
	if !ok || mc.methodExpr || fl.groupNodesHaveRecv(mc.recv) {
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
// embedded field path that declares the method: the checked fields from the
// wrapper to the effective receiver, and the effective receiver type. It
// reports false when the call is not promoted, so callers use the
// receiver as written.
func ctGroupRecvFields(recvType types2.Type, sel *syntax.SelectorExpr, info *types2.Info, origin *types2.Func) (fields []*types2.Var, eff types2.Type, ok bool) {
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
		fields = append(fields, st.Field(fi))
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

func (fl *fileLower) ctMethodRecvSpan(call *syntax.CallExpr, mc ctMethodCallee) span {
	if captured, ok := fl.wrapSpan[mc.recv]; ok {
		return captured
	}
	probe := *call
	probe.Fun = mc.sel
	return fl.receiverSpan(&probe)
}

func (fc *funcLower) groupCapture(pos syntax.Pos, call *syntax.CallExpr) ([]syntax.Stmt, string, int) {
	fl := fc.fl
	if w, ok := fl.optDeferGoPend[call]; ok {
		pre, text := fc.captureOptArgs(call, w.argsBound)
		text += keepComments(fl.src, fl.off(pos), fl.off(w.head), "")
		return pre, text, fl.off(w.head)
	}
	prefixes := fl.takeTuplePrefixes(call)
	if mc, ok := ctGoMethodRenderable(fl, call); ok {
		return fc.groupCaptureMethodCall(pos, call, mc, prefixes)
	}
	start := fl.callBodySpan(call).start
	fun, args := fc.groupOperands(call)
	var native []syntax.Stmt
	var text strings.Builder
	var list []syntax.Expr
	for i, op := range append([]groupOperand{fun}, args...) {
		text.WriteString(prefixes.at(i))
		list = append(list, groupUses(op)...)
		if len(op.names) == 0 {
			continue
		}
		stmts, stmtText := fc.groupBind(pos, op)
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
func (fc *funcLower) groupCaptureMethodCall(pos syntax.Pos, call *syntax.CallExpr, mc ctMethodCallee, prefixes ctTuplePrefixes) ([]syntax.Stmt, string, int) {
	fl := fc.fl
	info := fl.pkg.info
	recv := mc.recv
	recvTemp := fc.nextFun()
	rspan := fl.ctMethodRecvSpan(call, mc)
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
	var projFields []*types2.Var
	operandSuffix := ""
	if fields, eff, ok := ctGroupRecvFields(recvType, mc.sel, info, mc.origin); ok {
		r := syntax.Expr(recv)
		for _, f := range fields {
			r = selOf(recv.Pos(), r, f.Name())
		}
		bindRecv = r
		bindType = eff
		projFields = fields
		operandSuffix = fl.ejectMethodPath(mc.sel, fields)
	}
	adjust := 0
	if rec := ctInstByID(info, mc.id); rec != nil && rec.Sig != nil && rec.Sig.Params().Len() > 0 && bindType != nil {
		adjust = ctMethodRecvAdjust(rec.Sig.Params().At(0).Type(), bindType)
	}
	bindPrefix := ""
	switch {
	case adjust < 0:
		bindPrefix = "*"
		bindRecv = at(&syntax.Operation{Op: syntax.Mul, X: bindRecv}, bindRecv.Pos())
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
			bindRecv = addrOf(bindRecv.Pos(), bindRecv)
			bindType = types2.NewPointer(bindType)
		}
	}
	recvCopy := fl.copyRegion(rspan)
	head, tail := fl.drainBoundaries(rspan)
	native := []syntax.Stmt{defineOf(pos, []syntax.Expr{nameOf(syntax.StartPos(recv), recvTemp)}, []syntax.Expr{bindRecv})}
	var text strings.Builder
	text.WriteString(prefixes.at(0))
	text.WriteString(recvTemp + " := " + bindPrefix + head.s + recvCopy + tail.s + operandSuffix + "; ")
	scanForLiterals(fl, recv)
	mc.sel.X = nameOf(syntax.StartPos(recv), recvTemp)
	lparen := fl.off(call.Pos())
	split, ok := splitCall(fl.src, lparen)
	if !ok || len(split.args) != len(call.ArgList) {
		base.Fatalf("logos: cannot split the operands of the group call at %s", call.Pos().String())
	}
	var list []syntax.Expr
	for i, op := range fc.groupCallArgs(call, split) {
		text.WriteString(prefixes.at(i + 1))
		list = append(list, groupUses(op)...)
		if len(op.names) == 0 {
			continue
		}
		stmts, stmtText := fc.groupBind(pos, op)
		native = append(native, stmts...)
		text.WriteString(stmtText)
		scanForLiterals(fl, op.expr)
	}
	call.ArgList = list
	eject := fl.ejectInstanceName(mc.id, call.Pos())
	site := &ctMethodSite{call: call, sel: mc.sel, id: mc.id}
	recvText, _ := fl.ejectMethodRecv(site, recvTemp, bindType, operandSuffix != "")
	headComments := leftoverComments(fl, span{fl.off(pos), lparen}, []span{rspan})
	instanceHead := cat(gen(eject+"("), headComments, gen(recvText+", "))
	fl.addT(rspan.start, lparen+1, instanceHead)
	fl.markEjectSite(mc.sel.Sel)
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

func (fc *funcLower) groupBind(pos syntax.Pos, op groupOperand) ([]syntax.Stmt, string) {
	list := strings.Join(op.names, ", ")
	mark := fc.fl.moveRegion(op.span, list)
	head, tail := fc.fl.drainBoundaries(op.span)
	rhs := head.s + mark + tail.s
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
			return native, "var " + list + " " + spelled + "; " + list + " = " + rhs + "; "
		}
	}
	return []syntax.Stmt{defineOf(pos, lhs, []syntax.Expr{op.expr})}, list + " := " + rhs + "; "
}
