// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
	"cmd/internal/obj"
)

func isMethodsIteratorBody(fn *ir.Func) bool {
	if sym := fn.Sym(); sym != nil {
		name := obj.TrimInlineHash(types.ReflectSymName(sym))
		if strings.HasPrefix(name, "(*rtype).Methods.func") || strings.HasPrefix(name, "Value.Methods.func") {
			return true
		}
	}
	parent := fn.ClosureParent
	if parent == nil {
		return false
	}
	switch types.ReflectSymName(parent.Sym()) {
	case "(*rtype).Methods", "Value.Methods":
		return true
	}
	return false
}

func isMethodsForwarder(fn *ir.Func) bool {
	if fn == nil || fn.Sym() == nil {
		return false
	}
	r := fn.Type().Recv()
	return fn.Wrapper() && r != nil && !r.Type.IsInterface() && strings.HasSuffix(fn.Sym().Name, ".Methods")
}

func callsMethodsIterator(t *types.Type) bool {
	return t.Kind() == types.TFUNC && (isMethodsIterator(t) || t.NumResults() == 1 && isMethodsIterator(t.Result(0).Type))
}

func isMethodsIterator(t *types.Type) bool {
	if t.Kind() != types.TFUNC || t.NumParams() != 1 || t.NumResults() != 0 {
		return false
	}
	yield := t.Param(0).Type
	if yield.Kind() != types.TFUNC || yield.NumResults() != 1 || yield.Result(0).Type.Kind() != types.TBOOL {
		return false
	}
	switch yield.NumParams() {
	case 2:
		if s := yield.Param(1).Type.Sym(); s == nil || types.ReflectSymName(s) != "Value" {
			return false
		}
	case 1:
	default:
		return false
	}
	s := yield.Param(0).Type.Sym()
	return s != nil && types.ReflectSymName(s) == "Method"
}

func unrelatedMethodsLookup(call *ir.CallExpr, dot *ir.SelectorExpr) bool {
	if dot.Op() != ir.OMETHEXPR {
		return false
	}
	if sym := dot.X.Type().Sym(); sym == nil || types.ReflectSymName(sym) != "Value" {
		return false
	}
	typ := valueOfConcreteType(valueOfArgument(call.Args[0], call))
	if typ == nil || typ.IsInterface() || typ.HasShape() {
		return false
	}
	mt := types.ReceiverBaseType(typ)
	if mt == nil {
		return false
	}
	typecheck.CalcMethods(mt)
	for _, m := range mt.AllMethods() {
		if m.Sym == nil || !m.IsMethod() || !types.IsMethodApplicable(typ, m) {
			continue
		}
		if m.Sym.Name == "Methods" {
			return !callsMethodsIterator(m.Type)
		}
	}
	return false
}

func valueOfConcreteType(arg ir.Node) *types.Type {
	if arg == nil {
		return nil
	}
	switch arg.Op() {
	case ir.OCONVIFACE:
		return arg.(*ir.ConvExpr).X.Type()
	case ir.OMAKEFACE:
		addr, ok := arg.(*ir.BinaryExpr).X.(*ir.AddrExpr)
		if !ok {
			return nil
		}
		sym, ok := addr.X.(*ir.LinksymOffsetExpr)
		if !ok || sym.Linksym.TypeInfo() == nil {
			return nil
		}
		return sym.Linksym.TypeInfo().Type.(*types.Type)
	}
	return nil
}

func valueOfArgument(expr ir.Node, lookup *ir.CallExpr) ir.Node {
	for depth := 0; depth <= 4; depth++ {
		switch recv := expr.(type) {
		case *ir.CallExpr:
			if isValueOfCall(recv) && len(recv.Args) == 1 {
				return recv.Args[0]
			}
			return nil
		case *ir.Name:
			if recv.Class == ir.PAUTO && recv.Pos().IsKnown() {
				if arg := inlinedValueOfArgument(recv); arg != nil {
					return arg
				}
			}
			if !ir.IsAutoTmp(recv) {
				return nil
			}
			expr = findAssignRHS(recv, lookup)
		default:
			return nil
		}
	}
	return nil
}

