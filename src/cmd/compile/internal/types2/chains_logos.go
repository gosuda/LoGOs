// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"go/constant"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"

	"cmd/compile/internal/syntax"
	. "internal/types/errors"
)

const logosChainMutation = "[correctness::const_view_mutation]"

const logosSideEffectBeforeSort = "[suspicious::side_effect_before_sort]"

const logosChainJump = "[correctness::chain_jump] jump must not cross a chain lambda boundary"

const logosChainPasses = 8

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
	cutoff          syntax.Pos
	encl            *syntax.BlockStmt
	source          Type
	exitCall        *syntax.CallExpr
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
	return logosChainProtection{receiver: check.logosWritePath(e), source: check.Info.TypeOf(e)}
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
	path      []int
	rhsPath   []int
	rhs       syntax.Expr
	fromElem  bool
	pos       syntax.Pos
	deref     bool
	exact     bool
	deferCall *syntax.CallExpr
}

type logosChainUse struct {
	expr syntax.Expr
	slot int
}

type logosChainScan struct {
	assigned      map[Object][]syntax.Expr
	stored        map[Object][]logosChainStore
	ranged        map[Object][]logosChainUse
	defined       map[Object]bool
	escaped       map[Object]bool
	returns       []syntax.Expr
	parent        map[Object]Object
	active        map[syntax.Node]bool
	calls         map[*syntax.CallExpr][]syntax.Expr
	deferred      map[*syntax.CallExpr]bool
	links         []logosChainLink
	body          syntax.Node
	literals      map[*syntax.CompositeLit]Object
	synthetic     map[Object]bool
	commBefore    map[syntax.Pos]map[syntax.Pos]bool
	methodValues  map[*syntax.SelectorExpr]syntax.Pos
	loopSelectors map[*syntax.SelectorExpr]bool
}

type logosChainLink struct {
	alias     Object
	aliasPath []int
	root      Object
	path      []int
}

type logosChainLinkKey struct {
	alias     Object
	root      Object
	aliasPath string
	path      string
}

func logosChainPathKey(path []int) string {
	var b strings.Builder
	for _, i := range path {
		b.WriteString(strconv.Itoa(i))
		b.WriteByte(',')
	}
	return b.String()
}

func (s *logosChainScan) pruneLinks() {
	if len(s.links) == 0 {
		return
	}
	seen := make(map[logosChainLinkKey]bool)
	out := s.links[:0]
	for _, link := range s.links {
		alias := s.find(link.alias)
		root := s.find(link.root)
		if alias == root && slices.Equal(link.aliasPath, link.path) {
			continue
		}
		key := logosChainLinkKey{
			alias:     alias,
			root:      root,
			aliasPath: logosChainPathKey(link.aliasPath),
			path:      logosChainPathKey(link.path),
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, link)
	}
	s.links = out
}

func (s *logosChainScan) forwardStores(obj Object, st logosChainStore, seen map[int]bool) {
	root := s.find(obj)
	s.stored[obj] = append(s.stored[obj], st)
	for i, link := range s.links {
		if seen[i] || s.find(link.alias) != root {
			continue
		}
		n := len(link.aliasPath)
		var next logosChainStore
		switch {
		case len(st.path) < n:
			if st.exact || !st.deref || !slices.Equal(st.path, link.aliasPath[:len(st.path)]) {
				continue
			}
			next = st
			next.path = slices.Clone(link.path)
		case n != 0 && (!slices.Equal(st.path[:n], link.aliasPath) || (len(st.path) == n && !st.deref)):
			continue
		default:
			next = st
			next.path = slices.Concat(link.path, st.path[n:])
		}
		seen[i] = true
		s.forwardStores(link.root, next, seen)
		delete(seen, i)
	}
}

func (s *logosChainScan) aliased(obj Object) bool {
	if s.find(obj) != obj {
		return true
	}
	for other := range s.parent {
		if other != obj && !s.synthetic[other] && s.find(other) == obj {
			return true
		}
	}
	return slices.ContainsFunc(s.links, func(link logosChainLink) bool {
		if s.find(link.root) != obj {
			return false
		}
		if !s.synthetic[link.root] {
			return true
		}
		return link.alias != obj && !s.synthetic[link.alias]
	})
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
	if s.synthetic[rb] && !s.synthetic[ra] {
		ra, rb = rb, ra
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

func logosChainSame(a, b *logosChainValue) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.fields) != len(b.fields) {
		return false
	}
	for i, f := range a.fields {
		g, ok := b.fields[i]
		if !ok || !logosChainSame(f, g) {
			return false
		}
	}
	return true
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
		assigned:      make(map[Object][]syntax.Expr),
		stored:        make(map[Object][]logosChainStore),
		ranged:        make(map[Object][]logosChainUse),
		defined:       make(map[Object]bool),
		escaped:       make(map[Object]bool),
		body:          body,
		literals:      make(map[*syntax.CompositeLit]Object),
		synthetic:     make(map[Object]bool),
		methodValues:  make(map[*syntax.SelectorExpr]syntax.Pos),
		loopSelectors: make(map[*syntax.SelectorExpr]bool),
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
	s.deferred = make(map[*syntax.CallExpr]bool)
	if active == nil {
		active = make(map[syntax.Node]bool)
	}
	s.active = active
	check.logosChainMarkLoopSelectors(body, s.loopSelectors)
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
		if stmt, ok := n.(*syntax.CallStmt); ok && stmt.Tok == syntax.Defer {
			if call, ok := syntax.Unparen(stmt.Call).(*syntax.CallExpr); ok {
				s.deferred[call] = true
			}
		}
		check.logosChainBind(s, n, nested)
		return true
	}
	syntax.Inspect(body, func(n syntax.Node) bool { return visit(n, false) })
	s.pruneLinks()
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

