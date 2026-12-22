// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"slices"

	"cmd/compile/internal/syntax"
	. "internal/types/errors"
)

const logosChainMutation = "[correctness::const_view_mutation]"

const logosSideEffectBeforeSort = "[suspicious::side_effect_before_sort]"

const logosChainJump = "[correctness::chain_jump] jump must not cross a chain lambda boundary"

type logosChainLabel struct {
	name string
	loop bool
	brk  bool
}

type logosChainDepth struct {
	loop int
	brk  int
	sw   int
}

func (d logosChainDepth) inLoop() logosChainDepth {
	d.loop++
	d.brk++
	return d
}
func (d logosChainDepth) inSwitch() logosChainDepth {
	d.brk++
	d.sw++
	return d
}
func (d logosChainDepth) inTypeSwitch() logosChainDepth {
	d.brk++
	return d
}
func (d logosChainDepth) inSelect() logosChainDepth {
	d.brk++
	return d
}

type logosChainJumpScan struct {
	check  *Checker
	inside map[string]bool
	bad    bool
}

func (check *Checker) logosChainJumps(block *syntax.BlockStmt) bool {
	v := &logosChainJumpScan{check: check, inside: make(map[string]bool)}
	syntax.Inspect(block, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		}
		if l, ok := n.(*syntax.LabeledStmt); ok && l.Label != nil {
			v.inside[l.Label.Value] = true
		}
		return true
	})
	v.seq(block.List, logosChainDepth{}, nil)
	return !v.bad
}

func (v *logosChainJumpScan) seq(list []syntax.Stmt, d logosChainDepth, st []logosChainLabel) {
	for _, s := range list {
		v.one(s, d, st)
	}
}

func (v *logosChainJumpScan) one(s syntax.Stmt, d logosChainDepth, st []logosChainLabel) {
	switch s := s.(type) {
	case *syntax.BlockStmt:
		v.seq(s.List, d, st)
	case *syntax.IfStmt:
		if s.Then != nil {
			v.one(s.Then, d, st)
		}
		if s.Else != nil {
			v.one(s.Else, d, st)
		}
	case *syntax.ForStmt:
		v.one(s.Body, d.inLoop(), st)
	case *syntax.SwitchStmt:
		dd := d.inSwitch()
		if _, ok := s.Tag.(*syntax.TypeSwitchGuard); ok {
			dd = d.inTypeSwitch()
		}
		for _, c := range s.Body {
			v.seq(c.Body, dd, st)
		}
	case *syntax.SelectStmt:
		for _, c := range s.Body {
			v.seq(c.Body, d.inSelect(), st)
		}
	case *syntax.LabeledStmt:
		v.one(s.Stmt, d, append(st, logosChainLabelOf(s)))
	case *syntax.BranchStmt:
		v.branch(s, d, st)
	}
}
func logosChainLabelOf(s *syntax.LabeledStmt) logosChainLabel {
	e := logosChainLabel{name: s.Label.Value}
	inner := s.Stmt
	for {
		l, ok := inner.(*syntax.LabeledStmt)
		if !ok {
			break
		}
		inner = l.Stmt
	}
	switch inner.(type) {
	case *syntax.ForStmt:
		e.loop = true
		e.brk = true
	case *syntax.SwitchStmt, *syntax.SelectStmt:
		e.brk = true
	}
	return e
}

func logosChainLookup(st []logosChainLabel, name string) (logosChainLabel, bool) {
	for i := len(st) - 1; i >= 0; i-- {
		if st[i].name == name {
			return st[i], true
		}
	}
	return logosChainLabel{}, false
}

func logosChainBreaks(st []logosChainLabel, name string) bool {
	e, ok := logosChainLookup(st, name)
	return ok && e.brk
}

func logosChainContinues(st []logosChainLabel, name string) bool {
	e, ok := logosChainLookup(st, name)
	return ok && e.loop
}

func (v *logosChainJumpScan) branch(s *syntax.BranchStmt, d logosChainDepth, st []logosChainLabel) {
	switch s.Tok {
	case syntax.Break:
		if s.Label != nil {
			if !logosChainBreaks(st, s.Label.Value) {
				v.fail(s.Pos(), MisplacedLabel)
			}
			return
		}
		if d.brk == 0 {
			v.fail(s.Pos(), MisplacedBreak)
		}
	case syntax.Continue:
		if s.Label != nil {
			if !logosChainContinues(st, s.Label.Value) {
				v.fail(s.Pos(), MisplacedLabel)
			}
			return
		}
		if d.loop == 0 {
			v.fail(s.Pos(), MisplacedContinue)
		}
	case syntax.Fallthrough:
		if d.sw == 0 {
			v.fail(s.Pos(), MisplacedFallthrough)
		}
	case syntax.Goto:
		if s.Label == nil {
			return
		}
		if !v.inside[s.Label.Value] {
			v.fail(s.Pos(), MisplacedLabel)
		}
	}
}

func (v *logosChainJumpScan) fail(pos syntax.Pos, code Code) {
	v.check.error(pos, code, logosChainJump)
	v.bad = true
}

var logosChainMethods = map[string]bool{
	"filter": true,
	"map":    true,
	"find":   true,
	"any":    true,
	"all":    true,
	"sortBy": true,
	"first":  true,
	"last":   true,
	"get":    true,
	"take":   true,
	"drop":   true,
	"sum":    true,
	"count":  true,
}

// LogosChainMethod reports whether name is a method of a loGo/s chain.
func LogosChainMethod(name string) bool { return logosChainMethods[name] }

func (check *Checker) logosChainCall(x *operand, call *syntax.CallExpr) bool {
	if !check.conf.Logos {
		return false
	}
	if check.logosStageChain(x, call, logosStageValue) || check.logosNamedArgCall(x, call) {
		return true
	}
	sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
	if !ok {
		return false
	}
	if !logosChainMethods[sel.Sel.Value] {
		return false
	}
	var rx operand
	check.exprOrType(&rx, sel.X, false)
	if !rx.isValid() {
		x.mode_ = invalid
		x.expr = call
		x.typ_ = Typ[Invalid]
		return true
	}
	if rx.mode() == typexpr {
		return false
	}
	st, ok := check.logosChainSlice(&rx, sel.Sel.Value)
	if !ok {
		return false
	}
	check.logosChainMethod(x, call, sel, st.Elem())
	return true
}

type logosChainProtection struct {
	receiver, param logosWritePath
	produced        *logosChainValue
	scan            *logosChainScan
	src             syntax.Expr
}

func (check *Checker) logosChainConversion(call *syntax.CallExpr) bool {
	return len(call.ArgList) == 1 && (check.Info.Types[call.Fun].IsType() || call.Fun.GetTypeInfo().IsType())
}

func (check *Checker) logosChainRoots(e syntax.Expr) logosChainProtection {
	if call, ok := syntax.Unparen(e).(*syntax.CallExpr); ok {
		if check.logosChainConversion(call) {
			return check.logosChainRoots(call.ArgList[0])
		}
		if _, stage := LogosGroupStage(check.pkg, check.Info, call); stage {
			return check.logosChainRoots(logosStageSelector(call).X)
		}
		sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
		if ok && logosChainMethods[sel.Sel.Value] && check.Info.Selections[sel] == nil {
			roots := check.logosChainRoots(sel.X)
			if sel.Sel.Value == "map" && len(call.ArgList) == 1 {
				roots.produced = check.logosChainProduces(call.ArgList[0], roots.produced)
			}
			return roots
		}
	}
	return logosChainProtection{receiver: check.logosWritePath(e)}
}

// A nil value is borrowed. Fields not listed on a produced value are owned.
// Field logosChainElem summarizes container elements and map values. Field logosChainKey summarizes map keys.
type logosChainValue struct {
	fields map[int]*logosChainValue
}

var logosChainFresh = &logosChainValue{}

const logosChainElem = -1
const logosChainKey = -2

var logosChainElemPath = []int{logosChainElem}

func (v *logosChainValue) project(path []int) *logosChainValue {
	for _, i := range path {
		if v == nil {
			return nil
		}
		f, ok := v.fields[i]
		if !ok {
			return logosChainFresh
		}
		v = f
	}
	return v
}

func logosChainMerge(a, b *logosChainValue) *logosChainValue {
	if a == nil || b == nil {
		return nil
	}
	if a == b || len(b.fields) == 0 {
		return a
	}
	if len(a.fields) == 0 {
		return b
	}
	v := &logosChainValue{fields: make(map[int]*logosChainValue)}
	for i, f := range a.fields {
		v.fields[i] = f
	}
	for i, f := range b.fields {
		if prev, ok := v.fields[i]; ok {
			f = logosChainMerge(prev, f)
		}
		v.fields[i] = f
	}
	return v
}

func logosChainSet(v *logosChainValue, path []int, f *logosChainValue) *logosChainValue {
	if len(path) == 0 {
		return f
	}
	if v == nil {
		return nil
	}
	out := &logosChainValue{fields: make(map[int]*logosChainValue, len(v.fields)+1)}
	for i, child := range v.fields {
		out.fields[i] = child
	}
	child, ok := v.fields[path[0]]
	if !ok {
		child = logosChainFresh
	}
	child = logosChainSet(child, path[1:], f)
	if child == nil {
		out.fields[path[0]] = nil
	} else if child == logosChainFresh {
		delete(out.fields, path[0])
	} else {
		out.fields[path[0]] = child
	}
	if len(out.fields) == 0 {
		return logosChainFresh
	}
	return out
}

type logosChainStore struct {
	path     []int
	rhsPath  []int
	rhs      syntax.Expr
	fromElem bool
}

type logosChainUse struct {
	expr syntax.Expr
	slot int
}

type logosChainScan struct {
	assigned map[Object][]syntax.Expr
	stored   map[Object][]logosChainStore
	ranged   map[Object][]logosChainUse
	defined  map[Object]bool
	escaped  map[Object]bool
	returns  []syntax.Expr
	parent   map[Object]Object
	active   map[syntax.Node]bool
	calls    map[*syntax.CallExpr][]syntax.Expr
	links    []logosChainLink
}

type logosChainLink struct {
	alias     Object
	aliasPath []int
	root      Object
	path      []int
}

func (s *logosChainScan) forwardStores(obj Object, st logosChainStore, seen map[int]bool) {
	root := s.find(obj)
	s.stored[obj] = append(s.stored[obj], st)
	for i, link := range s.links {
		if seen[i] || s.find(link.alias) != root {
			continue
		}
		n := len(link.aliasPath)
		if n != 0 && (len(st.path) <= n || !slices.Equal(st.path[:n], link.aliasPath)) {
			continue
		}
		next := st
		next.path = slices.Concat(link.path, st.path[n:])
		seen[i] = true
		s.forwardStores(link.root, next, seen)
		delete(seen, i)
	}
}

func (s *logosChainScan) local(obj Object, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	v := logosChainResults(s.assigned[obj], value)
	for _, use := range s.ranged[obj] {
		if v == nil {
			return nil
		}
		v = logosChainMerge(v, value(use.expr).project([]int{use.slot}))
	}
	for _, st := range s.stores(obj) {
		if v == nil {
			return nil
		}
		var f *logosChainValue
		if st.rhs != nil {
			f = value(st.rhs)
			if len(st.rhsPath) != 0 {
				f = f.project(st.rhsPath)
			}
			if st.fromElem {
				f = f.project(logosChainElemPath)
			}
		}
		v = logosChainMerge(v, logosChainAt(st.path, f))
	}
	return v
}