func inlinedValueOfArgument(recv *ir.Name) ir.Node {
	pos := base.Ctxt.PosTable.Pos(recv.Pos())
	if pos.Base() == nil {
		return nil
	}
	idx := pos.Base().InliningIndex()
	if idx < 0 || base.Ctxt.InlTree.InlinedFunction(idx).Name != "reflect.ValueOf" {
		return nil
	}
	for _, param := range ir.CurFunc.Dcl {
		if !param.InlFormal() || !param.Type().IsEmptyInterface() || base.Ctxt.PosTable.Pos(param.Pos()).Base().InliningIndex() != idx {
			continue
		}
		switch def := param.Defn.(type) {
		case *ir.AssignStmt:
			return def.Y
		case *ir.AssignListStmt:
			if len(def.Rhs) == 1 {
				return def.Rhs[0]
			}
		}
	}
	return nil
}

type recvClass int

const (
	recvUntraceable recvClass = iota
	recvIterator
	recvNonIterator
	recvLookup
)

func markReflectValueCall(n *ir.CallExpr) {
	if base.Ctxt.Pkgpath == "reflect" || isMethodsIteratorBody(ir.CurFunc) {
		return
	}
	dot, ok := n.Fun.(*ir.SelectorExpr)
	if !ok || dot.Op() != ir.OMETHEXPR || dot.Sel.Name != "Call" || dot.Selection == nil {
		return
	}
	t := dot.Selection.Type
	if t.NumParams() != 1 || t.NumResults() != 1 {
		return
	}
	isValSlice := func(tt *types.Type) bool {
		if tt.Kind() != types.TSLICE {
			return false
		}
		s := tt.Elem().Sym()
		return s != nil && types.ReflectSymName(s) == "Value"
	}
	if !isValSlice(t.Param(0).Type) || !isValSlice(t.Result(0).Type) {
		return
	}
	if len(n.Args) != 2 || n.Args[1].Op() == ir.ONIL {
		return
	}
	receiver := n.Args[0]
	switch classifyCallReceiver(receiver, n, 0) {
	case recvLookup, recvNonIterator:
		return
	default:
		ir.CurFunc.LSym.Set(obj.AttrReflectMethod, true)
	}
}

func classifyCallReceiver(expr ir.Node, call *ir.CallExpr, depth int) recvClass {
	if expr == nil || depth > 4 {
		return recvUntraceable
	}
	switch e := expr.(type) {
	case *ir.Name:
		if e.Class != ir.PAUTO || e.Addrtaken() || e.IsClosureVar() {
			return recvUntraceable
		}
		if rhs := findAssignRHS(e, call); rhs != nil {
			return classifyCallReceiver(rhs, call, depth+1)
		}
		if arg := valueOfArgument(e, call); arg != nil {
			return classifyValueOfArg(arg, call, depth+1)
		}
		return recvUntraceable
	case *ir.CallExpr:
		callee := e.Fun
		if dot, ok := callee.(*ir.SelectorExpr); ok && dot.Op() == ir.OMETHEXPR {
			callee = dot.FuncName()
		}
		if fn, ok := callee.(*ir.Name); ok && fn.Class == ir.PFUNC {
			switch types.ReflectSymName(fn.Sym()) {
			case "Value.Method", "Value.MethodByName":
				return recvLookup
			}
		}
		if isValueOfCall(e) && len(e.Args) == 1 {
			return classifyValueOfArg(e.Args[0], call, depth+1)
		}
		return recvUntraceable
	case *ir.ConvExpr:
		return classifyCallReceiver(e.X, call, depth+1)
	}
	return recvUntraceable
}