func (check *Checker) logosChainMarkLoopSelectors(body syntax.Node, out map[*syntax.SelectorExpr]bool) {
	syntax.Inspect(body, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.ForStmt, *syntax.ConstForStmt:
			syntax.Inspect(n, func(inner syntax.Node) bool {
				switch inner := inner.(type) {
				case *syntax.SelectorExpr:
					out[inner] = true
				case *syntax.OptSelectExpr:
					out[(*syntax.SelectorExpr)(inner)] = true
				}
				return true
			})
			return false
		}
		return true
	})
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
			if check.logosChainStoreElements(s, ix.X, logosChainStore{rhs: rhs, pos: lhs.Pos()}) {
				return
			}
		}
	}
	if ok && root != nil && (s.tracks(root) || len(path) != 0) {
		st := logosChainStore{path: path, rhs: rhs, pos: lhs.Pos()}
		if op, ok := syntax.Unparen(lhs).(*syntax.Operation); ok && op.Op == syntax.Mul && op.Y == nil {
			st.deref = true
			st.exact = true
		}
		s.stored[root] = append(s.stored[root], st)
		for i := range extra {
			extra[i].pos = lhs.Pos()
		}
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
	if sel := logosChainSelector(entry); sel != nil && !s.loopSelectors[sel] {
		if selection := check.Info.Selections[sel]; selection != nil && selection.Kind() == MethodVal {
			s.methodValues[sel] = entry.Pos()
		}
	}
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
	if call, ok := base.(*syntax.CallExpr); ok && check.logosChainAppendCall(call) {
		check.logosChainLinkAppendElements(s, dst, prefix, call)
	}
	if !logosChainSharesStorage(check.Info.TypeOf(expr)) {
		check.logosChainLinkFields(s, dst, prefix, expr)
		return
	}
	for _, src := range check.logosChainSources(s, expr) {
		root, path, ok := check.logosChainAliasTarget(s, src)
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

func (check *Checker) logosChainAppendCall(call *syntax.CallExpr) bool {
	name, ok := syntax.Unparen(call.Fun).(*syntax.Name)
	if !ok {
		return false
	}
	b, ok := check.Info.Uses[name].(*Builtin)
	return ok && b.Name() == "append"
}

func logosChainAppendElemType(t Type) Type {
	switch t := logosChainUnder(t).(type) {
	case *Slice:
		return t.Elem()
	case *Array:
		return t.Elem()
	}
	if _, ok := Unalias(t).(*TypeParam); ok {
		if core := CoreType(t); core != nil {
			switch u := core.Underlying().(type) {
			case *Slice:
				return u.Elem()
			case *Array:
				return u.Elem()
			}
		}
	}
	return nil
}

func (check *Checker) logosChainLinkAppendElements(s *logosChainScan, dst Object, prefix []int, call *syntax.CallExpr) {
	if len(call.ArgList) == 0 {
		return
	}
	aliasPath := append(slices.Clone(prefix), logosChainElem)
	link := func(src syntax.Expr, elements bool) {
		copied := check.Info.TypeOf(src)
		if copied == nil {
			return
		}
		if elements {
			copied = logosChainAppendElemType(copied)
			if copied == nil {
				return
			}
		}
		if logosReferenceFree(copied) {
			return
		}
		leaves := logosChainLeafPaths(copied, nil)
		for _, from := range check.logosChainSources(s, src) {
			root, path, ok := check.logosChainAliasTarget(s, from)
			if !ok {
				continue
			}
			if elements {
				path = slices.Concat(path, logosChainElemPath)
			}
			for _, leaf := range leaves {
				s.links = append(s.links, logosChainLink{
					alias:     dst,
					aliasPath: slices.Concat(aliasPath, leaf),
					root:      root,
					path:      slices.Concat(path, leaf),
				})
			}
		}
	}
	link(call.ArgList[0], true)
	if len(call.ArgList) == 2 && call.HasDots {
		link(call.ArgList[1], true)
		return
	}
	for _, arg := range call.ArgList[1:] {
		link(arg, false)
	}
}

func (check *Checker) logosChainLinkFields(s *logosChainScan, dst Object, prefix []int, expr syntax.Expr) {
	if t := check.Info.TypeOf(expr); t != nil {
		check.logosChainLinkShared(s, logosChainLink{alias: dst, aliasPath: prefix}, expr, t)
	}
}

func (check *Checker) logosChainLinkShared(s *logosChainScan, into logosChainLink, src syntax.Expr, t Type) {
	slots := logosChainLeafPaths(t, nil)
	for _, from := range check.logosChainSources(s, src) {
		root, base, ok := check.logosChainAliasTarget(s, from)
		if !ok {
			continue
		}
		for _, slot := range slots {
			s.links = append(s.links, logosChainLink{alias: into.alias, aliasPath: slices.Concat(into.aliasPath, slot), root: root, path: slices.Concat(base, into.path, slot)})
		}
	}
}

func (check *Checker) logosChainAliasTarget(s *logosChainScan, e syntax.Expr) (Object, []int, bool) {
	if root, path, _, ok := check.logosChainStoreTarget(e); ok {
		return root, path, true
	}
	var path []int
	for e != nil {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.CompositeLit:
			root := s.literals[x]
			if root == nil {
				root = NewVar(x.Pos(), check.pkg, "", check.Info.TypeOf(x))
				s.literals[x] = root
				s.synthetic[root] = true
				check.logosChainLinkLiteral(s, root, nil, x)
			}
			return root, path, true
		case *syntax.SelectorExpr:
			if sel := check.Info.Selections[x]; sel == nil || sel.Kind() != FieldVal {
				return nil, nil, false
			}
			path = slices.Concat(check.Info.Selections[x].Index(), path)
		case *syntax.IndexExpr:
			path = slices.Concat([]int{logosChainElem}, path)
		}
		e = check.logosChainStorageOf(syntax.Unparen(e))
	}
	return nil, nil, false
}

func (check *Checker) logosChainLinkSpread(s *logosChainScan, into logosChainLink, src syntax.Expr, t Type) {
	at := func(slot int) logosChainLink {
		return logosChainLink{alias: into.alias, aliasPath: append(slices.Clone(into.aliasPath), slot), path: []int{slot}}
	}
	var elem Type
	switch t := t.(type) {
	case *Slice:
		elem = t.Elem()
	case *Array:
		elem = t.Elem()
	case *Map:
		elem = t.Elem()
		check.logosChainLinkShared(s, at(logosChainKey), src, t.Key())
	default:
		return
	}
	check.logosChainLinkShared(s, at(logosChainElem), src, elem)
}

func logosChainShared(t Type) [][]int {
	if t == nil {
		return nil
	}
	switch logosChainUnder(t).(type) {
	case *Slice, *Map, *Pointer, *Chan:
		return [][]int{nil}
	case *Struct, *Array:
		return logosChainLeafPaths(t, nil)
	}
	return nil
}

func logosChainLeafPaths(t Type, prefix []int) [][]int {
	switch t := logosChainUnder(t).(type) {
	case *Struct:
		var paths [][]int
		for i := range t.NumFields() {
			fieldType := t.Field(i).Type()
			if !LogosReferenceFree(fieldType) {
				paths = append(paths, logosChainLeafPaths(fieldType, append(slices.Clone(prefix), i))...)
			}
		}
		return paths
	case *Array:
		if !LogosReferenceFree(t.Elem()) {
			return logosChainLeafPaths(t.Elem(), append(slices.Clone(prefix), logosChainElem))
		}
		return nil
	default:
		if !LogosReferenceFree(t) {
			return [][]int{slices.Clone(prefix)}
		}
		return nil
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
			check.logosChainLinkSpread(s, logosChainLink{alias: dst, aliasPath: prefix}, sp.X, t)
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
	if st != nil {
		for _, sp := range check.Info.LogosSpreads[lit] {
			for _, name := range sp.Fields {
				slot := logosChainFieldIndex(st, name)
				if index := check.logosChainSpreadIndex(sp.Src, name); index != nil {
					into := logosChainLink{alias: dst, aliasPath: append(slices.Clone(prefix), slot), path: index}
					check.logosChainLinkShared(s, into, sp.Src, st.Field(slot).Type())
				}
			}
		}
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
		if b, ok := check.Info.Uses[name].(*Builtin); ok {
			if b.Name() == "append" {
				return check.logosChainBindAppend(s, call)
			}
			check.logosChainBindCopy(s, call)
			return nil
		}
		if values := s.assigned[check.Info.Uses[name]]; len(values) == 1 && values[0] != nil {
			fun = syntax.Unparen(values[0])
		}
	}
	var effect *logosChainEffect
	recv, _, offset := check.logosChainCallRecv(fun, call)
	for i, arg := range call.ArgList {
		pi := i - offset
		passed := check.Info.TypeOf(arg)
		slots := logosChainShared(passed)
		if pi < 0 || len(slots) == 0 {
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
			if effect.record(s, logosChainLink{root: root, path: path}, pi, slots) && effect.shares(passed) {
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
	check          *Checker
	scan           *logosChainScan
	fn             *Func
	sig            *Signature
	body           *syntax.BlockStmt
	call           *syntax.CallExpr
	recv           syntax.Expr
	embed          []int
	offset         int
	localRecursion bool
}

func (check *Checker) logosChainCallRecv(fun syntax.Expr, call *syntax.CallExpr) (syntax.Expr, []int, int) {
	sel := logosChainSelector(fun)
	if sel == nil {
		return nil, nil, 0
	}
	selection := check.Info.Selections[sel]
	if selection == nil {
		return nil, nil, 0
	}
	switch selection.Kind() {
	case MethodVal:
		return sel.X, selection.Index()[:len(selection.Index())-1], 0
	case MethodExpr:
		if len(call.ArgList) != 0 {
			return call.ArgList[0], selection.Index()[:len(selection.Index())-1], 1
		}
	}
	return nil, nil, 0
}

func (check *Checker) logosChainEffectOf(s *logosChainScan, fun syntax.Expr, call *syntax.CallExpr) *logosChainEffect {
	e := &logosChainEffect{check: check, call: call}
	e.recv, e.embed, e.offset = check.logosChainCallRecv(fun, call)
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
		e.fn = fn
		e.sig, _ = fn.Type().(*Signature)
		body = check.logosChainMethodBody(fn)
	}
	if e.sig == nil || body == nil || s.active[body] {
		e.localRecursion = body != nil && s.active[body] && fn != nil && fn.Pkg() == check.pkg
		return e
	}
	params := e.sig.Params().Len()
	args := len(call.ArgList) - e.offset
	if args < 0 {
		args = 0
	}
	if params == args || (e.sig.Variadic() && args >= params-1) {
		e.body = body
		e.scan = check.logosChainScanBody(body, e.sig, s.active)
	}
	return e
}

func (e *logosChainEffect) record(s *logosChainScan, dst logosChainLink, i int, slots [][]int) bool {
	stores, aliases := e.parameter(i)
	e.replay(s, dst, logosChainThrough(stores, slots))
	return aliases
}

func (e *logosChainEffect) shares(passed Type) bool {
	return logosChainSharesStorage(passed) || !logosChainSharesStorage(e.check.Info.TypeOf(e.call))
}

func (e *logosChainEffect) replay(s *logosChainScan, dst logosChainLink, stores []logosChainStore) {
	for _, st := range stores {
		st.path = slices.Concat(dst.path, st.path)
		st.pos = e.call.Pos()
		if s.deferred[e.call] {
			st.deferCall = e.call
		}
		s.stored[dst.root] = append(s.stored[dst.root], st)
	}
}

func logosChainThrough(stores []logosChainStore, slots [][]int) []logosChainStore {
	var out []logosChainStore
	for _, st := range stores {
		for _, slot := range slots {
			n := min(len(st.path), len(slot))
			if slices.Equal(st.path[:n], slot[:n]) && (st.deref || len(st.path) > len(slot)) {
				next := st
				if len(next.path) < len(slot) {
					next.path = slot
				}
				out = append(out, next)
			}
		}
	}
	return out
}

func logosChainUnknown() []logosChainStore {
	return []logosChainStore{{deref: true}}
}

func logosChainVariadicStores(stores []logosChainStore) []logosChainStore {
	through := stores[:0]
	for _, st := range stores {
		if len(st.path) == 0 {
			return logosChainUnknown()
		}
		if st.path[0] == logosChainElem && (len(st.path) > 1 || st.deref) {
			st.path = st.path[1:]
			through = append(through, st)
		}
	}
	return through
}

func (e *logosChainEffect) writes(obj *Var) ([]logosChainStore, bool) {
	root := e.scan.find(obj)
	if e.scan.escaped[root] {
		return logosChainUnknown(), false
	}
	stores := e.scan.stores(obj)
	if at := e.check.logosChainRebound(e.scan, obj, e.body); at.IsKnown() {
		stores = slices.DeleteFunc(stores, func(st logosChainStore) bool { return st.pos.Cmp(at) > 0 })
	}
	stores = e.rewriteStores(stores)
	for _, result := range e.scan.returns {
		for _, src := range e.check.logosChainSources(e.scan, result) {
			from, _, _, ok := e.check.logosChainStoreTarget(src)
			if ok && e.scan.find(from) == root {
				return stores, true
			}
		}
	}
	return stores, slices.ContainsFunc(logosChainNamedResults(e.sig), func(result *Var) bool {
		return e.scan.find(result) == root
	})
}

func (e *logosChainEffect) parameter(i int) ([]logosChainStore, bool) {
	if e.scan == nil {
		return logosChainUnknown(), false
	}
	last := e.sig.Params().Len() - 1
	stores, aliases := e.writes(e.sig.Params().At(min(i, last)))
	if e.sig.Variadic() && !e.call.HasDots && i >= last {
		stores = logosChainVariadicStores(stores)
	}
	return stores, aliases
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
			path = slices.Concat(e.embed, path)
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
		if len(e.scan.assigned[obj]) != 0 || len(e.scan.ranged[obj]) != 0 {
			stores[j].rhs, stores[j].rhsPath, stores[j].fromElem = nil, nil, false
			continue
		}
		stores[j].rhs = base
		stores[j].rhsPath = slices.Concat(path, stores[j].rhsPath)
	}
	return stores
}

func logosImportedReceiverPreserved(fn *Func) bool {
	if fn == nil {
		return false
	}
	if fn.LogosReceiverPreserved || fn.LogosFieldAccessor {
		return true
	}
	if origin := fn.Origin(); origin != nil && origin != fn && (origin.LogosReceiverPreserved || origin.LogosFieldAccessor) {
		return true
	}
	return false
}

func (check *Checker) logosChainReceiverReadonly(fn *Func) bool {
	return check.logosReceiverReadonly(fn) || logosImportedReceiverPreserved(fn)
}

func (e *logosChainEffect) recordReceiver(s *logosChainScan, dst logosChainLink) bool {
	if e.sig == nil || e.sig.Recv() == nil {
		return false
	}
	recv := e.sig.Recv()
	slots := logosChainShared(recv.Type())
	if len(slots) == 0 {
		return false
	}
	dst.path = slices.Concat(dst.path, e.embed)
	if e.scan == nil {
		if e.fn == nil || e.check.logosChainReceiverReadonly(e.fn) || e.localRecursion {
			return false
		}
		var writes [][]int
		if logosReceiverFieldWrite(e.fn) {
			if encoded, ok := logosReceiverWriteFields(e.fn); ok {
				if paths, valid := logosChainWriteFieldPaths(encoded); valid {
					writes = paths
				}
			}
		}
		e.replay(s, dst, logosChainImportedReceiverStores(recv.Type(), writes))
		return false
	}
	stores, aliases := e.writes(recv)
	e.replay(s, dst, logosChainThrough(stores, slots))
	return aliases && e.shares(recv.Type())
}

func logosChainImportedReceiverStores(t Type, writes [][]int) []logosChainStore {
	slots := logosChainShared(logosChainDeref(t))
	stores := make([]logosChainStore, 0, len(slots))
	for _, slot := range slots {
		if writes != nil && !slices.ContainsFunc(writes, func(write []int) bool { return logosChainPathsOverlap(write, slot) }) {
			continue
		}
		stores = append(stores, logosChainStore{path: slices.Clone(slot)})
	}
	return stores
}

func logosChainWriteFieldPaths(encoded string) ([][]int, bool) {
	paths := make([][]int, 0)
	if encoded == "" {
		return paths, true
	}
	for _, text := range strings.Split(encoded, ";") {
		if text == "" {
			return nil, false
		}
		parts := strings.Split(text, ".")
		path := make([]int, len(parts))
		for i, part := range parts {
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || strconv.Itoa(index) != part {
				return nil, false
			}
			path[i] = index
		}
		paths = append(paths, path)
	}
	return paths, true
}

func logosChainPathsOverlap(a, b []int) bool {
	n := min(len(a), len(b))
	return slices.Equal(a[:n], b[:n])
}

func (check *Checker) logosChainRebound(s *logosChainScan, obj *Var, body *syntax.BlockStmt) syntax.Pos {
	if len(s.assigned[obj]) == 0 || len(s.ranged[obj]) != 0 || s.aliased(obj) || logosChainLabeled(body) ||
		slices.ContainsFunc(s.assigned[obj], func(e syntax.Expr) bool { return !check.logosChainNewStorage(e) }) {
		return syntax.Pos{}
	}
	for _, stmt := range body.List {
		if as, ok := stmt.(*syntax.AssignStmt); ok && as.Op == 0 {
			if name, ok := syntax.Unparen(as.Lhs).(*syntax.Name); ok && check.Info.Uses[name] == obj {
				return as.Pos()
			}
		}
	}
	return syntax.Pos{}
}

func (check *Checker) logosChainNewStorage(e syntax.Expr) bool {
	if e == nil || check.logosChainRunsCode(e) {
		return false
	}
	fresh := true
	syntax.Inspect(e, func(n syntax.Node) bool {
		x, ok := n.(syntax.Expr)
		if !ok {
			return fresh
		}
		if at := check.logosChainAddressed(x); at != nil {
			root := check.logosWritePath(at).root
			_, freshAddress := x.(*syntax.Operation)
			freshAddress = freshAddress && check.Info != nil && check.Info.LogosAddrFresh[x]
			if root != nil && !freshAddress {
				if v, ok := root.(*Var); !ok || v.Kind() != LocalVar && v.Kind() != ResultVar {
					fresh = false
				}
			}
		}
		if LogosReferenceFree(check.Info.TypeOf(x)) {
			return false
		}
		if name, ok := x.(*syntax.Name); ok {
			if obj, ok := check.Info.Uses[name].(*Var); ok && !obj.IsField() {
				fresh = false
			}
		}
		return fresh
	})
	return fresh
}

func (check *Checker) logosChainAddressed(e syntax.Expr) syntax.Expr {
	switch x := e.(type) {
	case *syntax.Operation:
		if x.Y == nil && x.Op == syntax.And {
			return x.X
		}
	case *syntax.SliceExpr:
		if _, ok := check.logosUnderlying(x.X).(*Array); ok {
			return x.X
		}
	case *syntax.SelectorExpr:
		if sel := check.Info.Selections[x]; sel != nil && sel.Kind() == MethodVal && sel.Obj().(*Func).hasPtrRecv() {
			return x.X
		}
	}
	return nil
}

func (check *Checker) logosChainRunsCode(e syntax.Expr) bool {
	runs := false
	syntax.Inspect(e, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			name, _ := syntax.Unparen(call.Fun).(*syntax.Name)
			b, ok := check.Info.Uses[name].(*Builtin)
			runs = runs || !ok || b.Name() != "new" && b.Name() != "make"
		}
		return !runs
	})
	return runs
}

func logosChainLabeled(body syntax.Node) bool {
	labeled := false
	syntax.Inspect(body, func(n syntax.Node) bool {
		_, ok := n.(*syntax.LabeledStmt)
		labeled = labeled || ok
		return !labeled
	})
	return labeled
}

func (check *Checker) logosChainOrderedCalls(body syntax.Node) (map[*syntax.CallExpr]bool, map[syntax.Pos]map[syntax.Pos]bool) {
	if logosChainLabeled(body) {
		return nil, nil
	}
	ordered := make(map[*syntax.CallExpr]bool)
	commBefore := make(map[syntax.Pos]map[syntax.Pos]bool)
	callsIn := func(n syntax.Node) []*syntax.CallExpr {
		var calls []*syntax.CallExpr
		syntax.Inspect(n, func(inner syntax.Node) bool {
			if call, ok := inner.(*syntax.CallExpr); ok {
				calls = append(calls, call)
			}
			return true
		})
		return calls
	}
	var visit func(syntax.Node) bool
	visit = func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ForStmt, *syntax.ConstForStmt, *syntax.FuncLit, *syntax.LambdaExpr, *syntax.CallStmt, *syntax.ErrdeferStmt, *syntax.ScopeDeferStmt:
			return false
		case *syntax.SelectStmt:
			var comm, bodies []*syntax.CallExpr
			for _, clause := range n.Body {
				if clause.Comm != nil {
					comm = append(comm, callsIn(clause.Comm)...)
				}
				for _, stmt := range clause.Body {
					bodies = append(bodies, callsIn(stmt)...)
				}
			}
			for _, before := range comm {
				for _, after := range bodies {
					if commBefore[before.Pos()] == nil {
						commBefore[before.Pos()] = make(map[syntax.Pos]bool)
					}
					commBefore[before.Pos()][after.Pos()] = true
				}
			}
		case *syntax.CommClause:
			if n.Comm != nil {
				syntax.Inspect(n.Comm, visit)
			}
			for _, stmt := range n.Body {
				syntax.Inspect(stmt, visit)
			}
			return false
		case *syntax.CallExpr:
			ordered[n] = !slices.ContainsFunc(n.ArgList, check.logosChainRunsCode)
		}
		return true
	}
	syntax.Inspect(body, visit)
	return ordered, commBefore
}