func (s *logosChainScan) tracks(obj Object) bool {
	if obj == nil {
		return false
	}
	return s.defined[obj] || len(s.assigned[obj]) > 0 || len(s.stored[obj]) > 0 || len(s.ranged[obj]) > 0
}

func (s *logosChainScan) unite(a, b Object) {
	if a == nil || b == nil {
		return
	}
	ra := s.find(a)
	rb := s.find(b)
	if ra == rb {
		return
	}
	if s.parent == nil {
		s.parent = make(map[Object]Object)
	}
	s.parent[ra] = rb
}

func (s *logosChainScan) find(obj Object) Object {
	root := obj
	for {
		parent, ok := s.parent[root]
		if !ok || parent == nil {
			return root
		}
		root = parent
	}
}

func (s *logosChainScan) stores(obj Object) []logosChainStore {
	var out []logosChainStore
	root := s.find(obj)
	for other, list := range s.stored {
		if s.find(other) == root {
			out = append(out, list...)
		}
	}
	return out
}

func (v *logosChainValue) owned() bool {
	if v == nil {
		return false
	}
	for _, f := range v.fields {
		if !f.owned() {
			return false
		}
	}
	return true
}

func logosChainAt(path []int, v *logosChainValue) *logosChainValue {
	if v == logosChainFresh {
		return v
	}
	for i := len(path) - 1; i >= 0; i-- {
		v = &logosChainValue{fields: map[int]*logosChainValue{path[i]: v}}
	}
	return v
}

func (check *Checker) logosChainCapture(escaped map[Object]bool, lhs, rhs []syntax.Expr) {
	for i, expr := range rhs {
		if i < len(lhs) {
			dst, ok := syntax.Unparen(lhs[i]).(*syntax.Name)
			if ok && (check.Info.Defs[dst] != nil || dst.Value == "_") {
				continue
			}
		}
		check.logosChainPublish(escaped, expr)
	}
}

func logosChainSelector(fun syntax.Expr) *syntax.SelectorExpr {
	fun = syntax.Unparen(fun)
	if ix, ok := fun.(*syntax.IndexExpr); ok {
		fun = syntax.Unparen(ix.X)
	}
	switch f := fun.(type) {
	case *syntax.SelectorExpr:
		return f
	case *syntax.OptSelectExpr:
		return (*syntax.SelectorExpr)(f)
	default:
		return nil
	}
}

func (check *Checker) logosChainCallCapture(escaped map[Object]bool, call *syntax.CallExpr) {
	if check.logosChainConversion(call) {
		return
	}
	if name, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
		if b, ok := check.Info.Uses[name].(*Builtin); ok && b.Name() != "append" && b.Name() != "copy" {
			return
		}
	}
	if sel := logosChainSelector(call.Fun); sel != nil && check.logosChainPassesReceiver(sel) {
		check.logosChainPublishRoot(escaped, sel.X)
	}
	for _, arg := range call.ArgList {
		check.logosChainPublish(escaped, arg)
	}
}

func (check *Checker) logosChainPassesReceiver(f *syntax.SelectorExpr) bool {
	sel := check.Info.Selections[f]
	if sel == nil || sel.Kind() != MethodVal {
		return false
	}
	sig, ok := sel.Obj().Type().(*Signature)
	return ok && sig.Recv() != nil && !LogosReferenceFree(sig.Recv().Type())
}

func (check *Checker) logosChainPublish(escaped map[Object]bool, e syntax.Expr) {
	if !LogosReferenceFree(check.Info.TypeOf(e)) {
		check.logosChainPublishRoot(escaped, e)
	}
}

func (check *Checker) logosChainPublishRoot(escaped map[Object]bool, e syntax.Expr) {
	for e != nil {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.Name:
			if obj := check.Info.Uses[x]; obj != nil {
				escaped[obj] = true
			}
			return
		case *syntax.CompositeLit:
			check.logosChainPublishElems(escaped, x)
			return
		default:
			e = check.logosChainStorageOf(x)
		}
	}
}

func (check *Checker) logosChainNameRoot(e syntax.Expr) Object {
	for e != nil {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.Name:
			return check.Info.Uses[x]
		case *syntax.CompositeLit:
			return nil
		default:
			e = check.logosChainStorageOf(x)
		}
	}
	return nil
}

func (check *Checker) logosChainStorageOf(e syntax.Expr) syntax.Expr {
	switch x := e.(type) {
	case *syntax.SelectorExpr:
		if check.Info.Selections[x] != nil {
			return x.X
		}
	case *syntax.IndexExpr:
		return x.X
	case *syntax.SliceExpr:
		return x.X
	case *syntax.Operation:
		if x.Y == nil && (x.Op == syntax.And || x.Op == syntax.Mul) {
			return x.X
		}
	case *syntax.CallExpr:
		if check.logosChainConversion(x) {
			return x.ArgList[0]
		}
	}
	return nil
}

func (check *Checker) logosChainPublishElems(escaped map[Object]bool, lit *syntax.CompositeLit) {
	for _, el := range lit.ElemList {
		switch el := el.(type) {
		case *syntax.KeyValueExpr:
			check.logosChainPublish(escaped, el.Key)
			check.logosChainPublish(escaped, el.Value)
		case *syntax.SpreadExpr:
			check.logosChainPublish(escaped, el.X)
		default:
			check.logosChainPublish(escaped, el)
		}
	}
}

func (check *Checker) logosChainBindings(body syntax.Node) *logosChainScan {
	return check.logosChainScanBody(body, nil, nil)
}

func (check *Checker) logosChainScanBody(body syntax.Node, sig *Signature, active map[syntax.Node]bool) *logosChainScan {
	s := &logosChainScan{
		assigned: make(map[Object][]syntax.Expr),
		stored:   make(map[Object][]logosChainStore),
		ranged:   make(map[Object][]logosChainUse),
		defined:  make(map[Object]bool),
		escaped:  make(map[Object]bool),
	}
	if body == nil {
		return s
	}
	if sig != nil {
		if sig.Recv() != nil {
			s.defined[sig.Recv()] = true
		}
		for i := range sig.Params().Len() {
			s.defined[sig.Params().At(i)] = true
		}
	}
	s.calls = make(map[*syntax.CallExpr][]syntax.Expr)
	if active == nil {
		active = make(map[syntax.Node]bool)
	}
	s.active = active
	active[body] = true
	defer delete(active, body)
	var visit func(syntax.Node, bool) bool
	visit = func(n syntax.Node, nested bool) bool {
		switch n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			if nested {
				return true
			}
			syntax.Inspect(n, func(inner syntax.Node) bool { return visit(inner, true) })
			return false
		}
		check.logosChainBind(s, n, nested)
		return true
	}
	syntax.Inspect(body, func(n syntax.Node) bool { return visit(n, false) })
	if len(s.links) != 0 {
		stored := s.stored
		s.stored = make(map[Object][]logosChainStore)
		seen := make(map[int]bool)
		for obj, stores := range stored {
			for _, st := range stores {
				s.forwardStores(obj, st, seen)
			}
		}
	}
	for obj := range s.escaped {
		s.escaped[s.find(obj)] = true
	}
	return s
}

func (check *Checker) logosChainBind(s *logosChainScan, n syntax.Node, nested bool) {
	switch n := n.(type) {
	case *syntax.SwitchStmt:
		check.logosChainBindSwitch(s, n)
	case *syntax.AssignStmt:
		check.logosChainAssign(s, n, nested)
	case *syntax.VarDecl:
		vals := syntax.UnpackListExpr(n.Values)
		for i, name := range n.NameList {
			var entry syntax.Expr
			if len(vals) == 1 {
				entry = vals[0]
			} else if i < len(vals) {
				entry = vals[i]
			}
			check.logosChainBindName(s, name, entry)
		}
	case *syntax.RangeClause:
		ranged := check.logosChainIndexable(n.X)
		lhs := syntax.UnpackListExpr(n.Lhs)
		for i, le := range lhs {
			name, ok := syntax.Unparen(le).(*syntax.Name)
			if !ranged || !ok {
				check.logosChainBindTarget(s, le, nil)
				continue
			}
			if obj := check.logosChainDefine(s, name); obj != nil {
				s.ranged[obj] = append(s.ranged[obj], logosChainUse{expr: n.X, slot: check.logosChainRangeSlot(n.X, i, len(lhs))})
			}
		}
	case *syntax.Operation:
		if n.Op != syntax.And || n.Y != nil || n.X == nil {
			return
		}
		if name, ok := syntax.Unparen(n.X).(*syntax.Name); ok {
			if obj := check.Info.ObjectOf(name); obj != nil {
				s.escaped[obj] = true
			}
		}
	case *syntax.CallExpr:
		check.logosChainCallEffects(s, n)
		if nested {
			check.logosChainCallCapture(s.escaped, n)
		}
	case *syntax.SendStmt:
		if nested {
			check.logosChainPublish(s.escaped, n.Value)
		}
	case *syntax.ReturnStmt:
		results := syntax.UnpackListExpr(n.Results)
		switch {
		case nested:
			check.logosChainCapture(s.escaped, nil, results)
		case len(results) == 1:
			s.returns = append(s.returns, results[0])
		default:
			s.returns = append(s.returns, nil)
		}
	}
}

func (check *Checker) logosChainAssign(s *logosChainScan, n *syntax.AssignStmt, nested bool) {
	lhs := syntax.UnpackListExpr(n.Lhs)
	rhs := syntax.UnpackListExpr(n.Rhs)
	if nested {
		check.logosChainCapture(s.escaped, lhs, rhs)
	}
	for i, le := range lhs {
		var entry syntax.Expr
		if n.Op == 0 || n.Op == syntax.Def {
			if len(rhs) == 1 {
				entry = rhs[0]
			} else if i < len(rhs) {
				entry = rhs[i]
			}
		}
		check.logosChainBindTarget(s, le, entry)
	}
}

func (check *Checker) logosChainBindTarget(s *logosChainScan, lhs, rhs syntax.Expr) {
	if name, ok := syntax.Unparen(lhs).(*syntax.Name); ok {
		check.logosChainBindName(s, name, rhs)
		return
	}
	if LogosReferenceFree(check.Info.TypeOf(lhs)) {
		return
	}
	root, path, extra, ok := check.logosChainStoreTarget(lhs)
	if ok {
		check.logosChainLinkValue(s, root, path, rhs)
	}
	if ix, ok := syntax.Unparen(lhs).(*syntax.IndexExpr); ok {
		if _, slice := check.logosUnderlying(ix.X).(*Slice); slice {
			if check.logosChainStoreElements(s, ix.X, logosChainStore{rhs: rhs}) {
				return
			}
		}
	}
	if ok && root != nil && (s.tracks(root) || len(path) != 0) {
		s.stored[root] = append(s.stored[root], logosChainStore{path: path, rhs: rhs})
		s.stored[root] = append(s.stored[root], extra...)
		return
	}
	if rhs != nil {
		check.logosChainPublish(s.escaped, rhs)
	}
	if obj := check.logosChainNameRoot(lhs); obj != nil && s.defined[obj] {
		s.escaped[obj] = true
	}
}