func classifyValueOfArg(arg ir.Node, call *ir.CallExpr, depth int) recvClass {
	if arg == nil || depth > 4 {
		return recvUntraceable
	}
	if isMethodsIterator(arg.Type()) {
		return recvIterator
	}
	if arg.Type().Kind() == types.TFUNC {
		return recvNonIterator
	}
	if arg.Type().Kind() != types.TINTER {
		return recvNonIterator
	}
	if ct := valueOfConcreteType(arg); ct != nil {
		if ct.Kind() == types.TFUNC && isMethodsIterator(ct) {
			return recvIterator
		}
		return recvNonIterator
	}
	if name, ok := arg.(*ir.Name); ok {
		if rhs := findAssignRHS(name, call); rhs != nil {
			return classifyValueOfArg(rhs, call, depth+1)
		}
		if inner := valueOfArgument(name, call); inner != nil {
			return classifyValueOfArg(inner, call, depth+1)
		}
	}
	return recvUntraceable
}

func isValueOfCall(call *ir.CallExpr) bool {
	fn, ok := call.Fun.(*ir.Name)
	return ok && fn.Class == ir.PFUNC && types.ReflectSymName(fn.Sym()) == "ValueOf"
}

func findAssignRHS(recv *ir.Name, before ir.Node) ir.Node {
	if ir.CurFunc == nil {
		return nil
	}
	var rhs, assign ir.Node
	count := 0
	ir.Any(ir.CurFunc, func(n ir.Node) bool {
		switch as := n.(type) {
		case *ir.AssignStmt:
			if as.X == recv {
				count++
				rhs = as.Y
				assign = as
			}
		case *ir.AssignListStmt:
			for i, l := range as.Lhs {
				if l == recv && i < len(as.Rhs) {
					count++
					rhs = as.Rhs[i]
					assign = as
				}
			}
		}
		return n == before
	})
	if count != 1 || assign == nil || !assignDominates(assign, before) || assignAfterTargetReaches(recv, before) {
		return nil
	}
	return rhs
}

// assignDominates reports whether executing assign is guaranteed before
// every execution of target. A single syntactic assignment does not
// imply this: it may sit in a branch that target does not pass through.
func assignDominates(assign, target ir.Node) bool {
	if ir.CurFunc == nil {
		return false
	}
	return dominatesInList(ir.CurFunc.Body, assign, target) && !gotoEntersBetween(assign, target)
}

// gotoEntersBetween reports whether a goto outside the traversal range
// between assign and target jumps to a label inside it. A forward jump
// of that kind bypasses assign; a backward one carries a later
// definition back to target. Jumps whose goto and label lie on the same
// side, such as inlined return jumps, cannot change the reaching
// definition. A goto whose label is not found is treated as entering.
func gotoEntersBetween(assign, target ir.Node) bool {
	type jump struct {
		at    int
		label *types.Sym
	}
	var gotos []jump
	labels := make(map[*types.Sym]int)
	idx, ai, ti := 0, -1, -1
	ir.Any(ir.CurFunc, func(n ir.Node) bool {
		switch n {
		case assign:
			ai = idx
		case target:
			ti = idx
		}
		switch s := n.(type) {
		case *ir.LabelStmt:
			labels[s.Label] = idx
		case *ir.BranchStmt:
			if s.Op() == ir.OGOTO {
				gotos = append(gotos, jump{idx, s.Label})
			}
		}
		idx++
		return false
	})
	between := func(i int) bool { return ai < i && i < ti }
	for _, g := range gotos {
		l, ok := labels[g.label]
		if !ok || between(l) && !between(g.at) {
			return true
		}
	}
	return false
}

func dominatesInList(list ir.Nodes, assign, target ir.Node) bool {
	ti := -1
	for i, stmt := range list {
		if containsNode(stmt, target) {
			ti = i
			break
		}
	}
	if ti < 0 {
		return false
	}
	for i := 0; i < ti; i++ {
		if list[i] == assign {
			return true
		}
	}
	return dominatesInNode(list[ti], assign, target)
}