func (check *Checker) logosChainBindAppend(s *logosChainScan, call *syntax.CallExpr) []syntax.Expr {
	if len(call.ArgList) == 0 {
		return nil
	}
	dst := call.ArgList[0]
	allocates := check.logosChainAppendAllocates(dst)
	var out []syntax.Expr
	if !allocates {
		out = []syntax.Expr{dst}
	}
	s.calls[call] = out
	if slice, ok := check.logosUnderlying(dst).(*Slice); ok && logosReferenceFree(slice.Elem()) {
		return out
	}
	if allocates {
		return out
	}
	if len(call.ArgList) == 2 && call.HasDots {
		if !check.logosChainStoreElements(s, dst, logosChainStore{rhs: call.ArgList[1], fromElem: true, pos: call.Pos()}) {
			check.logosChainPublish(s.escaped, call.ArgList[1])
		}
		return out
	}
	tracked := len(call.ArgList) == 1
	for _, rhs := range call.ArgList[1:] {
		ok := check.logosChainStoreElements(s, dst, logosChainStore{rhs: rhs, pos: call.Pos()})
		tracked = ok || tracked
	}
	if !tracked {
		for _, rhs := range call.ArgList[1:] {
			check.logosChainPublish(s.escaped, rhs)
		}
	}
	return out
}

