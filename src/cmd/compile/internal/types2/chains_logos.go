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
// Field logosChainElem summarizes the elements and keys of a container.
type logosChainValue struct {
	fields map[int]*logosChainValue
}

var logosChainFresh = &logosChainValue{}

const logosChainElem = -1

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

type logosChainStore struct {
	path []int
	rhs  syntax.Expr
}

// logosChainScan holds a lambda body's bindings. Stores into a local's own
// fields stay with that local; every other reference-bearing store is shared.
type logosChainScan struct {
	assigned map[Object][]syntax.Expr
	stored   map[Object][]logosChainStore
	ranged   map[Object][]syntax.Expr
	shared   []syntax.Expr
	defined  map[Object]bool
	escaped  map[Object]bool
	returns  []syntax.Expr
}

func (s *logosChainScan) local(obj Object, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	v := logosChainResults(s.assigned[obj], value)
	for _, x := range s.ranged[obj] {
		if v == nil {
			return nil
		}
		v = logosChainMerge(v, value(x).project(logosChainElemPath))
	}
	for _, st := range s.stored[obj] {
		if v == nil {
			return nil
		}
		var f *logosChainValue
		if st.rhs != nil {
			f = value(st.rhs)
		}
		v = logosChainMerge(v, logosChainAt(st.path, f))
	}
	return v
}