func (check *Checker) logosChainBindName(s *logosChainScan, name *syntax.Name, entry syntax.Expr) {
	if obj := check.logosChainDefine(s, name); obj != nil {
		s.assigned[obj] = append(s.assigned[obj], entry)
		check.logosChainLinkValue(s, obj, nil, entry)
	}
}

func (check *Checker) logosChainLinkValue(s *logosChainScan, dst Object, prefix []int, expr syntax.Expr) {
	if expr == nil {
		return
	}
	base := syntax.Unparen(expr)
	if op, ok := base.(*syntax.Operation); ok && op.Y == nil && op.Op == syntax.And {
		base = syntax.Unparen(op.X)
	}
	if lit, ok := base.(*syntax.CompositeLit); ok {
		check.logosChainLinkLiteral(s, dst, prefix, lit)
		return
	}
	if !logosChainSharesStorage(check.Info.TypeOf(expr)) {
		check.logosChainLinkFields(s, dst, prefix, expr)
		return
	}
	for _, src := range check.logosChainSources(s, expr) {
		root, path, _, ok := check.logosChainStoreTarget(src)
		if !ok {
			continue
		}
		if len(prefix) == 0 && len(path) == 0 {
			s.unite(dst, root)
		} else {
			s.links = append(s.links, logosChainLink{alias: dst, aliasPath: prefix, root: root, path: path})
		}
	}
}

func (check *Checker) logosChainLinkFields(s *logosChainScan, dst Object, prefix []int, expr syntax.Expr) {
	t := check.Info.TypeOf(expr)
	if t == nil {
		return
	}
	var slots []int
	switch t := logosChainUnder(t).(type) {
	case *Struct:
		for i := range t.NumFields() {
			if !LogosReferenceFree(t.Field(i).Type()) {
				slots = append(slots, i)
			}
		}
	case *Array:
		if !LogosReferenceFree(t.Elem()) {
			slots = append(slots, logosChainElem)
		}
	default:
		return
	}
	for _, src := range check.logosChainSources(s, expr) {
		root, path, _, ok := check.logosChainStoreTarget(src)
		if !ok {
			continue
		}
		for _, slot := range slots {
			s.links = append(s.links, logosChainLink{alias: dst, aliasPath: append(slices.Clone(prefix), slot), root: root, path: append(slices.Clone(path), slot)})
		}
	}
}

func (check *Checker) logosChainLinkLiteral(s *logosChainScan, dst Object, prefix []int, lit *syntax.CompositeLit) {
	t := check.logosUnderlying(lit)
	if ptr, ok := t.(*Pointer); ok {
		t = ptr.Elem().Underlying()
	}
	st, _ := t.(*Struct)
	_, isMap := t.(*Map)
	link := func(slot int, value syntax.Expr) {
		check.logosChainLinkValue(s, dst, append(slices.Clone(prefix), slot), value)
	}
	for i, el := range lit.ElemList {
		slot := logosChainElem
		if st != nil {
			slot = i
		}
		if sp, ok := el.(*syntax.SpreadExpr); ok {
			if st != nil {
				check.logosChainLinkValue(s, dst, prefix, sp.X)
			} else {
				link(slot, sp.X)
			}
			continue
		}
		if kv, ok := el.(*syntax.KeyValueExpr); ok {
			if key, ok := kv.Key.(*syntax.Name); ok && st != nil {
				slot = logosChainFieldIndex(st, key.Value)
			}
			if isMap {
				link(logosChainKey, kv.Key)
			}
			el = kv.Value
		}
		link(slot, el)
	}
}

func (check *Checker) logosChainDefine(s *logosChainScan, name *syntax.Name) Object {
	obj := check.Info.ObjectOf(name)
	if obj != nil && check.Info.Defs[name] != nil {
		s.defined[obj] = true
	}
	return obj
}

// logosChainIndexable reports whether ranging over x yields elements and map
// keys summarized by logosChainElem.
func (check *Checker) logosChainIndexable(x syntax.Expr) bool {
	switch t := check.logosUnderlying(x).(type) {
	case *Slice, *Array, *Map:
		return true
	case *Pointer:
		_, ok := t.Elem().Underlying().(*Array)
		return ok
	}
	return false
}

func (check *Checker) logosChainRangeSlot(x syntax.Expr, index, _ int) int {
	if _, ok := check.logosUnderlying(x).(*Map); ok && index == 0 {
		return logosChainKey
	}
	return logosChainElem
}

func logosChainSharesStorage(t Type) bool {
	if t == nil {
		return false
	}
	switch Unalias(t).Underlying().(type) {
	case *Slice, *Map, *Pointer, *Chan:
		return true
	}
	return false
}

func (check *Checker) logosChainBindSwitch(s *logosChainScan, n *syntax.SwitchStmt) {
	guard, ok := n.Tag.(*syntax.TypeSwitchGuard)
	if !ok || guard.Lhs == nil || check.Info == nil {
		return
	}
	for _, clause := range n.Body {
		obj := check.Info.Implicits[clause]
		if obj == nil {
			continue
		}
		s.assigned[obj] = append(s.assigned[obj], guard.X)
		s.defined[obj] = true
	}
}

func (check *Checker) logosChainSources(s *logosChainScan, e syntax.Expr) []syntax.Expr {
	if e == nil {
		return nil
	}
	switch x := syntax.Unparen(e).(type) {
	case *syntax.SliceExpr:
		return check.logosChainSources(s, x.X)
	case *syntax.CallExpr:
		if check.logosChainConversion(x) {
			return check.logosChainSources(s, x.ArgList[0])
		}
		return check.logosChainCallEffects(s, x)
	}
	return []syntax.Expr{e}
}

func (check *Checker) logosChainCallEffects(s *logosChainScan, call *syntax.CallExpr) []syntax.Expr {
	if src, ok := s.calls[call]; ok {
		return src
	}
	s.calls[call] = nil
	if check.logosChainConversion(call) {
		return nil
	}
	fun := syntax.Unparen(call.Fun)
	if name, ok := fun.(*syntax.Name); ok {
		if _, ok := check.Info.Uses[name].(*Builtin); ok {
			check.logosChainBindCopy(s, call)
			return nil
		}
		if values := s.assigned[check.Info.Uses[name]]; len(values) == 1 && values[0] != nil {
			fun = syntax.Unparen(values[0])
		}
	}
	var effect *logosChainEffect
	recv, offset := check.logosChainCallRecv(fun, call)
	for i, arg := range call.ArgList {
		pi := i - offset
		if pi < 0 || !logosChainSharesStorage(check.Info.TypeOf(arg)) {
			continue
		}
		for _, src := range check.logosChainSources(s, arg) {
			root, path, _, ok := check.logosChainStoreTarget(src)
			if !ok || !s.tracks(root) {
				continue
			}
			if effect == nil {
				effect = check.logosChainEffectOf(s, fun, call)
			}
			if effect.record(s, logosChainLink{root: root, path: path}, pi) {
				s.calls[call] = append(s.calls[call], src)
			}
		}
	}
	if recv != nil {
		for _, src := range check.logosChainSources(s, recv) {
			root, path, _, ok := check.logosChainStoreTarget(src)
			if !ok {
				continue
			}
			if effect == nil {
				effect = check.logosChainEffectOf(s, fun, call)
			}
			if effect.recordReceiver(s, logosChainLink{root: root, path: path}) {
				s.calls[call] = append(s.calls[call], src)
			}
		}
	}
	return s.calls[call]
}

type logosChainEffect struct {
	check  *Checker
	scan   *logosChainScan
	sig    *Signature
	call   *syntax.CallExpr
	recv   syntax.Expr
	offset int
}

func (check *Checker) logosChainCallRecv(fun syntax.Expr, call *syntax.CallExpr) (syntax.Expr, int) {
	sel := logosChainSelector(fun)
	if sel == nil {
		return nil, 0
	}
	selection := check.Info.Selections[sel]
	if selection == nil {
		return nil, 0
	}
	switch selection.Kind() {
	case MethodVal:
		return sel.X, 0
	case MethodExpr:
		if len(call.ArgList) != 0 {
			return call.ArgList[0], 1
		}
	}
	return nil, 0
}

func (check *Checker) logosChainEffectOf(s *logosChainScan, fun syntax.Expr, call *syntax.CallExpr) *logosChainEffect {
	e := &logosChainEffect{check: check, call: call}
	e.recv, e.offset = check.logosChainCallRecv(fun, call)
	var fn *Func
	if sel := logosChainSelector(fun); sel != nil && check.Info.Selections[sel] != nil {
		fn, _ = check.Info.Selections[sel].Obj().(*Func)
	}
	var body *syntax.BlockStmt
	if obj := check.logosChainFuncObj(fun); obj != nil {
		fn = obj
	} else if lit, ok := fun.(*syntax.FuncLit); ok {
		e.sig, _ = check.Info.TypeOf(lit).(*Signature)
		body = lit.Body
	}
	if fn != nil {
		fn = fn.Origin()
		e.sig, _ = fn.Type().(*Signature)
		body = check.logosChainMethodBody(fn)
	}
	if e.sig == nil || body == nil || s.active[body] {
		return e
	}
	params := e.sig.Params().Len()
	args := len(call.ArgList) - e.offset
	if args < 0 {
		args = 0
	}
	if params == args || (e.sig.Variadic() && args >= params-1) {
		e.scan = check.logosChainScanBody(body, e.sig, s.active)
	}
	return e
}

func (e *logosChainEffect) record(s *logosChainScan, dst logosChainLink, i int) bool {
	stores, aliases := e.parameter(i)
	for _, st := range stores {
		st.path = slices.Concat(dst.path, st.path)
		s.stored[dst.root] = append(s.stored[dst.root], st)
	}
	return aliases
}

func logosChainVariadicStores(stores []logosChainStore) []logosChainStore {
	through := stores[:0]
	for _, st := range stores {
		if len(st.path) == 0 {
			return []logosChainStore{{}}
		}
		if len(st.path) > 1 && st.path[0] == logosChainElem {
			st.path = st.path[1:]
			through = append(through, st)
		}
	}
	return through
}

func (e *logosChainEffect) parameter(i int) ([]logosChainStore, bool) {
	if e.scan == nil {
		return []logosChainStore{{}}, false
	}
	last := e.sig.Params().Len() - 1
	expanded := e.sig.Variadic() && !e.call.HasDots
	param := e.sig.Params().At(min(i, last))
	root := e.scan.find(param)
	if e.scan.escaped[root] {
		return []logosChainStore{{}}, false
	}
	stores := e.scan.stores(param)
	if expanded && i >= last {
		stores = logosChainVariadicStores(stores)
	}
	stores = e.rewriteStores(stores)
	for _, result := range e.scan.returns {
		for _, src := range e.check.logosChainSources(e.scan, result) {
			obj, _, _, ok := e.check.logosChainStoreTarget(src)
			if ok && e.scan.find(obj) == root {
				return stores, true
			}
		}
	}
	return stores, slices.ContainsFunc(logosChainNamedResults(e.sig), func(result *Var) bool {
		return e.scan.find(result) == root
	})
}