func dominatesInNode(n ir.Node, assign, target ir.Node) bool {
	switch s := n.(type) {
	case *ir.BlockStmt:
		return dominatesInList(s.List, assign, target)
	case *ir.IfStmt:
		return dominatesInList(s.Body, assign, target) || dominatesInList(s.Else, assign, target)
	case *ir.ForStmt:
		return dominatesInList(s.Body, assign, target)
	case *ir.RangeStmt:
		return dominatesInList(s.Body, assign, target)
	case *ir.CaseClause:
		return dominatesInList(s.Body, assign, target)
	case *ir.CommClause:
		return dominatesInList(s.Body, assign, target)
	case *ir.SwitchStmt:
		if dominatesInList(s.Compiled, assign, target) {
			return true
		}
		for _, c := range s.Cases {
			if dominatesInList(c.Body, assign, target) {
				return true
			}
		}
	case *ir.SelectStmt:
		if dominatesInList(s.Compiled, assign, target) {
			return true
		}
		for _, c := range s.Cases {
			if dominatesInList(c.Body, assign, target) {
				return true
			}
		}
	}
	return false
}

// assignAfterTargetReaches reports whether an assignment to recv after
// target in traversal order sits inside a loop body that also contains
// target. Such an assignment executes after target on one iteration
// and reaches it on the next, so the counted assignment is not the
// reaching definition. Assignments after target outside any shared
// loop do not reach it and are ignored.
func assignAfterTargetReaches(recv *ir.Name, target ir.Node) bool {
	if ir.CurFunc == nil {
		return false
	}
	targetLoops := make(map[ir.Node]bool)
	loopsContaining(ir.CurFunc.Body, target, nil, targetLoops)
	if len(targetLoops) == 0 {
		return false
	}
	var postAssigns []ir.Node
	idx, targetIdx := 0, -1
	ir.Any(ir.CurFunc, func(n ir.Node) bool {
		if n == target {
			targetIdx = idx
		}
		if targetIdx >= 0 && idx > targetIdx {
			switch as := n.(type) {
			case *ir.AssignStmt:
				if as.X == recv {
					postAssigns = append(postAssigns, as)
				}
			case *ir.AssignListStmt:
				for i, l := range as.Lhs {
					if l == recv && i < len(as.Rhs) {
						postAssigns = append(postAssigns, as)
						break
					}
				}
			}
		}
		idx++
		return false
	})
	for _, pa := range postAssigns {
		loops := make(map[ir.Node]bool)
		loopsContaining(ir.CurFunc.Body, pa, nil, loops)
		for l := range loops {
			if targetLoops[l] {
				return true
			}
		}
	}
	return false
}

func loopsContaining(list ir.Nodes, target ir.Node, stack []ir.Node, out map[ir.Node]bool) {
	for _, stmt := range list {
		if !containsNode(stmt, target) {
			continue
		}
		if isLoopStmt(stmt) {
			stack = append(stack, stmt)
			for _, l := range stack {
				out[l] = true
			}
		}
		for _, child := range childStmtLists(stmt) {
			loopsContaining(child, target, stack, out)
		}
	}
}

func isLoopStmt(n ir.Node) bool {
	switch n.(type) {
	case *ir.ForStmt, *ir.RangeStmt:
		return true
	}
	return false
}

func childStmtLists(n ir.Node) []ir.Nodes {
	switch s := n.(type) {
	case *ir.BlockStmt:
		return []ir.Nodes{s.List}
	case *ir.IfStmt:
		return []ir.Nodes{s.Body, s.Else}
	case *ir.ForStmt:
		return []ir.Nodes{s.Body}
	case *ir.RangeStmt:
		return []ir.Nodes{s.Body}
	case *ir.CaseClause:
		return []ir.Nodes{s.Body}
	case *ir.CommClause:
		return []ir.Nodes{s.Body}
	case *ir.SwitchStmt:
		lists := []ir.Nodes{s.Compiled}
		for _, c := range s.Cases {
			lists = append(lists, c.Body)
		}
		return lists
	case *ir.SelectStmt:
		lists := []ir.Nodes{s.Compiled}
		for _, c := range s.Cases {
			lists = append(lists, c.Body)
		}
		return lists
	}
	return nil
}

func containsNode(n, target ir.Node) bool {
	if n == nil {
		return false
	}
	return ir.Any(n, func(x ir.Node) bool { return x == target })
}