func (s *logosChainScan) leaks(value func(syntax.Expr) *logosChainValue) bool {
	for _, rhs := range s.shared {
		if rhs == nil || !value(rhs).owned() {
			return true
		}
	}
	return false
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

func (check *Checker) logosChainCallCapture(escaped map[Object]bool, call *syntax.CallExpr) {
	if check.logosChainConversion(call) {
		return
	}
	if name, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
		if b, ok := check.Info.Uses[name].(*Builtin); ok && b.Name() != "append" && b.Name() != "copy" {
			return
		}
	}
	if sel := logosCallSelector(call.Fun); sel != nil && check.logosChainPassesReceiver(sel) {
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
	s := &logosChainScan{
		assigned: make(map[Object][]syntax.Expr),
		stored:   make(map[Object][]logosChainStore),
		ranged:   make(map[Object][]syntax.Expr),
		defined:  make(map[Object]bool),
		escaped:  make(map[Object]bool),
	}
	if body == nil {
		return s
	}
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
	return s
}

func (check *Checker) logosChainBind(s *logosChainScan, n syntax.Node, nested bool) {
	switch n := n.(type) {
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
		for _, le := range syntax.UnpackListExpr(n.Lhs) {
			name, ok := syntax.Unparen(le).(*syntax.Name)
			if !ranged || !ok {
				check.logosChainBindTarget(s, le, nil)
				continue
			}
			if obj := check.logosChainDefine(s, name); obj != nil {
				s.ranged[obj] = append(s.ranged[obj], n.X)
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
	if root, path := check.logosChainOwnPath(lhs); root != nil {
		s.stored[root] = append(s.stored[root], logosChainStore{path: path, rhs: rhs})
		return
	}
	s.shared = append(s.shared, rhs)
}

func (check *Checker) logosChainBindName(s *logosChainScan, name *syntax.Name, entry syntax.Expr) {
	if obj := check.logosChainDefine(s, name); obj != nil {
		s.assigned[obj] = append(s.assigned[obj], entry)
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

// logosChainOwnPath returns the local and field path of a store that writes
// only that local's own storage, or nil if the store crosses a reference.
func (check *Checker) logosChainOwnPath(e syntax.Expr) (Object, []int) {
	var path []int
	for {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.Name:
			return check.Info.Uses[x], path
		case *syntax.SelectorExpr:
			sel := check.Info.Selections[x]
			if sel == nil || sel.Kind() != FieldVal || sel.Indirect() {
				return nil, nil
			}
			path = slices.Concat(sel.Index(), path)
			e = x.X
		default:
			return nil, nil
		}
	}
}

type logosChainProducedFlow struct {
	check  *Checker
	scan   *logosChainScan
	leaked bool
	memo   map[Object]*logosChainValue
}

func (f *logosChainProducedFlow) made(e syntax.Expr) *logosChainValue {
	if e == nil {
		return nil
	}
	name, ok := syntax.Unparen(e).(*syntax.Name)
	if !ok {
		return f.check.logosChainOperand(e, f.made)
	}
	obj := f.check.Info.Uses[name]
	if v, known := f.memo[obj]; known {
		return v
	}
	if f.leaked || !f.scan.defined[obj] || f.scan.escaped[obj] {
		return nil
	}
	f.memo[obj] = nil
	f.memo[obj] = f.scan.local(obj, f.made)
	return f.memo[obj]
}

func (check *Checker) logosChainProduces(arg syntax.Expr, paramOwned *logosChainValue) *logosChainValue {
	lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr)
	if !ok {
		return check.logosChainMapsDeclared(arg, paramOwned)
	}
	scan := check.logosChainBindings(lam.Body)
	var param Object
	if len(lam.Params) > 0 {
		param = check.Info.Defs[lam.Params[0]]
	}
	flow := func(leaked bool) *logosChainProducedFlow {
		f := &logosChainProducedFlow{check: check, scan: scan, leaked: leaked, memo: make(map[Object]*logosChainValue)}
		if param != nil {
			f.memo[param] = paramOwned
		}
		return f
	}
	f := flow(false)
	if scan.leaks(f.made) {
		f = flow(true)
	}
	if body, ok := lam.Body.(syntax.Expr); ok {
		return f.made(body)
	}
	return logosChainResults(scan.returns, f.made)
}

// logosChainMapsDeclared summarizes a map stage whose function is not a
// lambda: its result may alias the element it receives.
func (check *Checker) logosChainMapsDeclared(fn syntax.Expr, paramOwned *logosChainValue) *logosChainValue {
	sig, _ := check.logosUnderlying(fn).(*Signature)
	if sig == nil || sig.Params().Len() != 1 || !check.logosChainDeclaredCallee(fn) {
		return nil
	}
	if paramOwned.owned() || LogosReferenceFree(sig.Params().At(0).Type()) {
		return logosChainFresh
	}
	return nil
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

// logosChainCallValue owns a call result only when the call allocates, the
// result holds no references, or every reference the result could alias is
// owned: the callee's storage, a reference receiver and each argument.
func (check *Checker) logosChainCallValue(call *syntax.CallExpr, value func(syntax.Expr) *logosChainValue) *logosChainValue {
	if check.logosChainConversion(call) {
		return value(call.ArgList[0])
	}
	if LogosReferenceFree(check.Info.TypeOf(call)) {
		return logosChainFresh
	}
	if name, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
		if b, ok := check.Info.Uses[name].(*Builtin); ok && b.Name() != "append" {
			if b.Name() == "new" || b.Name() == "make" {
				return logosChainFresh
			}
			return nil
		}
	}
	if !check.logosChainCalleeOwned(call.Fun, value) {
		return nil
	}
	for _, arg := range call.ArgList {
		if !check.logosChainRef(arg, value).owned() {
			return nil
		}
	}
	return logosChainFresh
}

func (check *Checker) logosChainCalleeOwned(fun syntax.Expr, value func(syntax.Expr) *logosChainValue) bool {
	sel := logosCallSelector(fun)
	selection := check.Info.Selections[sel]
	switch {
	case selection == nil && check.logosChainDeclaredCallee(fun):
		return true
	case selection == nil, selection.Kind() == FieldVal:
		return check.logosChainRef(fun, value).owned()
	case selection.Kind() == MethodVal && check.logosChainPassesReceiver(sel):
		return check.logosChainRef(sel.X, value).owned()
	}
	return true
}

// logosChainDeclaredCallee reports whether fun names a declared function or
// builtin, which carries no storage of its own.
func (check *Checker) logosChainDeclaredCallee(fun syntax.Expr) bool {
	fun = syntax.Unparen(fun)
	if ix, ok := fun.(*syntax.IndexExpr); ok {
		fun = syntax.Unparen(ix.X)
	}
	if sel, ok := fun.(*syntax.SelectorExpr); ok && check.logosQualified(sel) {
		fun = sel.Sel
	}
	name, ok := fun.(*syntax.Name)
	if !ok {
		return false
	}
	switch check.Info.Uses[name].(type) {
	case *Func, *Builtin:
		return true
	}
	return false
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
	_, keyed := t.(*Map)
	elem := logosChainFresh
	for _, el := range lit.ElemList {
		if kv, ok := el.(*syntax.KeyValueExpr); ok {
			if keyed {
				elem = logosChainMerge(elem, check.logosChainRef(kv.Key, value))
			}
			el = kv.Value
		}
		elem = logosChainMerge(elem, check.logosChainRef(el, value))
	}
	return logosChainAt(logosChainElemPath, elem)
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
	defer check.logosChainNoMutate(roots, lam.Body)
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
	check.logosChainMethodsCalled(call.Fun, call, roots, make(map[Object]bool))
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

func (check *Checker) logosChainMethodsCalled(fun syntax.Expr, call *syntax.CallExpr, roots logosChainProtection, seen map[Object]bool) {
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
		for _, rhs := range roots.scan.assigned[obj] {
			check.logosChainMethodsCalled(rhs, call, roots, seen)
		}
	case *syntax.CallExpr:
		if check.logosChainConversion(f) {
			check.logosChainMethodsCalled(f.ArgList[0], call, roots, seen)
		}
	default:
		if sel := logosCallSelector(f); sel != nil {
			check.logosChainMethodReceiver(sel, call, roots)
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
	if check.logosSamePackagePointerMethod(method) {
		if v != nil || check.logosChainOwnReceiver(recv, selection, roots) {
			check.needsCleanup(&logosChainOwnDeferred{check: check, fn: method, pos: call.Pos()})
		} else {
			check.logosDeferChainReadonlyCheck(method, call.Pos(), method.Name())
		}
	} else if !check.logosReceiverReadonly(method) {
		check.errorf(call, IncompatibleAssign, "%s cannot call mutating method %s on chain receiver or parameter", logosChainMutation, method.Name())
	}
}

type logosChainReceiverFlow struct {
	check  *Checker
	roots  logosChainProtection
	leaked bool
	memo   map[Object]*logosChainValue
}

func (f *logosChainReceiverFlow) value(e syntax.Expr) *logosChainValue {
	if e == nil {
		return logosChainFresh
	}
	path := f.check.logosWritePath(e)
	if path.root != nil && path.root == f.roots.receiver.root {
		if logosWriteHits(f.roots.receiver, path) {
			return nil
		}
		return logosChainFresh
	}
	name, ok := syntax.Unparen(e).(*syntax.Name)
	if !ok {
		return f.check.logosChainOperand(e, f.value)
	}
	if path.root == f.roots.param.root && path.root != nil {
		return f.roots.produced
	}
	if v, known := f.memo[path.root]; known {
		return v
	}
	if LogosReferenceFree(f.check.Info.TypeOf(name)) {
		return logosChainFresh
	}
	if f.leaked {
		return nil
	}
	f.memo[path.root] = logosChainFresh
	f.memo[path.root] = f.roots.scan.local(path.root, f.value)
	return f.memo[path.root]
}

func (check *Checker) logosChainReceiverValue(recv syntax.Expr, roots logosChainProtection, fields []int) *logosChainValue {
	flow := &logosChainReceiverFlow{check: check, roots: roots, memo: make(map[Object]*logosChainValue)}
	if roots.scan.leaks(flow.value) {
		flow = &logosChainReceiverFlow{check: check, roots: roots, leaked: true, memo: make(map[Object]*logosChainValue)}
	}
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

// logosChainOwnStorage reports whether fn, called on a receiver whose own
// storage is a fresh copy, writes no storage reachable through that receiver's
// references.
func (check *Checker) logosChainOwnStorage(fn *Func, seen map[*Func]bool) bool {
	fn = fn.Origin()
	if seen[fn] {
		return true
	}
	seen[fn] = true
	if check.logosReceiverReadonly(fn) {
		return true
	}
	sig, _ := fn.Type().(*Signature)
	body := check.logosChainMethodBody(fn)
	if sig == nil || sig.Recv() == nil || body == nil {
		return false
	}
	recv := sig.Recv()
	own := true
	syntax.Inspect(body, func(n syntax.Node) bool {
		if !own {
			return false
		}
		switch n := n.(type) {
		case *syntax.SelectorExpr:
			if name, ok := syntax.Unparen(n.X).(*syntax.Name); ok && check.Info.Uses[name] == recv {
				own = check.logosChainOwnSelect(n, seen)
				return false
			}
		case *syntax.Name:
			own = check.Info.Uses[n] != recv
		}
		return own
	})
	return own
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

func (check *Checker) logosChainOwnSelect(sel *syntax.SelectorExpr, seen map[*Func]bool) bool {
	s := check.Info.Selections[sel]
	if s == nil {
		return false
	}
	t := s.Recv()
	if p, ok := logosChainUnder(t).(*Pointer); ok {
		t = p.Elem()
	}
	index := s.Index()
	if !logosChainEmbedsOwn(t, index[:len(index)-1]) {
		return false
	}
	switch s.Kind() {
	case FieldVal:
		return logosReferenceFree(s.Obj().Type())
	case MethodVal:
		m, _ := s.Obj().(*Func)
		if m == nil {
			return false
		}
		sig, _ := m.Type().(*Signature)
		return sig != nil && sig.Recv() != nil && (logosReferenceFree(sig.Recv().Type()) || check.logosChainOwnStorage(m, seen))
	}
	return false
}

type logosChainOwnDeferred struct {
	check *Checker
	fn    *Func
	pos   syntax.Pos
}

func (d *logosChainOwnDeferred) cleanup() {
	if !d.check.logosChainOwnStorage(d.fn, make(map[*Func]bool)) {
		d.check.errorf(d.pos, IncompatibleAssign, "%s cannot call mutating method %s on chain receiver or parameter", logosChainMutation, d.fn.Name())
	}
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