func (e *logosChainEffect) rewriteStores(stores []logosChainStore) []logosChainStore {
	if e.sig == nil {
		return stores
	}
	last := e.sig.Params().Len() - 1
	for j := range stores {
		if stores[j].rhs == nil {
			continue
		}
		obj, path, _, ok := e.check.logosChainStoreTarget(stores[j].rhs)
		if !ok || obj == nil {
			continue
		}
		var base syntax.Expr
		if e.sig.Recv() != nil && obj == e.sig.Recv() && e.recv != nil {
			base = e.recv
		} else {
			for k := range e.sig.Params().Len() {
				if e.sig.Params().At(k) != obj {
					continue
				}
				if e.sig.Variadic() && !e.call.HasDots && k == last {
					break
				}
				if idx := k + e.offset; idx < len(e.call.ArgList) {
					base = e.call.ArgList[idx]
				}
				break
			}
		}
		if base == nil {
			continue
		}
		stores[j].rhs = base
		if len(path) != 0 || len(stores[j].rhsPath) != 0 {
			stores[j].rhsPath = slices.Concat(path, stores[j].rhsPath)
		}
	}
	return stores
}

func (e *logosChainEffect) receiverStores() ([]logosChainStore, bool) {
	if e.sig == nil || e.sig.Recv() == nil || e.scan == nil {
		return nil, false
	}
	switch logosChainUnder(e.sig.Recv().Type()).(type) {
	case *Pointer, *Slice, *Map, *Chan:
	default:
		return nil, false
	}
	recv := e.sig.Recv()
	root := e.scan.find(recv)
	if e.scan.escaped[root] {
		return []logosChainStore{{}}, false
	}
	stores := e.rewriteStores(e.scan.stores(recv))
	for _, result := range e.scan.returns {
		for _, src := range e.check.logosChainSources(e.scan, result) {
			obj, _, _, ok := e.check.logosChainStoreTarget(src)
			if ok && e.scan.find(obj) == root {
				return stores, true
			}
		}
	}
	return stores, slices.ContainsFunc(logosChainNamedResults(e.sig), func(result *Var) bool {
		return e.scan.find(result) == root
	})
}

func (e *logosChainEffect) recordReceiver(s *logosChainScan, dst logosChainLink) bool {
	stores, aliases := e.receiverStores()
	for _, st := range stores {
		st.path = slices.Concat(dst.path, st.path)
		s.stored[dst.root] = append(s.stored[dst.root], st)
	}
	return aliases
}

func (check *Checker) logosChainBindCopy(s *logosChainScan, call *syntax.CallExpr) {
	name, ok := syntax.Unparen(call.Fun).(*syntax.Name)
	if !ok || len(call.ArgList) < 2 {
		return
	}
	b, ok := check.Info.Uses[name].(*Builtin)
	if !ok || b.Name() != "copy" {
		return
	}
	dst, src := call.ArgList[0], call.ArgList[1]
	if slice, ok := check.logosUnderlying(dst).(*Slice); ok && logosReferenceFree(slice.Elem()) {
		return
	}
	if !check.logosChainStoreElements(s, dst, logosChainStore{rhs: src, fromElem: true}) {
		check.logosChainPublish(s.escaped, src)
	}
}

func (check *Checker) logosChainStoreElements(s *logosChainScan, dst syntax.Expr, st logosChainStore) bool {
	targets := check.logosChainSources(s, dst)
	tracked := len(targets) != 0
	for _, target := range targets {
		root, path, _, ok := check.logosChainStoreTarget(target)
		if !ok || !s.tracks(root) {
			tracked = false
			continue
		}
		st.path = append(path, logosChainElem)
		s.stored[root] = append(s.stored[root], st)
	}
	return tracked
}

func (check *Checker) logosChainStoreTarget(e syntax.Expr) (Object, []int, []logosChainStore, bool) {
	switch x := syntax.Unparen(e).(type) {
	case *syntax.Name:
		obj := check.Info.Uses[x]
		return obj, nil, nil, obj != nil
	case *syntax.SelectorExpr:
		sel := check.Info.Selections[x]
		if sel == nil || sel.Kind() != FieldVal {
			return nil, nil, nil, false
		}
		obj, path, extra, ok := check.logosChainStoreTarget(x.X)
		if !ok {
			return nil, nil, nil, false
		}
		return obj, append(path, sel.Index()...), extra, true
	case *syntax.IndexExpr:
		obj, path, extra, ok := check.logosChainStoreTarget(x.X)
		if !ok {
			return nil, nil, nil, false
		}
		if _, isMap := check.logosUnderlying(x.X).(*Map); isMap {
			extra = append(extra, logosChainStore{path: append(slices.Clone(path), logosChainKey), rhs: x.Index})
		}
		return obj, append(path, logosChainElem), extra, true
	case *syntax.SliceExpr:
		return check.logosChainStoreTarget(x.X)
	case *syntax.Operation:
		if x.Y == nil && (x.Op == syntax.Mul || x.Op == syntax.And) {
			return check.logosChainStoreTarget(x.X)
		}
	case *syntax.CallExpr:
		if check.logosChainConversion(x) && len(x.ArgList) == 1 {
			return check.logosChainStoreTarget(x.ArgList[0])
		}
	}
	return nil, nil, nil, false
}

type logosChainFlow struct {
	check        *Checker
	scan         *logosChainScan
	memo         map[Object]*logosChainValue
	recv         logosWritePath
	param        Object
	produced     *logosChainValue
	bound        map[Object]*logosChainValue
	outer        func(Object) *logosChainValue
	activeFn     map[*Func]bool
	activeNode   map[syntax.Node]bool
	namedResults []*Var
}

func (check *Checker) logosChainFlow(scan *logosChainScan) *logosChainFlow {
	return &logosChainFlow{
		check:      check,
		scan:       scan,
		memo:       make(map[Object]*logosChainValue),
		bound:      make(map[Object]*logosChainValue),
		activeFn:   make(map[*Func]bool),
		activeNode: make(map[syntax.Node]bool),
	}
}

func (f *logosChainFlow) value(e syntax.Expr) *logosChainValue {
	if e == nil {
		return nil
	}
	if call, ok := syntax.Unparen(e).(*syntax.CallExpr); ok {
		return f.call(call)
	}
	path := f.check.logosWritePath(e)
	if f.recv.root != nil && path.root == f.recv.root {
		if logosWriteHits(f.recv, path) {
			return nil
		}
		return logosChainFresh
	}
	name, ok := syntax.Unparen(e).(*syntax.Name)
	if !ok {
		return f.check.logosChainOperand(e, f.value)
	}
	return f.lookup(f.check.Info.Uses[name])
}

func (f *logosChainFlow) lookup(obj Object) *logosChainValue {
	if obj == nil {
		return nil
	}
	if v, ok := f.memo[obj]; ok {
		return v
	}
	if obj == f.param && f.param != nil {
		if f.scan == nil {
			return f.produced
		}
		f.memo[obj] = f.produced
		v := f.scan.local(obj, f.value)
		v = logosChainMerge(f.produced, v)
		f.memo[obj] = v
		return v
	}
	if f.scan != nil && f.scan.escaped[f.scan.find(obj)] {
		return nil
	}
	_, bound := f.bound[obj]
	if !bound && f.scan != nil && !f.scan.defined[obj] && len(f.scan.assigned[obj]) == 0 && len(f.scan.stored[obj]) != 0 {
		return nil
	}
	if bound || (f.scan != nil && f.scan.tracks(obj)) {
		f.memo[obj] = nil
		base := logosChainResults(f.scan.assigned[obj], f.value)
		if bound {
			base = logosChainMerge(f.bound[obj], base)
		}
		f.memo[obj] = base
		v := f.scan.local(obj, f.value)
		if bound {
			v = logosChainMerge(f.bound[obj], v)
		}
		f.memo[obj] = v
		return v
	}
	if f.outer != nil {
		return f.outer(obj)
	}
	if logosReferenceFree(obj.Type()) {
		return logosChainFresh
	}
	return nil
}

func (f *logosChainFlow) child(scan *logosChainScan, bound map[Object]*logosChainValue, named []*Var) *logosChainFlow {
	return &logosChainFlow{
		check:        f.check,
		scan:         scan,
		memo:         make(map[Object]*logosChainValue),
		recv:         f.recv,
		bound:        bound,
		outer:        f.lookup,
		activeFn:     f.activeFn,
		activeNode:   f.activeNode,
		namedResults: named,
	}
}

func (check *Checker) logosChainProduces(arg syntax.Expr, paramOwned *logosChainValue) *logosChainValue {
	switch arg := syntax.Unparen(arg).(type) {
	case *syntax.LambdaExpr:
		return check.logosChainLambdaProduces(arg, paramOwned)
	case *syntax.FuncLit:
		return check.logosChainFuncLitProduces(arg, paramOwned)
	default:
		return check.logosChainDeclaredProduces(arg, paramOwned)
	}
}

func (check *Checker) logosChainLambdaProduces(lam *syntax.LambdaExpr, paramOwned *logosChainValue) *logosChainValue {
	scan := check.logosChainBindings(lam.Body)
	flow := check.logosChainFlow(scan)
	if len(lam.Params) > 0 {
		if p := check.Info.Defs[lam.Params[0]]; p != nil {
			flow.bound[p] = paramOwned
		}
	}
	if body, ok := lam.Body.(syntax.Expr); ok {
		return flow.value(body)
	}
	return flow.returns(scan.returns)
}

func (check *Checker) logosChainFuncLitProduces(lit *syntax.FuncLit, paramOwned *logosChainValue) *logosChainValue {
	sig, _ := check.Info.TypeOf(lit).(*Signature)
	if sig == nil || sig.Params() == nil || sig.Params().Len() != 1 || lit.Body == nil {
		return nil
	}
	scan := check.logosChainBindings(lit.Body)
	flow := check.logosChainFlow(scan)
	flow.bound[sig.Params().At(0)] = paramOwned
	flow.namedResults = logosChainNamedResults(sig)
	return flow.returns(scan.returns)
}

func (check *Checker) logosChainDeclaredProduces(fn syntax.Expr, paramOwned *logosChainValue) *logosChainValue {
	obj := check.logosChainFuncObj(fn)
	if obj == nil {
		return nil
	}
	obj = obj.Origin()
	sig, _ := obj.Type().(*Signature)
	body := check.logosChainMethodBody(obj)
	if sig == nil || sig.Params() == nil || sig.Params().Len() != 1 || body == nil {
		return nil
	}
	scan := check.logosChainBindings(body)
	flow := check.logosChainFlow(scan)
	flow.activeFn[obj] = true
	flow.bound[sig.Params().At(0)] = paramOwned
	flow.namedResults = logosChainNamedResults(sig)
	return flow.returns(scan.returns)
}

func logosChainNamedResults(sig *Signature) []*Var {
	if sig == nil || sig.Results() == nil {
		return nil
	}
	var named []*Var
	for i := range sig.Results().Len() {
		r := sig.Results().At(i)
		if r.Name() != "" && r.Name() != "_" {
			named = append(named, r)
		}
	}
	return named
}

func (f *logosChainFlow) returns(exprs []syntax.Expr) *logosChainValue {
	if len(exprs) == 0 {
		return f.namedResult()
	}
	v := logosChainFresh
	for _, expr := range exprs {
		if expr == nil {
			v = logosChainMerge(v, f.namedResult())
		} else {
			v = logosChainMerge(v, f.value(expr))
		}
		if v == nil {
			return nil
		}
	}
	return v
}

func (f *logosChainFlow) namedResult() *logosChainValue {
	if len(f.namedResults) == 0 {
		return nil
	}
	v := logosChainFresh
	for _, r := range f.namedResults {
		v = logosChainMerge(v, f.lookup(r))
	}
	return v
}

