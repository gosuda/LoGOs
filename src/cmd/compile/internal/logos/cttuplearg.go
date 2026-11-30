// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"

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
func ctGroupPathHasPointer(recvType types2.Type, fields []string) bool {
	curTyp := recvType
	for _, f := range fields {
		curUn := types2.Unalias(curTyp)
		if _, ok := curUn.(*types2.Pointer); ok {
			return true
		}
		if named, ok := curUn.(*types2.Named); ok {
			curUn = named.Underlying()
		}
		st, ok := curUn.(*types2.Struct)
		if !ok {
			return false
		}
		next := curTyp
		found := false
		for i := 0; i < st.NumFields(); i++ {
			if st.Field(i).Name() == f {
				next = st.Field(i).Type()
				found = true
				break
			}
		}
		if !found {
			return false
		}
		curTyp = next
	}
	if _, ok := types2.Unalias(curTyp).(*types2.Pointer); ok {
		return true
	}
	return false
}

// ctGroupProjAddressable reports whether the promoted projection of recv
// through fields can take &: a step through a pointer stays addressable
// through the implicit dereference even when the pointer-producing
// operand is not, and a pointer effective receiver already holds the
// address the pointer method needs, so only a pure value path falls
// back to the addressability of recv itself.
func ctGroupProjAddressable(info *types2.Info, recv syntax.Expr, recvType types2.Type, fields []string) bool {
	curTyp := recvType
	resolved := true
	for _, f := range fields {
		curUn := types2.Unalias(curTyp)
		if _, ok := curUn.(*types2.Pointer); ok {
			return true
		}
		if named, ok := curUn.(*types2.Named); ok {
			curUn = named.Underlying()
		}
		st, ok := curUn.(*types2.Struct)
		if !ok {
			resolved = false
			break
		}
		next := curTyp
		found := false
		for i := 0; i < st.NumFields(); i++ {
			if st.Field(i).Name() == f {
				next = st.Field(i).Type()
				found = true
				break
			}
		}
		if !found {
			resolved = false
			break
		}
		curTyp = next
	}
	if resolved {
		if _, ok := types2.Unalias(curTyp).(*types2.Pointer); ok {
			return true
		}
	}
	return ctTupleAddressable(info, recv)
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
	info := fl.pkg.info
	var sites []*ctTupleCall
	syntax.Inspect(fl.file, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			if site, ok := ctTupleSiteOf(info, call); ok {
				sites = append(sites, site)
			}
		}
		return true
	})
	for _, site := range sites {
		// Outermost first: an outer site moves a whole inner call into a
		// temporary, and rebuilding the parents below anchors the inner
		// site at that temporary statement, preserving source order.
		ctTupleRewrite(site, info, cfParents(fl.file), fl.cswName, fl.ctTupleSpellLowered, func() { fl.changed = true })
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
	native, _, ok := fl.spellLoweredBoth(t, pos)
	if !ok || fl.needRT != needRT || len(fl.getGenImports().order) != imports {
		return nil, false
	}
	return native, true
}

// desugarCtTupleBody expands tuple-argument comptime-method calls in one
// reduced instance declaration and its helpers before the fresh check
// types them. Detection runs on the reducer's facts; the fresh check then
// assigns site keys to the plain calls as usual.
func desugarCtTupleBody(fl *fileLower, info *types2.Info, mint *ctTupleNamer, roots ...syntax.Node) {
	spell := func(pos syntax.Pos, t types2.Type) (syntax.Expr, bool) {
		return fl.ctTypeExpr(pos, t), true
	}
	var sites []*ctTupleCall
	for _, root := range roots {
		syntax.Inspect(root, func(n syntax.Node) bool {
			if call, ok := n.(*syntax.CallExpr); ok {
				if site, ok := ctTupleSiteOf(info, call); ok {
					sites = append(sites, site)
				}
			}
			return true
		})
	}
	for _, site := range sites {
		merged := make(map[syntax.Node]syntax.Node)
		for _, root := range roots {
			for k, v := range cfParents(root) {
				merged[k] = v
			}
		}
		ctTupleRewrite(site, info, merged, mint.next, spell, nil)
	}
}