func (check *Checker) logosChainAppendAllocates(dst syntax.Expr) bool {
	x, ok := syntax.Unparen(dst).(*syntax.SliceExpr)
	if !ok || !x.Full || x.Index[1] == nil || x.Index[2] == nil {
		return false
	}
	if check.Info != nil {
		high := check.Info.Types[x.Index[1]].Value
		max := check.Info.Types[x.Index[2]].Value
		if high != nil && max != nil {
			return constant.Compare(high, token.EQL, max)
		}
	}
	return check.logosChainSameIndex(x.Index[1], x.Index[2])
}

func (check *Checker) logosChainSameIndex(a, b syntax.Expr) bool {
	a = syntax.Unparen(a)
	b = syntax.Unparen(b)
	if alit, ok := a.(*syntax.BasicLit); ok {
		blit, ok := b.(*syntax.BasicLit)
		return ok && alit.Kind == blit.Kind && alit.Value == blit.Value
	}
	aname, aok := a.(*syntax.Name)
	bname, bok := b.(*syntax.Name)
	if !aok || !bok {
		return false
	}
	if check.Info == nil {
		return aname.Value == bname.Value
	}
	return check.Info.Uses[aname] != nil && check.Info.Uses[aname] == check.Info.Uses[bname]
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
	if !check.logosChainStoreElements(s, dst, logosChainStore{rhs: src, fromElem: true, pos: call.Pos()}) {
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
	busy         map[Object]bool
	recv         logosWritePath
	param        Object
	produced     *logosChainValue
	bound        map[Object]*logosChainValue
	outer        func(Object) *logosChainValue
	activeFn     map[*Func]bool
	activeNode   map[syntax.Node]bool
	namedResults []*Var
	cutoff       syntax.Pos
	exitCall     *syntax.CallExpr
}

func (check *Checker) logosChainFlow(scan *logosChainScan) *logosChainFlow {
	return &logosChainFlow{
		check:      check,
		scan:       scan,
		memo:       make(map[Object]*logosChainValue),
		busy:       make(map[Object]bool),
		bound:      make(map[Object]*logosChainValue),
		activeFn:   make(map[*Func]bool),
		activeNode: make(map[syntax.Node]bool),
	}
}

func (f *logosChainFlow) before(pos syntax.Pos) bool {
	if f.scan != nil && f.scan.commBefore[pos][f.cutoff] {
		return true
	}
	return !f.cutoff.IsKnown() || !pos.IsKnown() || pos.Cmp(f.cutoff) < 0
}

func (f *logosChainFlow) summarize(obj Object, v *logosChainValue) *logosChainValue {
	defer delete(f.busy, obj)
	for range logosChainPasses {
		f.memo[obj] = v
		f.busy[obj] = false
		next := f.written(obj, v)
		stable := !f.busy[obj] || logosChainSame(v, next)
		v = next
		if stable {
			f.memo[obj] = v
			return v
		}
		maps.DeleteFunc(f.memo, func(other Object, _ *logosChainValue) bool {
			_, busy := f.busy[other]
			return !busy
		})
	}
	f.memo[obj] = nil
	return nil
}

func (f *logosChainFlow) written(obj Object, v *logosChainValue) *logosChainValue {
	add := func(pos syntax.Pos, write func() *logosChainValue) {
		if v != nil && f.before(pos) {
			v = logosChainMerge(v, write())
			f.memo[obj] = v
		}
	}
	for _, e := range f.scan.assigned[obj] {
		var pos syntax.Pos
		if e != nil {
			pos = e.Pos()
		}
		add(pos, func() *logosChainValue { return f.value(e) })
	}
	for _, use := range f.scan.ranged[obj] {
		add(use.expr.Pos(), func() *logosChainValue { return f.value(use.expr).project([]int{use.slot}) })
	}
	for _, st := range f.scan.stores(obj) {
		if !f.includesStore(st) {
			continue
		}
		add(st.pos, func() *logosChainValue { return logosChainAt(st.path, f.stored(st)) })
	}
	return v
}

func (f *logosChainFlow) includesStore(st logosChainStore) bool {
	if st.deferCall == nil {
		return true
	}
	if f.exitCall == nil || st.deferCall == f.exitCall {
		return false
	}
	return st.pos.Cmp(f.exitCall.Pos()) > 0
}

func (f *logosChainFlow) stored(st logosChainStore) *logosChainValue {
	if st.rhs == nil {
		return nil
	}
	v := f.value(st.rhs).project(st.rhsPath)
	if st.fromElem {
		return v.project(logosChainElemPath)
	}
	return v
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
		if _, busy := f.busy[obj]; busy {
			f.busy[obj] = true
		}
		return v
	}
	if obj == f.param && f.param != nil {
		if f.scan == nil {
			return f.produced
		}
		return f.summarize(obj, f.produced)
	}
	if f.scan != nil && f.scan.escaped[f.scan.find(obj)] {
		return nil
	}
	_, bound := f.bound[obj]
	if !bound && f.scan != nil && !f.scan.defined[obj] && len(f.scan.assigned[obj]) == 0 && len(f.scan.stored[obj]) != 0 {
		return nil
	}
	if bound {
		return f.summarize(obj, f.bound[obj])
	}
	if f.scan == nil || !f.scan.tracks(obj) {
		return f.captured(obj)
	}
	result, _ := obj.(*Var)
	if f.scan.defined[obj] || slices.Contains(f.namedResults, result) {
		return f.summarize(obj, logosChainFresh)
	}
	base := f.captured(obj)
	if base == nil && result != nil && f.cutoff.IsKnown() {
		if body, ok := f.scan.body.(*syntax.BlockStmt); ok {
			if at := f.check.logosChainRebound(f.scan, result, body); at.IsKnown() && at.Cmp(f.cutoff) < 0 {
				base = logosChainFresh
			}
		}
	}
	return f.summarize(obj, base)
}