func (check *Checker) logosChainFuncObj(fn syntax.Expr) *Func {
	fn = syntax.Unparen(fn)
	if ix, ok := fn.(*syntax.IndexExpr); ok {
		fn = syntax.Unparen(ix.X)
	}
	if sel, ok := fn.(*syntax.SelectorExpr); ok && check.logosQualified(sel) {
		fn = sel.Sel
	}
	name, ok := fn.(*syntax.Name)
	if !ok {
		return nil
	}
	obj, _ := check.Info.Uses[name].(*Func)
	return obj
}

func (f *logosChainFlow) call(call *syntax.CallExpr) *logosChainValue {
	if f.check.logosChainConversion(call) {
		return f.value(call.ArgList[0])
	}
	if LogosReferenceFree(f.check.Info.TypeOf(call)) {
		return logosChainFresh
	}
	if name, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
		if b, ok := f.check.Info.Uses[name].(*Builtin); ok {
			return f.builtin(b.Name(), call)
		}
	}
	return f.callee(call)
}

func (f *logosChainFlow) builtin(name string, call *syntax.CallExpr) *logosChainValue {
	switch name {
	case "make":
		return logosChainFresh
	case "new":
		if len(call.ArgList) == 1 && !f.check.logosChainIsType(call.ArgList[0]) {
			return f.check.logosChainRef(call.ArgList[0], f.value)
		}
		return logosChainFresh
	case "append":
		for _, arg := range call.ArgList {
			if !f.check.logosChainRef(arg, f.value).owned() {
				return nil
			}
		}
		return logosChainFresh
	default:
		return nil
	}
}

func (check *Checker) logosChainIsType(e syntax.Expr) bool {
	if check.Info != nil && check.Info.Types[e].IsType() {
		return true
	}
	return e.GetTypeInfo().IsType()
}

type logosChainArgs struct {
	list   []syntax.Expr
	spread bool
}

func (f *logosChainFlow) callee(call *syntax.CallExpr) *logosChainValue {
	fun := syntax.Unparen(call.Fun)
	if ix, ok := fun.(*syntax.IndexExpr); ok {
		fun = syntax.Unparen(ix.X)
	}
	args := logosChainArgs{call.ArgList, call.HasDots}
	switch fun := fun.(type) {
	case *syntax.FuncLit:
		return f.funcLit(fun, nil, args)
	case *syntax.LambdaExpr:
		return f.lambda(fun, call.ArgList)
	case *syntax.Name:
		return f.namedCallee(fun, args)
	case *syntax.SelectorExpr:
		return f.selectedCallee(fun, args)
	case *syntax.OptSelectExpr:
		return f.selectedCallee((*syntax.SelectorExpr)(fun), args)
	default:
		return nil
	}
}

func (f *logosChainFlow) namedCallee(name *syntax.Name, args logosChainArgs) *logosChainValue {
	switch obj := f.check.Info.Uses[name].(type) {
	case *Func:
		return f.declared(obj, nil, args)
	case *Var:
		return f.localFunc(obj, args)
	default:
		return nil
	}
}

func (f *logosChainFlow) selectedCallee(sel *syntax.SelectorExpr, args logosChainArgs) *logosChainValue {
	if f.check.logosQualified(sel) {
		fn, _ := f.check.Info.Uses[sel.Sel].(*Func)
		return f.declared(fn, nil, args)
	}
	selection := f.check.Info.Selections[sel]
	if selection == nil {
		return nil
	}
	fn, _ := selection.Obj().(*Func)
	if fn == nil {
		return nil
	}
	recv := sel.X
	if selection.Kind() == MethodExpr {
		if len(args.list) == 0 {
			return nil
		}
		recv = args.list[0]
		args.list = args.list[1:]
	}
	return f.declared(fn, f.value(recv), args)
}

func (f *logosChainFlow) localFunc(v *Var, args logosChainArgs) *logosChainValue {
	if f.scan == nil || f.scan.escaped[v] || len(f.scan.assigned[v]) != 1 {
		return nil
	}
	switch lit := syntax.Unparen(f.scan.assigned[v][0]).(type) {
	case *syntax.FuncLit:
		return f.funcLit(lit, nil, args)
	case *syntax.LambdaExpr:
		return f.lambda(lit, args.list)
	default:
		return nil
	}
}

func (f *logosChainFlow) declared(fn *Func, recv *logosChainValue, args logosChainArgs) *logosChainValue {
	if fn == nil {
		return nil
	}
	fn = fn.Origin()
	if f.activeFn[fn] {
		return nil
	}
	sig, _ := fn.Type().(*Signature)
	body := f.check.logosChainMethodBody(fn)
	if sig == nil || body == nil {
		return nil
	}
	f.activeFn[fn] = true
	defer delete(f.activeFn, fn)
	return f.signature(body, sig, recv, args)
}

func (f *logosChainFlow) funcLit(lit *syntax.FuncLit, recv *logosChainValue, args logosChainArgs) *logosChainValue {
	if lit == nil || lit.Body == nil || f.activeNode[lit] {
		return nil
	}
	sig, _ := f.check.Info.TypeOf(lit).(*Signature)
	if sig == nil {
		return nil
	}
	f.activeNode[lit] = true
	defer delete(f.activeNode, lit)
	return f.signature(lit.Body, sig, recv, args)
}

func (f *logosChainFlow) lambda(lam *syntax.LambdaExpr, args []syntax.Expr) *logosChainValue {
	if lam == nil || f.activeNode[lam] {
		return nil
	}
	f.activeNode[lam] = true
	defer delete(f.activeNode, lam)
	scan := f.check.logosChainBindings(lam.Body)
	bound := make(map[Object]*logosChainValue)
	for i, p := range lam.Params {
		obj := f.check.Info.Defs[p]
		if obj == nil {
			continue
		}
		bound[obj] = f.arg(args, i)
	}
	child := f.child(scan, bound, nil)
	if body, ok := lam.Body.(syntax.Expr); ok {
		return child.value(body)
	}
	return child.returns(scan.returns)
}

func (f *logosChainFlow) signature(body syntax.Node, sig *Signature, recv *logosChainValue, args logosChainArgs) *logosChainValue {
	scan := f.check.logosChainBindings(body)
	bound := make(map[Object]*logosChainValue)
	if sig.Recv() != nil {
		bound[sig.Recv()] = recv
	}
	if ps := sig.Params(); ps != nil {
		for i := range ps.Len() {
			p := ps.At(i)
			if logosReferenceFree(p.Type()) {
				bound[p] = logosChainFresh
				continue
			}
			if sig.Variadic() && i == ps.Len()-1 && !args.spread && i < len(args.list) {
				bound[p] = logosChainAt(logosChainElemPath, logosChainResults(args.list[i:], f.value))
			} else {
				bound[p] = f.arg(args.list, i)
			}
		}
	}
	child := f.child(scan, bound, logosChainNamedResults(sig))
	if expr, ok := body.(syntax.Expr); ok {
		return child.value(expr)
	}
	return child.returns(scan.returns)
}

func (f *logosChainFlow) arg(args []syntax.Expr, i int) *logosChainValue {
	if i >= len(args) {
		return nil
	}
	return f.value(args[i])
}

func logosChainResults(results []syntax.Expr, made func(syntax.Expr) *logosChainValue) *logosChainValue {
	v := logosChainFresh
	for _, expr := range results {
		v = logosChainMerge(v, made(expr))
		if v == nil {
			break
		}
	}
	return v
}

// logosChainOperand summarizes the storage e reaches from the summaries of its
// operands. Forms it does not model are borrowed.
func (check *Checker) logosChainOperand(e syntax.Expr, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	switch x := syntax.Unparen(e).(type) {
	case *syntax.CompositeLit:
		return check.logosChainLiteral(x, value)
	case *syntax.SelectorExpr:
		if sel := check.Info.Selections[x]; sel != nil && sel.Kind() == FieldVal {
			return value(x.X).project(sel.Index())
		}
	case *syntax.Operation:
		if x.Y == nil && (x.Op == syntax.And || x.Op == syntax.Mul) {
			return value(x.X)
		}
	case *syntax.IndexExpr:
		return value(x.X).project(logosChainElemPath)
	case *syntax.SliceExpr:
		return value(x.X)
	case *syntax.TryExpr:
		return value(x.X)
	case *syntax.CallExpr:
		return check.logosChainCallValue(x, value)
	}
	return nil
}

func (check *Checker) logosChainRef(e syntax.Expr, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	if LogosReferenceFree(check.Info.TypeOf(e)) {
		return logosChainFresh
	}
	return value(e)
}

// logosChainCallValue: a call result is fresh only for a reference-free
// type, `make`, `new(T)`, or `new(expr)` carrying the expression's provenance.
// Other calls are borrowed on this path; the flow proves callee bodies.
func (check *Checker) logosChainCallValue(call *syntax.CallExpr, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	if check.logosChainConversion(call) {
		return value(call.ArgList[0])
	}
	if LogosReferenceFree(check.Info.TypeOf(call)) {
		return logosChainFresh
	}
	name, ok := syntax.Unparen(call.Fun).(*syntax.Name)
	if !ok {
		return nil
	}
	b, ok := check.Info.Uses[name].(*Builtin)
	if !ok {
		return nil
	}
	switch b.Name() {
	case "make":
		return logosChainFresh
	case "new":
		if len(call.ArgList) == 1 && !check.logosChainIsType(call.ArgList[0]) {
			return check.logosChainRef(call.ArgList[0], value)
		}
		return logosChainFresh
	default:
		return nil
	}
}

func (check *Checker) logosChainLiteral(lit *syntax.CompositeLit, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	t := check.logosUnderlying(lit)
	if ptr, ok := t.(*Pointer); ok {
		t = ptr.Elem().Underlying()
	}
	st, ok := t.(*Struct)
	if !ok {
		return check.logosChainElems(lit, t, value)
	}
	v := logosChainFresh
	set := func(i int, field func() *logosChainValue) {
		if i >= st.NumFields() || logosReferenceFree(st.Field(i).Type()) {
			return
		}
		f := field()
		if f == logosChainFresh {
			return
		}
		if v == logosChainFresh {
			v = &logosChainValue{fields: make(map[int]*logosChainValue)}
		}
		v.fields[i] = f
	}
	for i, expr := range lit.ElemList {
		switch el := expr.(type) {
		case *syntax.SpreadExpr:
			continue
		case *syntax.KeyValueExpr:
			key, ok := el.Key.(*syntax.Name)
			if !ok {
				continue
			}
			i = logosChainFieldIndex(st, key.Value)
			expr = el.Value
		}
		set(i, func() *logosChainValue { return value(expr) })
	}
	for _, sp := range check.Info.LogosSpreads[lit] {
		src := value(sp.Src)
		for _, name := range sp.Fields {
			set(logosChainFieldIndex(st, name), func() *logosChainValue { return check.logosChainSpreadField(src, sp.Src, name) })
		}
	}
	return v
}