// ctTupleRewrite rewrites one site into statement temporaries: the receiver,
// every argument before the tuple, then the tuple itself, then the outer
// call with the temporaries. fresh mints temporary names; spell renders one
// call result type for the recheck; changed, when non-nil, records that the
// tree changed. A site the enclosing statement evaluates conditionally,
// repeatedly, or not at all wraps into an immediately invoked function at
// the call site instead, which keeps the expansion inside its original
// evaluation context. A go or defer statement directly under a label keeps
// the temporaries in a block under the label instead: wrapping would delay
// operand evaluation until the goroutine runs or the function returns,
// while hoisting ahead of the label would evaluate once across gotos.
func ctTupleRewrite(site *ctTupleCall, info *types2.Info, parents map[syntax.Node]syntax.Node, fresh func(string) string, spell func(syntax.Pos, types2.Type) (syntax.Expr, bool), changed func()) bool {
	list, idx, wrap, lab := ctTuplePlace(site.call, parents)
	if lab != nil {
		// The operands of go and defer evaluate when the statement
		// executes, so the temporaries join the label target in a
		// block ahead of the statement itself.
		pos, temps := ctTupleBindTemps(site, fresh)
		stmt := lab.Stmt
		if b, ok := stmt.(*syntax.BlockStmt); ok && len(b.List) > 0 {
			// A previous site under the same label already opened
			// the block: insert ahead of the statement so the
			// temporaries keep source order.
			last := b.List[len(b.List)-1]
			next := make([]syntax.Stmt, 0, len(b.List)+len(temps))
			next = append(next, b.List[:len(b.List)-1]...)
			next = append(next, temps...)
			next = append(next, last)
			b.List = next
		} else {
			lab.Stmt = blockOf(pos, append(temps, stmt))
		}
		if changed != nil {
			changed()
		}
		return true
	}
	if !wrap {
		if list == nil {
			return false
		}
		_, temps := ctTupleBindTemps(site, fresh)
		// The temporaries evaluate immediately before the statement, which
		// is also when a go or defer statement captures its operands, so
		// every slot shares the one insertion.
		old := len(*list)
		*list = append(*list, make([]syntax.Stmt, len(temps))...)
		copy((*list)[idx+len(temps):], (*list)[idx:old])
		copy((*list)[idx:], temps)
		if changed != nil {
			changed()
		}
		return true
	}
	return ctTupleWrap(site, info, fresh, spell, changed)
}

// ctTupleBindTemps binds the receiver, every argument before the tuple, and
// the tuple results to fresh temporaries in evaluation order, and rewrites
// the call to take the temporaries. The tree keeps the selector form so
// the finish pass still recognizes the site.
func ctTupleBindTemps(site *ctTupleCall, fresh func(string) string) (syntax.Pos, []syntax.Stmt) {
	pos := site.call.Pos()
	recvName := nameOf(pos, fresh("mtuprecv"))
	recvRHS := site.recv
	if site.recvAddr {
		recvRHS = addrOf(pos, site.recv)
	}
	temps := []syntax.Stmt{defineOf(pos, []syntax.Expr{recvName}, []syntax.Expr{recvRHS})}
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
	return pos, temps
}