func (f *logosChainFlow) captured(obj Object) *logosChainValue {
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
		busy:         make(map[Object]bool),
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
	index := selection.Index()
	embed := index[:len(index)-1]
	recvValue := f.value(recv).project(embed)
	return f.declared(fn, recvValue, args)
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

func (check *Checker) logosChainSpreadIndex(srcExpr syntax.Expr, name string) []int {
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
	return slices.Clone(index)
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
	mutate := &logosChainMutateDeferred{check: check, src: roots.src, param: p, body: lam.Body}
	if check.decl != nil && check.decl.fdecl != nil {
		mutate.encl = check.decl.fdecl.Body
	}
	check.needsCleanup(mutate)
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
	ordered, commBefore := check.logosChainOrderedCalls(body)
	roots.scan.commBefore = commBefore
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
			at := roots
			if roots.scan.deferred[n] {
				at.exitCall = n
			} else if ordered[n] {
				at.cutoff = n.Pos()
			}
			check.logosChainMutatingCall(n, at)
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
	if at := roots.scan.methodValues[f]; at.IsKnown() {
		roots.cutoff = at
	}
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
	if logosChainApart(logosChainPointee(selection.Recv(), path[:len(path)-1]), roots) {
		return
	}
	local := check.logosChainOwnReceiver(recv, selection, roots)
	if local && LogosReferenceFree(selection.Recv()) {
		return
	}
	if check.logosSamePackagePointerMethod(method) {
		if v == nil && local && check.logosChainSealed(recv, roots.encl) {
			v = logosChainFresh
		}
		if v != nil || local {
			check.needsCleanup(&logosChainOwnDeferred{check: check, fn: method, pos: call.Pos(), summary: v, slots: true})
		} else {
			check.logosDeferChainReadonlyCheck(method, call.Pos(), method.Name())
		}
	} else if !check.logosChainReceiverReadonly(method) {
		if v == nil || !logosReceiverFieldWrite(method) {
			check.errorf(call, IncompatibleAssign, "%s cannot call mutating method %s on chain receiver or parameter", logosChainMutation, method.Name())
		}
	}
}

func (check *Checker) logosChainReceiverValue(recv syntax.Expr, roots logosChainProtection, fields []int) *logosChainValue {
	flow := check.logosChainFlow(roots.scan)
	flow.recv = roots.receiver
	flow.param = roots.param.root
	flow.produced = roots.produced
	flow.cutoff = roots.cutoff
	flow.exitCall = roots.exitCall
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

func (check *Checker) logosChainSealed(recv syntax.Expr, encl *syntax.BlockStmt) bool {
	name, ok := syntax.Unparen(recv).(*syntax.Name)
	if !ok || encl == nil {
		return false
	}
	obj := check.Info.Uses[name]
	scan := check.logosChainBindings(encl)
	if !scan.defined[obj] || scan.aliased(obj) ||
		slices.ContainsFunc(scan.assigned[obj], func(e syntax.Expr) bool { return e != nil && !check.logosChainNewStorage(e) }) ||
		slices.ContainsFunc(scan.stores(obj), func(st logosChainStore) bool { return !check.logosChainNewStorage(st.rhs) }) {
		return false
	}
	sealed := true
	syntax.Inspect(encl, func(n syntax.Node) bool {
		sealed = sealed && !check.logosChainExposes(n, obj)
		return sealed
	})
	return sealed
}

func (check *Checker) logosChainExposes(n syntax.Node, obj Object) bool {
	switch n := n.(type) {
	case *syntax.RangeClause:
		return slices.ContainsFunc(syntax.UnpackListExpr(n.Lhs), func(lhs syntax.Expr) bool {
			if name, ok := syntax.Unparen(lhs).(*syntax.Name); ok {
				return check.Info.ObjectOf(name) == obj
			}
			return check.logosChainNameRoot(lhs) == obj
		})
	case *syntax.Operation:
		return n.Op == syntax.And && n.Y == nil && check.logosChainNameRoot(n.X) == obj
	}
	return false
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

func logosChainApart(target Type, roots logosChainProtection) bool {
	param := roots.param.root.Type()
	if !LogosReferenceFree(target) || logosChainHolds(param, target) {
		return false
	}
	seen := make(map[Type]bool)
	return logosChainOutside(target, roots.source, seen) && logosChainOutside(target, param, seen)
}

func logosChainPointee(t Type, path []int) Type {
	for _, i := range path {
		t = logosChainUnder(logosChainDeref(t)).(*Struct).Field(i).Type()
	}
	return logosChainDeref(t)
}

func logosChainDeref(t Type) Type {
	if p, ok := logosChainUnder(t).(*Pointer); ok {
		return p.Elem()
	}
	return t
}

func logosChainOutside(target, from Type, seen map[Type]bool) bool {
	if seen[from] {
		return true
	}
	seen[from] = true
	switch u := logosChainUnder(from).(type) {
	case *Basic:
		return u.Kind() != UnsafePointer
	case *Pointer:
		return !logosChainHolds(target, u.Elem()) && !logosChainHolds(u.Elem(), target) && logosChainOutside(target, u.Elem(), seen)
	case *Slice:
		return logosChainOutsideElems(target, u.Elem(), seen)
	case *Array:
		return logosChainOutsideElems(target, u.Elem(), seen)
	case *Map:
		return logosChainOutside(target, u.Key(), seen) && logosChainOutside(target, u.Elem(), seen)
	case *Chan:
		return logosChainOutside(target, u.Elem(), seen)
	case *Struct:
		for i := range u.NumFields() {
			if !logosChainOutside(target, u.Field(i).Type(), seen) {
				return false
			}
		}
		return true
	}
	return false
}

func logosChainOutsideElems(target, elem Type, seen map[Type]bool) bool {
	return !logosChainHolds(elem, target) && !logosChainHoldsArray(target, elem) && logosChainOutside(target, elem, seen)
}

func logosChainHolds(outer, part Type) bool {
	u := logosChainUnder(outer)
	if IdenticalIgnoreTags(u, logosChainUnder(part)) {
		return true
	}
	switch u := u.(type) {
	case *Array:
		return logosChainHolds(u.Elem(), part)
	case *Struct:
		for i := range u.NumFields() {
			if logosChainHolds(u.Field(i).Type(), part) {
				return true
			}
		}
	}
	return false
}

func logosChainHoldsArray(t, elem Type) bool {
	switch u := logosChainUnder(t).(type) {
	case *Array:
		return IdenticalIgnoreTags(logosChainUnder(u.Elem()), logosChainUnder(elem)) || logosChainHoldsArray(u.Elem(), elem)
	case *Struct:
		for i := range u.NumFields() {
			if logosChainHoldsArray(u.Field(i).Type(), elem) {
				return true
			}
		}
	}
	return false
}

type logosChainOwnState struct {
	summary *logosChainValue
	slots   bool
	depth   int
}

func (check *Checker) logosChainOwnStorage(fn *Func, summary *logosChainValue, slots bool, seen map[*Func]logosChainOwnState) bool {
	fn = fn.Origin()
	prev, recursive := seen[fn]
	if recursive {
		summary = logosChainMerge(prev.summary, summary)
		slots = slots && prev.slots
		if slots == prev.slots && logosChainSame(summary, prev.summary) {
			return true
		}
		if prev.depth == logosChainPasses {
			return false
		}
	}
	seen[fn] = logosChainOwnState{summary, slots, prev.depth + 1}
	defer func() {
		if recursive {
			seen[fn] = prev
		} else {
			delete(seen, fn)
		}
	}()
	if check.logosChainReceiverReadonly(fn) {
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
	v.flow.namedResults = logosChainNamedResults(sig)
	if slots {
		v.replaced(body)
	}
	v.propagateBorrows(scan.stores(recv))
	return v.allowed(body)
}

func (v *logosChainRecvView) allowed(body *syntax.BlockStmt) bool {
	ok := true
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
			ok = ok && v.call(n)
		}
		for _, lhs := range targets {
			ok = ok && v.write(lhs)
		}
		return ok
	})
	return ok
}

func (v *logosChainRecvView) replaced(body *syntax.BlockStmt) {
	for _, stmt := range body.List {
		if v.scalarDecl(stmt) {
			continue
		}
		as, ok := stmt.(*syntax.AssignStmt)
		if !ok || as.Op != 0 || !v.check.logosChainNewStorage(as.Rhs) {
			return
		}
		sel, ok := syntax.Unparen(as.Lhs).(*syntax.SelectorExpr)
		if !ok {
			return
		}
		obj, path, _, ok := v.check.logosChainStoreTarget(sel)
		if !ok || obj != v.recv {
			return
		}
		v.summary = logosChainSet(v.summary, path, logosChainFresh)
	}
}

func (v *logosChainRecvView) scalarDecl(stmt syntax.Stmt) bool {
	names, values := logosChainDeclParts(stmt)
	retains := func(e syntax.Expr) bool {
		name, ok := e.(*syntax.Name)
		if !ok {
			return true
		}
		obj := v.check.Info.ObjectOf(name)
		return obj != nil && !logosReferenceFree(obj.Type())
	}
	return len(names) != 0 && !slices.ContainsFunc(names, retains) && !slices.ContainsFunc(values, v.check.logosChainRunsCode)
}

func logosChainDeclParts(stmt syntax.Stmt) (names, values []syntax.Expr) {
	switch s := stmt.(type) {
	case *syntax.AssignStmt:
		if s.Op == syntax.Def {
			return syntax.UnpackListExpr(s.Lhs), syntax.UnpackListExpr(s.Rhs)
		}
	case *syntax.DeclStmt:
		for _, decl := range s.DeclList {
			d, ok := decl.(*syntax.VarDecl)
			if !ok {
				return nil, nil
			}
			for _, name := range d.NameList {
				names = append(names, name)
			}
			values = append(values, syntax.UnpackListExpr(d.Values)...)
		}
	}
	return names, values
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
			if v.summary.project(st.path) == nil {
				continue
			}
			if st.rhs == nil || v.borrowsStore(st) || !v.flow.value(st.rhs).project(st.rhsPath).owned() {
				v.summary = logosChainMerge(v.summary, logosChainAt(st.path, nil))
				changed = true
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
		return v.borrowsResult(x)
	case *syntax.TryExpr:
		return v.borrows(x.X)
	case *syntax.FuncLit, *syntax.LambdaExpr:
		sig, _ := check.Info.TypeOf(x).(*Signature)
		if sig == nil || logosReferenceFreeResults(sig.Results()) {
			return false
		}
	}
	obj, path, _, ok := check.logosChainStoreTarget(e)
	if ok {
		if obj == v.recv {
			return !v.summary.project(path).owned()
		}
		return v.tainted[obj]
	}
	return check.logosChainMentions(e, v.recv, v.tainted) && !v.flow.value(e).owned()
}

func (v *logosChainRecvView) borrowsResult(call *syntax.CallExpr) bool {
	if v.check.logosChainConversion(call) && len(call.ArgList) == 1 {
		return v.borrows(call.ArgList[0])
	}
	sel := logosChainSelector(call.Fun)
	return sel != nil && v.check.Info.Selections[sel] != nil && v.borrows(sel.X) && !v.flow.value(call).owned()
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
	if sel, ok := syntax.Unparen(lhs).(*syntax.SelectorExpr); ok {
		if selection := v.check.Info.Selections[sel]; selection != nil && selection.Kind() == FieldVal {
			if n := logosChainLastDeref(selection.Recv(), selection.Index()); n != 0 {
				return v.flow.value(base).project(selection.Index()[:n]) != nil
			}
		}
	}
	return v.storageOwned(base)
}

func logosChainLastDeref(t Type, index []int) int {
	last := 0
	for k, i := range index[:len(index)-1] {
		u := logosChainUnder(t)
		if p, ok := u.(*Pointer); ok {
			u = logosChainUnder(p.Elem())
		}
		st, ok := u.(*Struct)
		if !ok {
			break
		}
		t = st.Field(i).Type()
		if _, ok := logosChainUnder(t).(*Pointer); ok {
			last = k + 1
		}
	}
	return last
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
	seen     map[*Func]logosChainOwnState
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
	if !d.check.logosChainOwnStorage(d.fn, d.summary, d.slots, make(map[*Func]logosChainOwnState)) {
		d.check.errorf(d.pos, IncompatibleAssign, "%s cannot call mutating method %s on chain receiver or parameter", logosChainMutation, d.fn.Name())
	}
}

type logosChainMutateDeferred struct {
	check *Checker
	src   syntax.Expr
	param Object
	body  syntax.Node
	encl  *syntax.BlockStmt
}

func (d *logosChainMutateDeferred) cleanup() {
	if d == nil || d.check == nil || d.body == nil {
		return
	}
	roots := d.check.logosChainRoots(d.src)
	roots.param = logosWritePath{root: d.param}
	roots.encl = d.encl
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