// logosChainElems summarizes a slice, array or map literal: its new backing
// store is owned, while its elements and map keys keep their own ownership.
func (check *Checker) logosChainElems(lit *syntax.CompositeLit, t Type, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	_, isMap := t.(*Map)
	elem := logosChainFresh
	key := logosChainFresh
	for _, el := range lit.ElemList {
		if sp, ok := el.(*syntax.SpreadExpr); ok {
			src := value(sp.X)
			elem = logosChainMerge(elem, src.project(logosChainElemPath))
			if isMap {
				key = logosChainMerge(key, src.project([]int{logosChainKey}))
			}
			continue
		}
		if kv, ok := el.(*syntax.KeyValueExpr); ok {
			if isMap {
				key = logosChainMerge(key, check.logosChainRef(kv.Key, value))
			}
			el = kv.Value
		}
		elem = logosChainMerge(elem, check.logosChainRef(el, value))
	}
	if !isMap {
		return logosChainAt(logosChainElemPath, elem)
	}
	return logosChainPut(logosChainPut(logosChainFresh, logosChainKey, key), logosChainElem, elem)
}

func logosChainPut(v *logosChainValue, slot int, field *logosChainValue) *logosChainValue {
	if field.owned() {
		return v
	}
	if v == logosChainFresh {
		v = &logosChainValue{fields: make(map[int]*logosChainValue)}
	}
	v.fields[slot] = field
	return v
}

func logosChainFieldIndex(st *Struct, name string) int {
	i := 0
	for i < st.NumFields() && st.Field(i).Name() != name {
		i++
	}
	return i
}

func (check *Checker) logosChainSpreadField(src *logosChainValue, srcExpr syntax.Expr, name string) *logosChainValue {
	t := check.Info.TypeOf(srcExpr)
	if t == nil {
		return nil
	}
	t, _, _ = logosReadonlyBase(t)
	if b, isPtr := deref(t); isPtr {
		t, _, _ = logosReadonlyBase(b)
	}
	obj, index, _ := lookupFieldOrMethod(t, false, check.pkg, name, false)
	if _, ok := obj.(*Var); !ok {
		return nil
	}
	return src.project(index)
}

func (check *Checker) logosChainSlice(rx *operand, method string) (*Slice, bool) {
	rt, descendants, readonly := logosReadonlyBase(rx.typ())
	if obj, _, _ := lookupFieldOrMethod(rt, rx.mode() == variable, check.pkg, method, false); obj != nil {
		return nil, false
	}
	st, ok := Unalias(rt).(*Slice)
	if ok && (descendants || readonly) {
		st = NewSlice(logosWithReadonlyDescendants(st.Elem()))
	}
	return st, ok
}

func (check *Checker) logosChainMethod(x *operand, call *syntax.CallExpr, sel *syntax.SelectorExpr, elem Type) {
	method := sel.Sel.Value
	roots := check.logosChainRoots(sel.X)
	roots.src = sel.X
	fail := func() {
		x.mode_ = invalid
		x.expr = call
		x.typ_ = Typ[Invalid]
	}
	done := func(t Type) {
		x.mode_ = value
		x.expr = call
		x.typ_ = t
		check.hasCallOrRecv = true
	}
	args := call.ArgList
	switch method {
	case "filter", "find", "any", "all":
		if !check.logosChainArity(call, args, 1) {
			fail()
			return
		}
		u, _, ok := check.logosChainPred(args[0], elem, method, roots)
		if !ok {
			fail()
			return
		}
		_ = u
		switch method {
		case "filter":
			done(NewSlice(elem))
		case "find":
			done(logosWrapOption(elem))
		default:
			done(Typ[Bool])
		}
	case "map":
		if !check.logosChainArity(call, args, 1) {
			fail()
			return
		}
		u, _, ok := check.logosChainMapArg(args[0], elem, roots)
		if !ok {
			fail()
			return
		}
		done(NewSlice(u))
	case "sortBy":
		if !check.logosChainArity(call, args, 1) {
			fail()
			return
		}
		_, _, ok := check.logosChainKeyArg(args[0], elem, roots)
		if !ok {
			fail()
			return
		}
		check.logosWarnSideEffectBeforeSort(sel, sel.X)
		done(NewSlice(elem))
	case "first", "last":
		if !check.logosChainArity(call, args, 0) {
			fail()
			return
		}
		done(logosWrapOption(elem))
	case "get":
		if !check.logosChainArity(call, args, 1) {
			fail()
			return
		}
		if !check.logosChainIntArg(args[0], method) {
			fail()
			return
		}
		done(logosWrapOption(elem))
	case "take", "drop":
		if !check.logosChainArity(call, args, 1) {
			fail()
			return
		}
		if !check.logosChainIntArg(args[0], method) {
			fail()
			return
		}
		result := Type(NewSlice(elem))
		if _, descendants, readonly := logosReadonlyBase(check.Info.TypeOf(sel.X)); descendants || readonly {
			result = &ConstView{Elem: result}
		}
		done(result)
	case "sum":
		if !check.logosChainArity(call, args, 0) {
			fail()
			return
		}
		if b, ok := Unalias(elem).(*Basic); !ok || b.Info()&IsNumeric == 0 {
			check.errorf(call, IncompatibleAssign, "cannot sum non-numeric element type %s", elem)
			fail()
			return
		}
		done(elem)
	case "count":
		if len(args) == 0 {
			done(Typ[Int])
			return
		}
		if !check.logosChainArity(call, args, 1) {
			fail()
			return
		}
		if _, _, ok := check.logosChainPred(args[0], elem, method, roots); !ok {
			fail()
			return
		}
		done(Typ[Int])
	}
}

func (check *Checker) logosChainArity(call *syntax.CallExpr, args []syntax.Expr, want int) bool {
	if hasDots(call) {
		check.errorf(call, InvalidDotDotDot, "invalid use of ... in chain call to %s", call.Fun)
		return false
	}
	if len(args) != want {
		check.errorf(call, WrongArgCount, "wrong number of arguments in chain call to %s: have %d, want %d", call.Fun, len(args), want)
		return false
	}
	return true
}

func (check *Checker) logosChainIntArg(arg syntax.Expr, method string) bool {
	var op operand
	check.expr(nil, &op, arg)
	if !op.isValid() {
		return false
	}
	if b, ok := Unalias(op.typ()).(*Basic); !ok || b.Info()&IsInteger == 0 {
		check.errorf(&op, IncompatibleAssign, "chain %s index must be an integer, have %s", method, op.typ())
		return false
	}
	return true
}

func (check *Checker) logosChainPred(arg syntax.Expr, elem Type, method string, roots logosChainProtection) (Type, bool, bool) {
	if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok {
		return check.logosChainLambda(lam, elem, logosPredKind, roots)
	}
	return check.logosChainFuncArg(arg, elem, Typ[Bool], method)
}

func (check *Checker) logosChainMapArg(arg syntax.Expr, elem Type, roots logosChainProtection) (Type, bool, bool) {
	if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok {
		return check.logosChainLambda(lam, elem, logosMapKind, roots)
	}
	return check.logosChainFuncInfer(arg, elem)
}

func (check *Checker) logosChainKeyArg(arg syntax.Expr, elem Type, roots logosChainProtection) (Type, bool, bool) {
	if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok {
		return check.logosChainLambda(lam, elem, logosKeyKind, roots)
	}
	u, isTry, ok := check.logosChainFuncInfer(arg, elem)
	if !ok {
		return nil, false, false
	}
	if !logosOrderedKey(u) {
		check.errorf(arg, IncompatibleAssign, "chain sortBy key must be ordered, have %s", u)
		return nil, false, false
	}
	return u, isTry, true
}

type logosChainKind int

const (
	logosPredKind logosChainKind = iota
	logosMapKind
	logosKeyKind
)

func logosIsTryChain(call *syntax.CallExpr) *syntax.TryExpr {
	sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
	if !ok || sel.Sel == nil || !logosChainMethods[sel.Sel.Value] {
		return nil
	}
	for _, arg := range call.ArgList {
		if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok {
			if tb := LogosLambdaTry(lam); tb != nil {
				return tb
			}
		}
	}
	return nil
}

func LogosLambdaTry(lam *syntax.LambdaExpr) *syntax.TryExpr {
	if block, ok := lam.Body.(*syntax.BlockStmt); ok {
		return logosBlockTry(block)
	}
	if body, ok := lam.Body.(syntax.Expr); ok {
		tb, _ := syntax.Unparen(body).(*syntax.TryExpr)
		return tb
	}
	return nil
}

func logosBlockTry(block *syntax.BlockStmt) *syntax.TryExpr {
	var found *syntax.TryExpr
	syntax.Inspect(block, func(n syntax.Node) bool {
		if found != nil {
			return false
		}
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.TryExpr:
			found = n
			return false
		}
		return true
	})
	return found
}

func (check *Checker) logosChainNestedTry(body syntax.Node) {
	syntax.Inspect(body, func(n syntax.Node) bool {
		if _, ok := n.(*syntax.FuncLit); ok {
			return false
		}
		if call, ok := n.(*syntax.CallExpr); ok {
			if tb := logosIsTryChain(call); tb != nil {
				check.error(tb.Pos(), IncompatibleAssign, "[correctness::nested_try_capture] ? cannot propagate from a nested chain")
				return false
			}
		}
		return true
	})
}

func (check *Checker) logosChainLambda(lam *syntax.LambdaExpr, elem Type, kind logosChainKind, roots logosChainProtection) (Type, bool, bool) {
	if check.logosInPlace == nil {
		check.logosInPlace = make(map[*syntax.LambdaExpr]bool)
	}
	check.logosInPlace[lam] = true
	if len(lam.Params) != 1 {
		check.errorf(lam.Arrow, IncompatibleAssign, "chain lambda takes exactly one parameter, have %d", len(lam.Params))
		return nil, false, false
	}
	check.logosChainNestedTry(lam.Body)
	name := lam.Params[0]
	scope := NewScope(check.scope, lam.Pos(), endPos(lam.Body), "chain lambda")
	scope.isFunc = true
	p := NewParam(name.Pos(), check.pkg, name.Value, elem)
	check.declare(scope, name, p, name.Pos())
	roots.param = logosWritePath{root: p}
	saved := check.environment
	check.environment = environment{decl: check.decl, scope: scope, version: check.version, iota: check.iota, sig: check.sig}
	defer func() { check.environment = saved }()
	check.needsCleanup(&logosChainMutateDeferred{check: check, src: roots.src, param: p, body: lam.Body})
	if block, ok := lam.Body.(*syntax.BlockStmt); ok {
		u, isTry, ok := check.logosChainBlock(lam, scope, elem, kind, block)
		check.usage(scope)
		return u, isTry, ok
	}
	body, ok := lam.Body.(syntax.Expr)
	if !ok {
		check.error(lam.Body, InvalidSyntaxTree, "invalid chain lambda body")
		return nil, false, false
	}
	if t, ok := syntax.Unparen(body).(*syntax.TryExpr); ok {
		results, ok := check.logosTryResults(t)
		if !ok {
			return nil, false, false
		}
		if len(results) != 1 {
			check.errorf(t.Pos(), WrongResultCount, "chain lambda ? provides %d values, want 1", len(results))
			return nil, false, false
		}
		u := results[0].typ()
		if kind == logosPredKind {
			check.assignment(results[0], Typ[Bool], "chain predicate")
			check.usage(check.scope)
		}
		if kind == logosKeyKind && !logosOrderedKey(u) {
			check.errorf(body, IncompatibleAssign, "chain sortBy key must be ordered, have %s", u)
			return nil, false, false
		}
		if isUntyped(u) {
			u = Default(u)
		}
		check.usage(check.scope)
		return u, true, true
	}
	var op operand
	check.expr(nil, &op, body)
	if !op.isValid() {
		return nil, false, false
	}
	u := op.typ()
	if kind == logosPredKind {
		check.assignment(&op, Typ[Bool], "chain predicate")
		check.usage(scope)
		return Typ[Bool], false, true
	}
	if isUntyped(u) {
		if u == Typ[UntypedNil] {
			check.error(&op, UntypedNilUse, "cannot infer chain element type from nil")
			return nil, false, false
		}
		u = Default(u)
	}
	if kind == logosKeyKind && !logosOrderedKey(u) {
		check.errorf(&op, IncompatibleAssign, "chain sortBy key must be ordered, have %s", u)
		return nil, false, false
	}
	check.usage(scope)
	return u, false, true
}