// ctTupleTrivialFun reports whether evaluating the function operand of a
// call has no observable order effects ahead of the call arguments: a plain
// name, a parenthesized trivial function, or a selection on a trivial base.
// Anything computed (another call, an index, a literal) may carry effects,
// so the caller keeps the expansion at the call site instead.
func ctTupleTrivialFun(fun syntax.Expr) bool {
	switch fun := syntax.Unparen(fun).(type) {
	case *syntax.Name:
		return true
	case *syntax.SelectorExpr:
		return ctTupleTrivialFun(fun.X)
	default:
		return false
	}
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

// ctTuplePlace finds where the expansion of call belongs: a statement
// list holding the statement the temporaries precede, a label whose target
// takes the temporaries in a block, or an in-place wrap when hoisting
// would leave the call's evaluation context. A go or defer statement
// counts as an ordinary statement: its operands evaluate when
// it executes, so the temporaries go right before it. A go or defer
// statement directly under a label reports the label instead: wrapping
// would delay operand evaluation until the goroutine runs or the
// function returns, while hoisting ahead of the label would evaluate
// once across gotos. The right operand
// of && and ||, a select communication, a switch case expression, and a
// loop condition or post statement evaluate conditionally or repeatedly,
// so the expansion wraps at the call site instead of hoisting before the
// statement. Hoisting is also wrong when an enclosing operand evaluates
// first: a later call argument, the value of a send, or any other
// non-first element would run after something the hoisted temporaries
// jump ahead of, so those sites wrap too. An if condition or switch tag
// evaluates inside the scope of its initializer, so a call there wraps
// instead of landing ahead of the statement where those names are out of
// scope. Package-level declarations and detached trees hold no statement
// and wrap too.
func ctTuplePlace(call *syntax.CallExpr, parents map[syntax.Node]syntax.Node) (list *[]syntax.Stmt, idx int, wrap bool, lab *syntax.LabeledStmt) {
	node := syntax.Node(call)
	conditional := false
	for {
		p, found := parents[node]
		if !found {
			return nil, 0, true, nil
		}
		switch p := p.(type) {
		case *syntax.BlockStmt:
			for i, s := range p.List {
				if syntax.Node(s) == node {
					if conditional {
						return nil, 0, true, nil
					}
					return &p.List, i, false, nil
				}
			}
			return nil, 0, false, nil
		case *syntax.CaseClause:
			for i, s := range p.Body {
				if syntax.Node(s) == node {
					if conditional {
						return nil, 0, true, nil
					}
					return &p.Body, i, false, nil
				}
			}
			return nil, 0, true, nil
		case *syntax.CommClause:
			for i, s := range p.Body {
				if syntax.Node(s) == node {
					if conditional {
						return nil, 0, true, nil
					}
					return &p.Body, i, false, nil
				}
			}
			return nil, 0, true, nil
		case *syntax.CallExpr:
			if syntax.Node(p.Fun) == node {
				node = p
				continue
			}
			at := -1
			for i, arg := range p.ArgList {
				if syntax.Node(arg) == node {
					at = i
					break
				}
			}
			if at != 0 || !ctTupleTrivialFun(p.Fun) {
				// A later argument evaluates after every earlier
				// one, and a computed function value evaluates
				// before them all: hoisting the temporaries ahead
				// of the statement would reorder those effects.
				return nil, 0, true, nil
			}
			node = p
		case *syntax.Operation:
			if p.Y != nil && syntax.Node(p.Y) == node {
				if p.Op != syntax.AndAnd && p.Op != syntax.OrOr {
					// The left operand evaluates first.
					return nil, 0, true, nil
				}
				conditional = true
			}
			node = p
		case *syntax.ListExpr:
			at := -1
			for i, e := range p.ElemList {
				if syntax.Node(e) == node {
					at = i
					break
				}
			}
			if at != 0 {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.IndexExpr:
			if syntax.Node(p.X) != node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.SliceExpr:
			if syntax.Node(p.X) != node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.SelectorExpr:
			node = p
		case *syntax.ParenExpr:
			node = p
		case *syntax.AssertExpr:
			node = p
		case *syntax.KeyValueExpr:
			if p.Value != nil && syntax.Node(p.Value) == node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.CompositeLit:
			at := -1
			for i, e := range p.ElemList {
				if syntax.Node(e) == node {
					at = i
					break
				}
			}
			if at != 0 {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.SendStmt:
			if p.Chan != nil && syntax.Node(p.Chan) == node {
				node = p
				continue
			}
			// The channel evaluates before the value.
			return nil, 0, true, nil
		case *syntax.AssignStmt:
			if p.Rhs != nil && syntax.Node(p.Rhs) == node {
				if !ctTupleTrivial(p.Lhs) {
					return nil, 0, true, nil
				}
				node = p
				continue
			}
			return nil, 0, true, nil
		case *syntax.ReturnStmt:
			if p.Results == nil || syntax.Node(p.Results) != node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.ExprStmt:
			if syntax.Node(p.X) != node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.DeclStmt:
			at := -1
			for i, d := range p.DeclList {
				if syntax.Node(d) == node {
					at = i
					break
				}
			}
			if at != 0 {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.VarDecl:
			if p.Values == nil || syntax.Node(p.Values) != node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.ConstDecl:
			if p.Values == nil || syntax.Node(p.Values) != node {
				return nil, 0, true, nil
			}
			node = p
		case *syntax.IfStmt:
			if p.Init != nil && syntax.Node(p.Init) == node {
				node = p
				continue
			}
			if p.Cond != nil && syntax.Node(p.Cond) == node {
				if p.Init != nil {
					// The temporaries would land ahead of the
					// if, outside the scope of its initializer.
					return nil, 0, true, nil
				}
				node = p
				continue
			}
			return nil, 0, true, nil
		case *syntax.SwitchStmt:
			if p.Init != nil && syntax.Node(p.Init) == node {
				node = p
				continue
			}
			if p.Tag != nil && syntax.Node(p.Tag) == node {
				if p.Init != nil {
					return nil, 0, true, nil
				}
				if _, ok := syntax.Unparen(p.Tag).(*syntax.TypeSwitchGuard); ok {
					return nil, 0, true, nil
				}
				node = p
				continue
			}
			return nil, 0, true, nil
		case *syntax.ForStmt:
			if p.Init != nil && syntax.Node(p.Init) == node {
				node = p
				continue
			}
			return nil, 0, true, nil
		case *syntax.LabeledStmt:
			// A label is a jump target: temporaries hoisted ahead of it
			// evaluate once, while a goto back to the label must evaluate
			// the call again. Expand in place instead, except for a go
			// or defer statement directly under the label outside any
			// conditional: wrapping would delay operand evaluation until
			// the goroutine runs or the function returns, so the caller
			// hoists the temporaries into a block under the label.
			if !conditional {
				if cs, ok := node.(*syntax.CallStmt); ok && (cs.Tok == syntax.Go || cs.Tok == syntax.Defer) {
					return nil, 0, false, p
				}
			}
			return nil, 0, true, nil
		case *syntax.Field:
			// A call in a field holds a default value, which evaluates
			// per call rather than with the enclosing statement.
			conditional = true
			node = p
		default:
			node = p
		}
	}
}

// ctTupleWrapMovesRecover reports whether expanding site into an
// immediately invoked function would move a direct recover call out of
// its deferred function. The receiver, every argument before the tuple,
// and the tuple itself all bind inside the closure, so a recover in any
// of them stops being direct.
func ctTupleWrapMovesRecover(site *ctTupleCall, info *types2.Info) bool {
	moved := make([]syntax.Expr, 0, len(site.pre)+2)
	moved = append(moved, site.recv)
	moved = append(moved, site.pre...)
	moved = append(moved, site.tup)
	for _, e := range moved {
		if e != nil && ctExprHasDirectRecover(e, info) {
			return true
		}
	}
	return false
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
		if _, ok := n.(*syntax.FuncLit); ok {
			return false
		}
		call, ok := n.(*syntax.CallExpr)
		if !ok {
			return true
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

// ctTupleWrap expands one site into an immediately invoked function at the
// call site: the receiver, every argument before the tuple, and the tuple
// results bind inside the closure in evaluation order, and the closure
// returns the rewritten call, or evaluates it as an expression statement
// for a void call. The tree keeps the selector form inside the closure so
// the finish pass still recognizes the site; spell renders one call result
// type at a time for the recheck. A result with no spelling keeps today's
// shape so the backend reports the call as before.
func ctTupleWrap(site *ctTupleCall, info *types2.Info, fresh func(string) string, spell func(syntax.Pos, types2.Type) (syntax.Expr, bool), changed func()) bool {
	// Moving the operands into the closure moves a direct recover call
	// out of its deferred function, so it returns nil and the panic
	// escapes instead of stopping. Keep today's shape so the backend
	// reports the call instead of miscompiling the recovery.
	if ctTupleWrapMovesRecover(site, info) {
		return false
	}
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
	recvName := nameOf(pos, fresh("mtuprecv"))
	recvRHS := site.recv
	if site.recvAddr {
		recvRHS = addrOf(pos, site.recv)
	}
	temps := []syntax.Stmt{defineOf(pos, []syntax.Expr{recvName}, []syntax.Expr{recvRHS})}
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
	cpy := *site.call
	inner := &cpy
	if site.methodExpr {
		inner.ArgList = newArgs
	} else {
		// The call is still a method call until the finish pass
		// prepends the receiver, so the receiver stays in the
		// selector and only the plain arguments carry over.
		site.sel.X = recvName
		inner.ArgList = newArgs[1:]
	}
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
	if changed != nil {
		changed()
	}
	return true
}