func logosOrderedKey(u Type) bool {
	b, ok := Unalias(u).(*Basic)
	return ok && b.Info()&IsOrdered != 0
}

func (check *Checker) logosChainBlock(lam *syntax.LambdaExpr, scope *Scope, elem Type, kind logosChainKind, block *syntax.BlockStmt) (Type, bool, bool) {
	check.logosChainBlockTryForms(block)
	saved := check.environment.chainRets
	st := &chainReturnState{}
	check.environment.chainRets = st
	failed := !check.logosChainJumps(block)
	check.stmtList(0, block.List)
	check.environment.chainRets = saved
	if st.bad || failed {
		return nil, false, false
	}
	collected := st.ops
	if kind == logosPredKind {
		for _, op := range collected {
			check.assignment(op, Typ[Bool], "return statement")
		}
		if !check.isTerminatingResultBody(block) {
			check.error(block.Rbrace, MissingReturn, "missing return")
			return nil, false, false
		}
		return Typ[Bool], false, true
	}
	var types []Type
	for _, op := range collected {
		t := op.typ()
		if isUntyped(t) {
			if t == Typ[UntypedNil] {
				check.error(op.expr, UntypedNilUse, "cannot infer chain element type from nil")
				return nil, false, false
			}
			t = Default(t)
		}
		types = append(types, t)
	}
	if len(types) == 0 {
		check.error(block, IncompatibleAssign, "cannot infer chain element type: no return")
		return nil, false, false
	}
	mismatch := false
	for _, op := range collected {
		if ok, _ := op.assignableTo(check, types[0], nil); !ok {
			check.assignment(op, types[0], "return statement")
			mismatch = true
		}
	}
	if mismatch {
		return nil, false, false
	}
	if !check.isTerminatingResultBody(block) {
		check.error(block.Rbrace, MissingReturn, "missing return")
		return nil, false, false
	}
	if kind == logosKeyKind && !logosOrderedKey(types[0]) {
		check.errorf(block, IncompatibleAssign, "chain sortBy key must be ordered, have %s", types[0])
		return nil, false, false
	}
	return types[0], false, true
}

type chainReturnState struct {
	ops []*operand
	bad bool
}

var logosChainMutatingBuiltins = map[string]string{
	"append": "append to",
	"copy":   "copy into",
	"clear":  "clear",
	"delete": "delete from",
}

func (check *Checker) logosChainReturn(s *syntax.ReturnStmt) bool {
	st := check.environment.chainRets
	if st == nil {
		return false
	}
	results := syntax.UnpackListExpr(s.Results)
	if len(results) != 1 {
		check.errorf(s, WrongResultCount, "chain lambda return provides %d values, want 1", len(results))
		st.bad = true
		return true
	}
	var op operand
	check.expr(nil, &op, results[0])
	if !op.isValid() {
		st.bad = true
		return true
	}
	if _, ok := op.typ().(*Tuple); ok {
		check.error(results[0], WrongResultCount, "cannot infer chain element type from multi-value return")
		st.bad = true
		return true
	}
	st.ops = append(st.ops, &op)
	return true
}

func (check *Checker) logosChainBlockTryForms(block *syntax.BlockStmt) {
	syntax.Inspect(block, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.CallStmt:
			if n.Tok == syntax.Defer {
				if t, ok := syntax.Unparen(n.Call).(*syntax.TryExpr); ok {
					check.logosTryMisplaced(t)
				}
			}
		case *syntax.ErrdeferStmt:
			check.error(n, InvalidDefer, logosErrdeferNeedsError)
			check.logosErrdeferUse(n.Call)
		}
		return true
	})
}

func (check *Checker) logosChainNoMutate(roots logosChainProtection, body syntax.Node) {
	roots.scan = check.logosChainBindings(body)
	syntax.Inspect(body, func(n syntax.Node) bool {
		var targets []syntax.Expr
		switch n := n.(type) {
		case *syntax.AssignStmt:
			if n.Op != syntax.Def {
				targets = syntax.UnpackListExpr(n.Lhs)
			}
		case *syntax.RangeClause:
			if !n.Def {
				targets = syntax.UnpackListExpr(n.Lhs)
			}
		case *syntax.CallExpr:
			check.logosChainMutatingCall(n, roots)
		}
		for _, lhs := range targets {
			if logosChainHits(check.logosWritePath(lhs), roots) {
				check.errorf(lhs, IncompatibleAssign, "%s cannot assign to chain receiver or parameter", logosChainMutation)
			}
		}
		return true
	})
}

func (check *Checker) logosChainMutatingCall(call *syntax.CallExpr, roots logosChainProtection) {
	if check.logosChainConversion(call) {
		return
	}
	check.logosChainMethodsCalled(call.Fun, roots.scan.assigned, make(map[Object]bool), func(sel *syntax.SelectorExpr) {
		check.logosChainMethodReceiver(sel, call, roots)
	})
	name, ok := syntax.Unparen(call.Fun).(*syntax.Name)
	if !ok || len(call.ArgList) == 0 {
		return
	}
	verb, mutating := logosChainMutatingBuiltins[name.Value]
	_, builtin := check.Info.Uses[name].(*Builtin)
	if mutating && builtin && logosChainHits(check.logosContentsPath(call.ArgList[0]), roots) {
		check.errorf(call.ArgList[0], IncompatibleAssign, "%s cannot %s chain receiver or parameter", logosChainMutation, verb)
	}
}

func (check *Checker) logosChainMethodsCalled(fun syntax.Expr, assigned map[Object][]syntax.Expr, seen map[Object]bool, visit func(*syntax.SelectorExpr)) {
	if fun == nil {
		return
	}
	switch f := syntax.Unparen(fun).(type) {
	case *syntax.Name:
		obj := check.Info.Uses[f]
		if seen[obj] {
			return
		}
		seen[obj] = true
		for _, rhs := range assigned[obj] {
			check.logosChainMethodsCalled(rhs, assigned, seen, visit)
		}
	case *syntax.CallExpr:
		if check.logosChainConversion(f) {
			check.logosChainMethodsCalled(f.ArgList[0], assigned, seen, visit)
		}
	default:
		if sel := logosChainSelector(f); sel != nil {
			visit(sel)
		}
	}
}

func (check *Checker) logosChainMethodReceiver(f *syntax.SelectorExpr, call *syntax.CallExpr, roots logosChainProtection) {
	selection := check.Info.Selections[f]
	if selection == nil || selection.Kind() == FieldVal {
		return
	}
	recv := f.X
	if selection.Kind() == MethodExpr {
		if len(call.ArgList) == 0 {
			return
		}
		recv = call.ArgList[0]
	}
	method := selection.Obj().(*Func)
	path := selection.Index()
	if !method.hasPtrRecv() {
		return
	}
	v := check.logosChainReceiverValue(recv, roots, path[:len(path)-1])
	if v.owned() {
		return
	}
	local := check.logosChainOwnReceiver(recv, selection, roots)
	if local && LogosReferenceFree(selection.Recv()) {
		return
	}
	if check.logosSamePackagePointerMethod(method) {
		if v != nil || local {
			check.needsCleanup(&logosChainOwnDeferred{check: check, fn: method, pos: call.Pos(), summary: v, slots: true})
		} else {
			check.logosDeferChainReadonlyCheck(method, call.Pos(), method.Name())
		}
	} else if !check.logosReceiverReadonly(method) {
		check.errorf(call, IncompatibleAssign, "%s cannot call mutating method %s on chain receiver or parameter", logosChainMutation, method.Name())
	}
}

func (check *Checker) logosChainReceiverValue(recv syntax.Expr, roots logosChainProtection, fields []int) *logosChainValue {
	flow := check.logosChainFlow(roots.scan)
	flow.recv = roots.receiver
	flow.param = roots.param.root
	flow.produced = roots.produced
	return flow.value(recv).project(fields)
}

func (check *Checker) logosChainOwnReceiver(recv syntax.Expr, selection *Selection, roots logosChainProtection) bool {
	name, ok := syntax.Unparen(recv).(*syntax.Name)
	if !ok || selection.Kind() != MethodVal {
		return false
	}
	obj, ok := check.Info.Uses[name].(*Var)
	if !ok || obj == roots.param.root || obj == roots.receiver.root {
		return false
	}
	index := selection.Index()
	_, ptr := logosChainUnder(selection.Recv()).(*Pointer)
	return !ptr && logosChainEmbedsOwn(selection.Recv(), index[:len(index)-1])
}

func logosChainUnder(t Type) Type {
	t, _, _ = logosReadonlyBase(t)
	return Unalias(t).Underlying()
}

func logosChainEmbedsOwn(t Type, index []int) bool {
	for _, i := range index {
		st, ok := logosChainUnder(t).(*Struct)
		if !ok {
			return false
		}
		t = st.Field(i).Type()
		if _, ok := logosChainUnder(t).(*Pointer); ok {
			return false
		}
	}
	return true
}

func (check *Checker) logosChainOwnStorage(fn *Func, summary *logosChainValue, slots bool, seen map[*Func]bool) bool {
	fn = fn.Origin()
	if seen[fn] {
		return true
	}
	seen[fn] = true
	defer delete(seen, fn)
	if check.logosReceiverReadonly(fn) {
		return true
	}
	sig, _ := fn.Type().(*Signature)
	body := check.logosChainMethodBody(fn)
	if sig == nil || sig.Recv() == nil || body == nil {
		return false
	}
	recv := sig.Recv()
	scan := check.logosChainScanBody(body, sig, nil)
	v := &logosChainRecvView{check: check, recv: recv, summary: summary, slots: slots, tainted: make(map[Object]bool), seen: seen, assigned: scan.assigned}
	v.flow = check.logosChainFlow(scan)
	v.flow.param = recv
	v.propagateBorrows(scan.stores(recv))
	ok := true
	syntax.Inspect(body, func(n syntax.Node) bool {
		if !ok {
			return false
		}
		switch n := n.(type) {
		case *syntax.AssignStmt:
			if n.Op == syntax.Def {
				return true
			}
			for _, lhs := range syntax.UnpackListExpr(n.Lhs) {
				if !v.write(lhs) {
					ok = false
				}
			}
		case *syntax.CallExpr:
			if !v.call(n) {
				ok = false
			}
		}
		return ok
	})
	return ok
}

func (v *logosChainRecvView) borrowsStore(st logosChainStore) bool {
	if len(st.rhsPath) == 0 {
		return v.borrows(st.rhs)
	}
	obj, path, _, ok := v.check.logosChainStoreTarget(st.rhs)
	if ok && obj == v.recv {
		return !v.summary.project(slices.Concat(path, st.rhsPath)).owned()
	}
	if ok && v.tainted[obj] {
		return true
	}
	return v.borrows(st.rhs) || !v.flow.value(st.rhs).project(st.rhsPath).owned()
}

func (v *logosChainRecvView) propagateBorrows(stores []logosChainStore) {
	for changed := true; changed; {
		changed = false
		v.flow.produced = v.summary
		clear(v.flow.memo)
		for _, st := range stores {
			if st.rhs == nil {
				if v.summary.project(st.path) != nil {
					v.summary = logosChainMerge(v.summary, logosChainAt(st.path, nil))
					changed = true
				}
				continue
			}
			rv := v.flow.value(st.rhs)
			if len(st.rhsPath) != 0 {
				rv = rv.project(st.rhsPath)
			}
			if v.borrowsStore(st) || !rv.owned() {
				if v.summary.project(st.path) != nil {
					v.summary = logosChainMerge(v.summary, logosChainAt(st.path, nil))
					changed = true
				}
				continue
			}
			if cur := v.summary.project(st.path); cur == nil || !cur.owned() {
				f := rv
				if st.fromElem {
					f = f.project(logosChainElemPath)
				}
				if ns := logosChainSet(v.summary, st.path, f); ns != nil && ns.project(st.path).owned() {
					v.summary = ns
					changed = true
				}
			}
		}
		for obj, sources := range v.assigned {
			if v.tainted[obj] || (v.flow.lookup(obj).owned() && !slices.ContainsFunc(sources, v.borrows)) {
				continue
			}
			v.tainted[obj] = true
			changed = true
		}
	}
}

func (v *logosChainRecvView) borrows(e syntax.Expr) bool {
	check := v.check
	if e == nil || LogosReferenceFree(check.Info.TypeOf(e)) {
		return false
	}
	if sel := logosChainSelector(e); sel != nil {
		if selection := check.Info.Selections[sel]; selection != nil && selection.Kind() == MethodVal {
			return v.borrows(sel.X)
		}
	}
	switch x := syntax.Unparen(e).(type) {
	case *syntax.Name:
		obj := check.Info.Uses[x]
		if v.tainted[obj] {
			return true
		}
		return obj == v.recv && (!v.slots || !v.summary.owned())
	case *syntax.CallExpr:
		if check.logosChainConversion(x) && len(x.ArgList) == 1 {
			return v.borrows(x.ArgList[0])
		}
	}
	obj, path, _, ok := check.logosChainStoreTarget(e)
	if ok && obj == v.recv {
		return !v.summary.project(path).owned()
	}
	return ok && v.tainted[obj]
}

func logosChainContainer(e syntax.Expr) syntax.Expr {
	switch x := syntax.Unparen(e).(type) {
	case *syntax.SelectorExpr:
		return x.X
	case *syntax.IndexExpr:
		return x.X
	case *syntax.SliceExpr:
		return x.X
	case *syntax.Operation:
		if x.Y == nil && x.Op == syntax.Mul {
			return x.X
		}
	}
	return nil
}

func (v *logosChainRecvView) storageOwned(e syntax.Expr) bool {
	switch x := syntax.Unparen(e).(type) {
	case *syntax.Name:
		obj := v.check.Info.Uses[x]
		if obj == v.recv {
			return v.slots
		}
		if v.flow.scan.defined[obj] && logosChainSharesStorage(obj.Type()) {
			return v.flow.lookup(obj) != nil
		}
		return obj != nil && !v.tainted[obj]
	case *syntax.Operation:
		if x.Y == nil && x.Op == syntax.Mul {
			if name, ok := syntax.Unparen(x.X).(*syntax.Name); ok && v.check.Info.Uses[name] == v.recv {
				return v.slots
			}
		}
	}
	obj, path, _, ok := v.check.logosChainStoreTarget(e)
	if ok && obj == v.recv {
		return v.summary.project(path) != nil
	}
	if ok && v.tainted[obj] {
		return v.flow.value(e) != nil
	}
	return !v.check.logosChainMentions(e, v.recv, v.tainted)
}

func (v *logosChainRecvView) write(lhs syntax.Expr) bool {
	if !v.check.logosChainMentions(lhs, v.recv, v.tainted) {
		return true
	}
	if name, ok := syntax.Unparen(lhs).(*syntax.Name); ok {
		obj := v.check.Info.Uses[name]
		if obj == v.recv {
			return true
		}
		return !v.tainted[obj]
	}
	base := logosChainContainer(lhs)
	if base == nil {
		return false
	}
	return v.storageOwned(base)
}

func (check *Checker) logosChainMentions(e syntax.Expr, recv *Var, tainted map[Object]bool) bool {
	found := false
	syntax.Inspect(e, func(n syntax.Node) bool {
		name, ok := n.(*syntax.Name)
		if !ok || found {
			return !found
		}
		obj := check.Info.Uses[name]
		if obj == recv || tainted[obj] {
			found = true
		}
		return !found
	})
	return found
}

type logosChainRecvView struct {
	check    *Checker
	recv     *Var
	summary  *logosChainValue
	slots    bool
	tainted  map[Object]bool
	seen     map[*Func]bool
	assigned map[Object][]syntax.Expr
	flow     *logosChainFlow
}

func (v *logosChainRecvView) call(call *syntax.CallExpr) bool {
	if v.check.logosChainConversion(call) {
		return true
	}
	valid := true
	v.check.logosChainMethodsCalled(call.Fun, v.assigned, make(map[Object]bool), func(sel *syntax.SelectorExpr) {
		selection := v.check.Info.Selections[sel]
		if selection == nil || selection.Kind() == FieldVal {
			return
		}
		recv := sel.X
		if selection.Kind() == MethodExpr && len(call.ArgList) > 0 {
			recv = call.ArgList[0]
		}
		if !v.method(selection, recv) {
			valid = false
		}
	})
	if !valid {
		return false
	}
	for _, arg := range call.ArgList {
		if v.borrows(arg) {
			return false
		}
	}
	return true
}

func (v *logosChainRecvView) method(selection *Selection, recvExpr syntax.Expr) bool {
	method, _ := selection.Obj().(*Func)
	if method == nil {
		return false
	}
	index := selection.Index()
	proj := v.flow.value(recvExpr).project(index[:len(index)-1])
	if proj.owned() {
		return true
	}
	slots := proj != nil || (logosChainEmbedsOwn(selection.Recv(), index[:len(index)-1]) && v.storageOwned(recvExpr))
	return v.check.logosChainOwnStorage(method, proj, slots, v.seen)
}

func (check *Checker) logosChainMethodBody(fn *Func) *syntax.BlockStmt {
	if fn.Pkg() != check.pkg || check.conf.IgnoreFuncBodies {
		return nil
	}
	di := check.objMap[fn]
	if di == nil || di.fdecl == nil {
		return nil
	}
	return di.fdecl.Body
}

type logosChainOwnDeferred struct {
	check   *Checker
	fn      *Func
	pos     syntax.Pos
	summary *logosChainValue
	slots   bool
}

func (d *logosChainOwnDeferred) cleanup() {
	if !d.check.logosChainOwnStorage(d.fn, d.summary, d.slots, make(map[*Func]bool)) {
		d.check.errorf(d.pos, IncompatibleAssign, "%s cannot call mutating method %s on chain receiver or parameter", logosChainMutation, d.fn.Name())
	}
}

type logosChainMutateDeferred struct {
	check *Checker
	src   syntax.Expr
	param Object
	body  syntax.Node
}

func (d *logosChainMutateDeferred) cleanup() {
	if d == nil || d.check == nil || d.body == nil {
		return
	}
	roots := d.check.logosChainRoots(d.src)
	roots.param = logosWritePath{root: d.param}
	d.check.logosChainNoMutate(roots, d.body)
}

func logosChainHits(target logosWritePath, roots logosChainProtection) bool {
	return logosWriteHits(roots.receiver, target) || logosWriteHits(roots.param, target)
}

func (check *Checker) logosChainFuncArg(arg syntax.Expr, elem, want Type, method string) (Type, bool, bool) {
	var op operand
	check.expr(nil, &op, arg)
	if !op.isValid() {
		return nil, false, false
	}
	sig, ok := Unalias(op.typ()).(*Signature)
	if !ok || sig.Params().Len() != 1 {
		check.errorf(arg, IncompatibleAssign, "chain %s needs func with one parameter, have %s", method, op.typ())
		return nil, false, false
	}
	fn := NewSignatureType(nil, nil, nil, NewTuple(NewParam(nopos, check.pkg, "", elem)), NewTuple(NewParam(nopos, check.pkg, "", want)), false)
	check.assignment(&op, fn, "chain "+method)
	return want, false, op.isValid()
}

func (check *Checker) logosWarnSideEffectBeforeSort(sel *syntax.SelectorExpr, recv syntax.Expr) {
	for _, lam := range logosPrefixLambdas(recv) {
		if logosLambdaHasImpureCall(check, lam) {
			check.softErrorf(sel.Sel, IncompatibleAssign, "%s chain lambda with a call of unknown purity before sortBy", logosSideEffectBeforeSort)
			return
		}
	}
}

func logosPrefixLambdas(recv syntax.Expr) []*syntax.LambdaExpr {
	var lams []*syntax.LambdaExpr
	for {
		call, ok := syntax.Unparen(recv).(*syntax.CallExpr)
		if !ok {
			return lams
		}
		sel, ok := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
		if !ok || sel.Sel == nil || !logosChainMethods[sel.Sel.Value] {
			return lams
		}
		for _, arg := range call.ArgList {
			if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok {
				lams = append(lams, lam)
			}
		}
		recv = sel.X
	}
}

func logosLambdaHasImpureCall(check *Checker, lam *syntax.LambdaExpr) bool {
	found := false
	syntax.Inspect(lam.Body, func(n syntax.Node) bool {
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
		if !logosKnownPureCall(check, call) {
			found = true
			return false
		}
		return true
	})
	return found
}

func logosKnownPureCall(check *Checker, call *syntax.CallExpr) bool {
	name, ok := syntax.Unparen(call.Fun).(*syntax.Name)
	if !ok {
		return false
	}
	obj := check.lookup(name.Value)
	if obj == nil {
		return false
	}
	if _, ok := obj.(*TypeName); ok {
		return true
	}
	if b, ok := obj.(*Builtin); ok {
		switch b.Name() {
		case "copy", "clear", "delete", "append", "panic", "recover", "print", "println":
			return false
		}
		return true
	}
	return false
}

func (check *Checker) logosChainFuncInfer(arg syntax.Expr, elem Type) (Type, bool, bool) {
	var op operand
	check.expr(nil, &op, arg)
	if !op.isValid() {
		return nil, false, false
	}
	sig, ok := Unalias(op.typ()).(*Signature)
	if !ok || sig.Params().Len() != 1 || sig.Results().Len() != 1 {
		check.errorf(arg, IncompatibleAssign, "chain map needs func with one parameter and one result, have %s", op.typ())
		return nil, false, false
	}
	u := sig.Results().At(0).Type()
	fn := NewSignatureType(nil, nil, nil, NewTuple(NewParam(nopos, check.pkg, "", elem)), NewTuple(NewParam(nopos, check.pkg, "", u)), false)
	check.assignment(&op, fn, "chain map")
	return u, false, op.isValid()
}
