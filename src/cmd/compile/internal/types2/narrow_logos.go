// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"go/constant"
	"go/version"
	. "internal/types/errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const logosResultBeforeErr = "[correctness::result_before_error_check]"

func (check *Checker) logosEnterFunc(body *syntax.BlockStmt) {
	check.logosEnterFuncBody(body)
	if !check.conf.Logos {
		return
	}
	check.logosLitSave = append(check.logosLitSave, nil)
}

func (check *Checker) logosEnterLit(body *syntax.BlockStmt) {
	check.logosEnterFuncBody(body)
	if !check.conf.Logos {
		return
	}
	check.logosStripTainted()
}

func (check *Checker) logosEnterFuncBody(body *syntax.BlockStmt) {
	if !check.conf.Logos {
		return
	}
	outermost := len(check.logosDisqual) == 0
	dq := &logosDisqualWalk{
		stage:     make(map[*syntax.LambdaExpr]bool),
		addr:      make(map[string]bool),
		inLoop:    make(map[string]bool),
		inClos:    make(map[string]bool),
		refInClos: make(map[string]bool),
		assignOut: make(map[string]bool),
		declared:  make(map[string]bool),
		refTop:    make(map[string]bool),
		deferred:  make(map[*syntax.AssignStmt]*logosDeferredDecl),
	}
	if sig := check.sig; sig != nil {
		for _, vars := range []*Tuple{sig.params, sig.results} {
			for i := range vars.Len() {
				dq.params = append(dq.params, vars.At(i).name)
			}
		}
		if sig.recv != nil {
			dq.params = append(dq.params, sig.recv.name)
		}
	}
	if body != nil {
		syntax.Walk(body, dq)
	}
	set := make(map[string]bool, len(dq.addr)+len(dq.inLoop)+len(dq.inClos)+len(dq.declared))
	for name := range dq.addr {
		set[name] = true
	}
	for name := range dq.inLoop {
		set[name] = true
	}
	for name := range dq.inClos {
		set[name] = true
	}
	if dq.hasGoto {
		for _, name := range dq.params {
			set[name] = true
		}
		for name := range dq.declared {
			set[name] = true
		}
		// A jump can land past a nil guard on a captured variable too:
		// every name this frame references without declaring it (a
		// captured local — package objects are never narrowable) loses
		// its proof as well.
		for name := range dq.refTop {
			if !dq.declared[name] {
				set[name] = true
			}
		}
	}
	check.logosDisqual = append(check.logosDisqual, set)
	if body != nil {
		if check.Info.LogosDisqual == nil {
			check.Info.LogosDisqual = make(map[*syntax.BlockStmt][]map[string]bool)
		}
		check.Info.LogosDisqual[body] = slices.Clone(check.logosDisqual)
	}
	if outermost {
		check.logosEFBody = body
		check.logosEFResults = check.logosEFResults[:0]
		if sig := check.sig; sig != nil && sig.results != nil {
			for i := range sig.results.Len() {
				if v := sig.results.At(i); v != nil {
					check.logosEFResults = append(check.logosEFResults, v)
				}
			}
		}
		tainted := make(map[string]bool)
		for name := range dq.refInClos {
			if dq.assignOut[name] {
				tainted[name] = true
			}
		}
		check.logosTainted = tainted
	}
}

// logosLocalVar resolves name to the variable it denotes when that variable
// is declared in the checked package, and reports nil otherwise: a blank
// name, a non-variable object, or an object from another package. Narrowing
// tracks only same-package variables, so imported names never resolve here.
func (check *Checker) logosLocalVar(name string) *Var {
	if name == "_" {
		return nil
	}
	v, _ := check.lookup(name).(*Var)
	if v == nil || v.pkg != check.pkg {
		return nil
	}
	return v
}

func (check *Checker) logosStripTainted() {
	var saved map[*Var]int
	for name := range check.logosTainted {
		v := check.logosLocalVar(name)
		if v == nil {
			continue
		}
		if check.logosNarrow[v] > 0 {
			if saved == nil {
				saved = make(map[*Var]int)
			}
			saved[v] = check.logosNarrow[v]
			delete(check.logosNarrow, v)
		}
	}
	check.logosLitSave = append(check.logosLitSave, saved)
}

func (check *Checker) logosRestoreTainted() {
	n := len(check.logosLitSave)
	if n == 0 {
		return
	}
	saved := check.logosLitSave[n-1]
	check.logosLitSave = check.logosLitSave[:n-1]
	for v, c := range saved {
		check.logosNarrow[v] = c
	}
}

func (check *Checker) logosExitFunc() {
	if !check.conf.Logos {
		return
	}
	check.logosRestoreTainted()
	if n := len(check.logosDisqual); n > 0 {
		if n == 1 {
			check.logosErrorFirst(check.logosEFBody)
		}
		check.logosDisqual = check.logosDisqual[:n-1]
	}
}

type logosDisqualWalk struct {
	stack     []syntax.Node
	scopes    []map[string]bool
	params    []string
	stage     map[*syntax.LambdaExpr]bool
	loop      int
	clos      int
	lam       int
	inner     int
	addr      map[string]bool
	inLoop    map[string]bool
	inClos    map[string]bool
	refInClos map[string]bool
	assignOut map[string]bool
	declared  map[string]bool
	refTop    map[string]bool
	hasGoto   bool
	// frameScopes stacks the scopes index where each enclosing closure's
	// first scope lands: names declared at or below it belong to the
	// innermost closure itself, not to a captured frame.
	frameScopes []int
	// deferred holds the new bindings of each := statement until its
	// right-hand side has been walked: a short declaration's scope
	// begins when the statement ends, so a write to a same-named outer
	// variable inside the initializer still counts as captured.
	deferred map[*syntax.AssignStmt]*logosDeferredDecl
}

type logosDeferredDecl struct {
	scope map[string]bool
	names []string
}

func (w *logosDisqualWalk) Visit(node syntax.Node) syntax.Visitor {
	if node == nil {
		w.leave()
		return w
	}
	w.declare(node)
	switch t := node.(type) {
	case *syntax.FuncLit, *syntax.GroupChild:
		w.clos++
		w.inner++
		w.frameScopes = append(w.frameScopes, len(w.scopes))
	case *syntax.CallExpr:
		w.markStage(t)
	case *syntax.LambdaExpr:
		if w.stage[t] {
			w.lam++
			w.frameScopes = append(w.frameScopes, len(w.scopes))
		}
		if _, ok := t.Body.(*syntax.BlockStmt); ok {
			w.inner++
			if !w.stage[t] {
				w.frameScopes = append(w.frameScopes, len(w.scopes))
			}
		}
	case *syntax.ForStmt:
		w.loop++
	case *syntax.Operation:
		if t.Op == syntax.And && t.Y == nil {
			if id, ok := syntax.Unparen(t.X).(*syntax.Name); ok && id.Value != "_" {
				w.addr[id.Value] = true
			}
		}
	case *syntax.Name:
		if w.clos > 0 && t.Value != "_" {
			w.refInClos[t.Value] = true
		} else if w.inner == 0 && t.Value != "_" {
			w.refTop[t.Value] = true
		}
	case *syntax.AssignStmt:
		w.assign(t)
	case *syntax.BranchStmt:
		if t.Tok == syntax.Goto && w.inner == 0 {
			w.hasGoto = true
		}
	case *syntax.RangeClause:
		if t.Def {
			for _, name := range logosAssignNames(t.Lhs) {
				if w.inner == 0 {
					w.declared[name] = true
				}
				// The for's scope is already on the stack.
				w.scopes[len(w.scopes)-1][name] = true
			}
		} else {
			for _, name := range logosAssignNames(t.Lhs) {
				w.inLoop[name] = true
				w.assigned(name)
			}
		}
	}
	w.stack = append(w.stack, node)
	return w
}

func (w *logosDisqualWalk) leave() {
	top := w.stack[len(w.stack)-1]
	w.stack = w.stack[:len(w.stack)-1]
	switch top := top.(type) {
	case *syntax.FuncLit, *syntax.GroupChild:
		w.clos--
		w.inner--
		w.frameScopes = w.frameScopes[:len(w.frameScopes)-1]
	case *syntax.LambdaExpr:
		if w.stage[top] {
			w.lam--
			w.frameScopes = w.frameScopes[:len(w.frameScopes)-1]
		}
		if _, ok := top.Body.(*syntax.BlockStmt); ok {
			w.inner--
			if !w.stage[top] {
				w.frameScopes = w.frameScopes[:len(w.frameScopes)-1]
			}
		}
	case *syntax.ForStmt:
		w.loop--
		w.scopes = w.scopes[:len(w.scopes)-1]
	case *syntax.AssignStmt:
		// Publish the statement's new bindings now that its operands
		// are walked; until here a same-named outer variable was still
		// the one its right-hand side referred to.
		if d, ok := w.deferred[top]; ok {
			for _, name := range d.names {
				d.scope[name] = true
			}
			delete(w.deferred, top)
		}
	case *syntax.BlockStmt, *syntax.CaseClause, *syntax.CommClause,
		*syntax.IfStmt, *syntax.SwitchStmt, *syntax.SwitchExpr:
		w.scopes = w.scopes[:len(w.scopes)-1]
	}
}

func (w *logosDisqualWalk) declare(node syntax.Node) {
	switch t := node.(type) {
	case *syntax.FuncLit:
		for _, f := range slices.Concat(t.Type.ParamList, t.Type.ResultList) {
			if f.Name != nil {
				w.params = append(w.params, f.Name.Value)
			}
		}
	case *syntax.LambdaExpr:
		if _, ok := t.Body.(*syntax.BlockStmt); ok {
			for _, name := range t.Params {
				w.params = append(w.params, name.Value)
			}
		}
	case *syntax.BlockStmt, *syntax.CaseClause, *syntax.CommClause,
		*syntax.IfStmt, *syntax.ForStmt, *syntax.SwitchStmt, *syntax.SwitchExpr:
		// Header-bearing statements get a scope too: their initializer
		// := declares into the statement's own scope, and recording it
		// is what lets a later closure write to the name stay local
		// instead of escaping onto a same-named outer variable.
		scope := make(map[string]bool, len(w.params))
		for _, name := range w.params {
			scope[name] = true
			// Only names of this frame's own function join the goto
			// disqualification set: a jump here cannot skip a guard
			// inside a nested literal, and a jump there cannot skip one
			// here, so closure-declared names stay eligible.
			if w.inner == 0 {
				w.declared[name] = true
			}
		}
		w.params = nil
		w.scopes = append(w.scopes, scope)
	case *syntax.VarDecl:
		for _, name := range t.NameList {
			w.scopes[len(w.scopes)-1][name.Value] = true
			if w.inner == 0 {
				w.declared[name.Value] = true
			}
		}
	}
}
func (w *logosDisqualWalk) assign(s *syntax.AssignStmt) {
	header := false
	switch w.stack[len(w.stack)-1].(type) {
	case *syntax.IfStmt, *syntax.ForStmt, *syntax.SwitchStmt, *syntax.SwitchExpr:
		// A switch expression's initializer declares into the
		// expression's own scope, like the statement forms.
		header = true
	}
	scope := w.scopes[len(w.scopes)-1]
	for _, name := range logosAssignNames(s.Lhs) {
		if s.Op == syntax.Def {
			if w.inner == 0 {
				w.declared[name] = true
			}
			redeclared := scope[name] && !header
			if !redeclared {
				// The new binding's scope begins when the statement
				// ends: its right-hand side still sees an outer
				// same-named variable, so publish the name in
				// leave() after the operands are walked.
				d := w.deferred[s]
				if d == nil {
					d = &logosDeferredDecl{scope: scope}
					w.deferred[s] = d
				}
				d.names = append(d.names, name)
				continue
			}
		}
		if w.loop > 0 {
			w.inLoop[name] = true
		}
		w.assigned(name)
	}
}

func (w *logosDisqualWalk) assigned(name string) {
	// Any closure assignment — function literal, group child, or a
	// stage lambda — can run after a guard is checked, so its captured
	// target can never narrow; only writes in the frame itself count as
	// plain outer assignments. A name the innermost closure declares — a
	// parameter or a block local — cannot outlive that closure, so a
	// write to it is not captured.
	if w.inner > 0 || w.lam > 0 {
		if n := len(w.frameScopes); n > 0 {
			for _, sc := range w.scopes[w.frameScopes[n-1]:] {
				if sc[name] {
					return
				}
			}
		}
		w.inClos[name] = true
	} else {
		w.assignOut[name] = true
	}
}

func (w *logosDisqualWalk) markStage(call *syntax.CallExpr) {
	if logosStageCalls(call) == nil {
		return
	}
	for _, arg := range call.ArgList {
		if lam, ok := syntax.Unparen(arg).(*syntax.LambdaExpr); ok {
			w.stage[lam] = true
		}
	}
}

func logosAssignNames(lhs syntax.Expr) []string {
	var names []string
	for _, e := range syntax.UnpackListExpr(lhs) {
		if id, ok := syntax.Unparen(e).(*syntax.Name); ok && id.Value != "_" {
			names = append(names, id.Value)
		}
	}
	return names
}

func (check *Checker) logosDisqualified(name string) bool {
	for _, set := range check.logosDisqual {
		if set[name] {
			return true
		}
	}
	return false
}

func (check *Checker) logosNarrowable(v *Var) bool {
	if v == nil || v.pkg != check.pkg || v.typ == nil {
		return false
	}
	switch v.Kind() {
	case LocalVar, RecvVar, ParamVar, ResultVar:
	default:
		return false
	}
	if logosAsOption(v.typ) == nil {
		return false
	}
	return !check.logosDisqualified(v.name)
}

func (check *Checker) logosNilTestOf(cond syntax.Expr) (v *Var, isNeq bool, ok bool) {
	op, ok := syntax.Unparen(cond).(*syntax.Operation)
	if !ok || (op.Op != syntax.Eql && op.Op != syntax.Neq) || op.Y == nil {
		return nil, false, false
	}
	var name *syntax.Name
	if check.isNil(op.X) {
		name, _ = syntax.Unparen(op.Y).(*syntax.Name)
	} else if check.isNil(op.Y) {
		name, _ = syntax.Unparen(op.X).(*syntax.Name)
	} else {
		return nil, false, false
	}
	if name == nil || name.Value == "_" {
		return nil, false, false
	}
	// The object the checker bound to this Name is authoritative: a
	// guard in an `if` initializer shadows an outer variable of the
	// same name, and re-resolving after that scope closes would attach
	// the proof to the wrong variable.
	obj, _ := check.Info.Uses[name]
	if obj == nil {
		obj = check.lookup(name.Value)
	}
	w, _ := obj.(*Var)
	if w == nil {
		return nil, false, false
	}
	return w, op.Op == syntax.Neq, true
}

func (check *Checker) logosCollectNeNil(cond syntax.Expr) []*Var {
	op, ok := syntax.Unparen(cond).(*syntax.Operation)
	if !ok || op.Y == nil {
		return nil
	}
	if op.Op == syntax.AndAnd {
		left := check.logosCollectNeNil(op.X)
		right := check.logosCollectNeNil(op.Y)
		return append(left, right...)
	}
	if op.Op != syntax.Neq {
		return nil
	}
	v, isNeq, ok := check.logosNilTestOf(cond)
	if !ok || !isNeq {
		return nil
	}
	return []*Var{v}
}

func (check *Checker) logosPushNarrow(vars []*Var) bool {
	if !check.conf.Logos {
		return false
	}
	var frame []*Var
	for _, v := range vars {
		if check.logosNarrowable(v) {
			frame = append(frame, v)
		}
	}
	if len(frame) == 0 {
		return false
	}
	if check.logosNarrow == nil {
		check.logosNarrow = make(map[*Var]int)
	}
	for _, v := range frame {
		check.logosNarrow[v]++
	}
	check.logosNarrowStack = append(check.logosNarrowStack, frame)
	return true
}

func (check *Checker) logosPopNarrow() {
	frames := check.logosNarrowStack
	frame := frames[len(frames)-1]
	check.logosNarrowStack = frames[:len(frames)-1]
	for _, v := range frame {
		if c := check.logosNarrow[v]; c <= 1 {
			delete(check.logosNarrow, v)
		} else {
			check.logosNarrow[v] = c - 1
		}
	}
}

func (check *Checker) logosNarrowBase() int {
	return len(check.logosNarrowStack)
}

func (check *Checker) logosPopToNarrow(base int) {
	for len(check.logosNarrowStack) > base {
		check.logosPopNarrow()
	}
}

func (check *Checker) logosPushIfThen(cond syntax.Expr) bool {
	return check.logosPushNarrow(check.logosCollectNeNil(cond))
}

func (check *Checker) logosPushAndCond(op syntax.Operator, lhs syntax.Expr) bool {
	if !check.conf.Logos || op != syntax.AndAnd {
		return false
	}
	return check.logosPushNarrow(check.logosCollectNeNil(lhs))
}

func (check *Checker) logosAfterStmt(s syntax.Stmt) {
	if !check.conf.Logos {
		return
	}
	ifStmt, ok := s.(*syntax.IfStmt)
	if !ok || ifStmt.Then == nil {
		return
	}
	v, isNeq, ok := check.logosNilTestOf(ifStmt.Cond)
	if !ok {
		return
	}
	if !check.logosExits(ifStmt.Then) {
		return
	}
	if ifStmt.Else != nil && !check.logosExits(ifStmt.Else) && (isNeq || check.logosElseAssigns(ifStmt.Else, v)) {
		return
	}
	if !isNeq {
		check.logosPushNarrow([]*Var{v})
	}
}

// logosRecordVoidPanic records builtin panic calls for loGo/s narrowing in
// functions without result parameters.
func (check *Checker) logosRecordVoidPanic(call *syntax.CallExpr) {
	if !check.conf.Logos || check.sig == nil || check.sig.results.Len() != 0 {
		return
	}
	if check.isPanic == nil {
		check.isPanic = make(map[*syntax.CallExpr]bool)
	}
	check.isPanic[call] = true
}

func (check *Checker) logosExits(s syntax.Stmt) bool {
	switch s := s.(type) {
	case *syntax.ReturnStmt:
		return true
	case *syntax.BranchStmt:
		return s.Tok != syntax.Fallthrough
	case *syntax.BlockStmt:
		list := s.List
		for len(list) > 0 {
			if _, ok := list[len(list)-1].(*syntax.EmptyStmt); !ok {
				break
			}
			list = list[:len(list)-1]
		}
		if len(list) == 0 {
			return false
		}
		return check.logosExits(list[len(list)-1])
	case *syntax.IfStmt:
		return s.Else != nil && check.logosExits(s.Then) && check.logosExits(s.Else)
	case *syntax.LabeledStmt:
		return check.logosExits(s.Stmt)
	case *syntax.ExprStmt:
		if call, ok := syntax.Unparen(s.X).(*syntax.CallExpr); ok {
			return check.isPanic[call]
		}
		return false
	case *syntax.ForStmt:
		if s.Cond != nil {
			return false
		}
		if _, ok := s.Init.(*syntax.RangeClause); ok {
			return false
		}
		hasBreak := false
		syntax.Inspect(s.Body, func(n syntax.Node) bool {
			if b, ok := n.(*syntax.BranchStmt); ok && b.Tok == syntax.Break {
				hasBreak = true
				return false
			}
			return !hasBreak
		})
		return !hasBreak
	default:
		return false
	}
}

func (check *Checker) logosElseAssigns(els syntax.Stmt, v *Var) bool {
	assigns := false
	syntax.Inspect(els, func(n syntax.Node) bool {
		if assigns {
			return false
		}
		switch t := n.(type) {
		case *syntax.AssignStmt:
			if t.Op != syntax.Def {
				for _, name := range logosAssignNames(t.Lhs) {
					if name == v.name {
						assigns = true
						return false
					}
				}
			}
		case *syntax.RangeClause:
			if !t.Def {
				for _, name := range logosAssignNames(t.Lhs) {
					if name == v.name {
						assigns = true
						return false
					}
				}
			}
		}
		return true
	})
	return assigns
}

func (check *Checker) logosPushIfElse(cond syntax.Expr) bool {
	v, isNeq, ok := check.logosNilTestOf(cond)
	if !ok || isNeq {
		return false
	}
	return check.logosPushNarrow([]*Var{v})
}

func (check *Checker) logosNarrowIdent(x *operand, obj Object) {
	if !check.conf.Logos {
		return
	}
	v, ok := obj.(*Var)
	if !ok || v.pkg != check.pkg {
		return
	}
	if n := len(check.logosLHS); n > 0 && check.logosLHS[n-1] == v {
		return
	}
	if check.logosNarrow[v] > 0 {
		if opt := logosAsOption(v.typ); opt != nil {
			x.typ_ = opt.Elem
		}
	}
}

func (check *Checker) logosStmtEnter(s syntax.Stmt) syntax.Stmt {
	prev := check.logosCurStmt
	check.logosCurStmt = s
	return prev
}

func (check *Checker) logosStmtExit(prev syntax.Stmt) {
	check.logosCurStmt = prev
}

func (check *Checker) logosLHSPush(lhs syntax.Expr) {
	if !check.conf.Logos {
		return
	}
	var v *Var
	if id, ok := syntax.Unparen(lhs).(*syntax.Name); ok && id.Value != "_" {
		v, _ = check.lookup(id.Value).(*Var)
	}
	check.logosLHS = append(check.logosLHS, v)
}

func (check *Checker) logosLHSPop() {
	if !check.conf.Logos {
		return
	}
	if n := len(check.logosLHS); n > 0 {
		check.logosLHS = check.logosLHS[:n-1]
	}
}

func (check *Checker) logosKillNarrow(lhs syntax.Expr) {
	if !check.conf.Logos {
		return
	}
	id, ok := syntax.Unparen(lhs).(*syntax.Name)
	if !ok || id.Value == "_" {
		return
	}
	v := check.logosLocalVar(id.Value)
	if v == nil {
		return
	}
	check.logosKillVar(v)
}

func (check *Checker) logosShortDecl(lhs []syntax.Expr) {
	if !check.conf.Logos {
		return
	}
	for _, e := range lhs {
		id, ok := syntax.Unparen(e).(*syntax.Name)
		if !ok || id.Value == "_" {
			continue
		}
		if alt, _ := check.scope.Lookup(id.Value).(*Var); alt != nil {
			check.logosKillVar(alt)
		}
	}
}

func (check *Checker) logosKillVar(v *Var) {
	if v == nil || v.pkg != check.pkg {
		return
	}
	delete(check.logosNarrow, v)
}

func (check *Checker) logosUnnarrowOperand(x *operand) {
	if !check.conf.Logos || !x.isValid() {
		return
	}
	id, ok := syntax.Unparen(x.expr).(*syntax.Name)
	if !ok {
		return
	}
	v := check.logosLocalVar(id.Value)
	if v == nil || check.logosNarrow[v] == 0 {
		return
	}
	if logosAsOption(v.typ) == nil {
		return
	}
	x.typ_ = v.typ
	check.updateExprType(x.expr, v.typ, false)
}

type logosEFEntry struct {
	err    *Var
	name   string
	proven bool
	// errKey pairs a seeded entry with the error destination every live
	// store of the result agrees on, so a nil check on that destination
	// inside the literal can prove the read. The zero key pairs with
	// nothing: blank-error and mixed stores never discharge a read.
	errKey logosEFKey
	// pos is the source position of the store that created the entry, so
	// diagnostics that choose among entries stay deterministic.
	pos syntax.Pos
}

// A logosEFKey names the destination a tracked result is stored in: the
// empty path is a plain variable, a field appends ".name", and a constant
// array index appends "[i]", so h.inner.stats and a[0] spell
// {h, ".inner.stats"} and {a, "[0]"}.
type logosEFKey struct {
	root *Var
	path string
}

func (k logosEFKey) displayName() string {
	if k.path == "" {
		return k.root.name
	}
	return k.root.name + k.path
}

type logosEFState struct {
	m map[logosEFKey]logosEFEntry
	// may marks results stored by a trailing-error call whose error has
	// no tracked identity (field or discarded): the value can reach a
	// later deferred read without a check. It is killed by any overwrite
	// and merged by union across branches. It is consulted when seeding
	// a deferred capture or a cleanup read, when projecting an invoked
	// literal's exit, and when joining a proof against a may-only input,
	// so ordinary reads (including blank discards like v, _ := f();
	// return v) are unaffected.
	may map[logosEFKey]bool
	// mayErr pairs each may-marked result with the error destination its
	// latest store used. Unlike the body-wide inventory it follows the
	// flow: overwriting either side drops the pairing, so a later nil
	// check cannot prove the original call.
	mayErr map[logosEFKey]logosEFKey
	// mayAlt holds the possible guards mayErrJoin vetoed away: when
	// branches pair one result with different errors, no single guard
	// proves a later read, so the vetoed guards stay as possibilities
	// for invocation-exit projection. A fresh store of the result
	// re-pairs it and drops the set; overwriting a guard narrows it.
	mayAlt map[logosEFKey][]logosEFKey
	// mayBroke holds the guards a normal or recovered path broke for a
	// result: a write overlapping a possible guard narrows the set but
	// the broken guard stays known, so a later join cannot restore it
	// by union with a path that skips the write. A fresh store of the
	// result re-pairs it and drops the set; writes on paths that panic
	// without recovery die with the path. Sets are stored sorted by
	// guard name for stable state comparison.
	mayBroke map[logosEFKey][]logosEFKey
	// brokeHere records the guard breaks established on the paths that
	// reach this state since the nearest enclosing directly invoked
	// literal began: dropWriting and dropCovered copy each break they
	// record for mayBroke. Joins union the sets; a path that panics
	// without recovery dies with its events. inlineFuncLit clears the
	// set at entry, so the exit set holds exactly the breaks this
	// invocation established on a normal or recovered exit, separate
	// from the cumulative mayBroke history an earlier break left.
	// Exit seeding consults it to tell a repeated break on a returning
	// path from an inherited break plus a panic-path write.
	brokeHere map[logosEFKey][]logosEFKey
	cleanups  *logosEFCleanup
}

func (s *logosEFState) set(k logosEFKey, e logosEFEntry) *logosEFState {
	m := maps.Clone(s.m)
	if m == nil {
		m = make(map[logosEFKey]logosEFEntry, 1)
	}
	m[k] = e
	out := &logosEFState{m: m, may: s.may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
	if s.may != nil && s.may[k] {
		may := maps.Clone(s.may)
		delete(may, k)
		out.may = may
	}
	return out
}

func (s *logosEFState) setMay(k logosEFKey) *logosEFState {
	if s.may != nil && s.may[k] {
		return s
	}
	may := maps.Clone(s.may)
	if may == nil {
		may = make(map[logosEFKey]bool, 1)
	}
	may[k] = true
	return &logosEFState{m: s.m, may: may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
}

// setMayErr records the error destination guarding may-marked k. The
// pairing belongs to the latest store in flow order; overwriting either
// side drops it through dropWriting.
func (p *logosEFPass) setMayErr(st *logosEFState, k logosEFKey, errKey logosEFKey) *logosEFState {
	if e, ok := st.mayErr[k]; ok && e == errKey {
		if _, ok := st.mayAlt[k]; !ok {
			if _, ok := st.mayBroke[k]; !ok {
				return st
			}
		}
	}
	mayErr := maps.Clone(st.mayErr)
	if mayErr == nil {
		mayErr = make(map[logosEFKey]logosEFKey, 1)
	}
	mayErr[k] = errKey
	// A fresh store re-pairs the result, so vetoed possibilities for it
	// are dead, along with any record of a guard broken before it.
	mayAlt := st.mayAlt
	if _, ok := mayAlt[k]; ok {
		mayAlt = maps.Clone(mayAlt)
		delete(mayAlt, k)
	}
	mayBroke := st.mayBroke
	if _, ok := mayBroke[k]; ok {
		mayBroke = maps.Clone(mayBroke)
		delete(mayBroke, k)
	}
	return &logosEFState{m: st.m, may: st.may, mayErr: mayErr, mayAlt: mayAlt, mayBroke: mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
}

// setMayDiscarded records an empty pairing for may-marked k: the latest
// store discarded its error, so the live value has no guard. Unlike a
// named re-pairing, it keeps prior vetoed possibilities: the value may
// still be an older guarded one.
func (s *logosEFState) setMayDiscarded(k logosEFKey) *logosEFState {
	if e, ok := s.mayErr[k]; ok && e == (logosEFKey{}) {
		if _, ok := s.mayBroke[k]; !ok {
			return s
		}
	}
	mayErr := maps.Clone(s.mayErr)
	if mayErr == nil {
		mayErr = make(map[logosEFKey]logosEFKey, 1)
	}
	mayErr[k] = logosEFKey{}
	mayBroke := s.mayBroke
	if _, ok := mayBroke[k]; ok {
		mayBroke = maps.Clone(mayBroke)
		delete(mayBroke, k)
	}
	return &logosEFState{m: s.m, may: s.may, mayErr: mayErr, mayAlt: s.mayAlt, mayBroke: mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
}

// setSeed adds a deferred-capture entry without killing may-reach: seeding
// is analysis, not a store, so an untracked value that reaches the literal
// stays marked for the unprove check that follows.
func (s *logosEFState) setSeed(k logosEFKey, e logosEFEntry) *logosEFState {
	m := maps.Clone(s.m)
	if m == nil {
		m = make(map[logosEFKey]logosEFEntry, 1)
	}
	m[k] = e
	return &logosEFState{m: m, may: s.may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
}

// dropWriting stops tracking a destination that a write to k can change:
// k itself, anything nested inside it, and any destination that contains k.
// Paths name direct value-struct fields only, so sibling paths never alias
// each other.
func (s *logosEFState) dropWriting(k logosEFKey) *logosEFState {
	var out map[logosEFKey]logosEFEntry
	for v := range s.m {
		if v.root != k.root {
			continue
		}
		if logosEFPathUnder(v.path, k.path) || logosEFPathUnder(k.path, v.path) {
			if out == nil {
				out = maps.Clone(s.m)
			}
			delete(out, v)
		}
	}
	var mayOut map[logosEFKey]bool
	for v := range s.may {
		if v.root != k.root {
			continue
		}
		if logosEFPathUnder(v.path, k.path) || logosEFPathUnder(k.path, v.path) {
			if mayOut == nil {
				mayOut = maps.Clone(s.may)
			}
			delete(mayOut, v)
		}
	}
	// A write also drops pairings whose error destination it overlaps:
	// the stored error no longer guards the paired result. A write that
	// breaks the guard without touching the result records it: the exit
	// stays loud even when another path keeps or discards its own
	// pairing. A write that touches the result supersedes the value and
	// drops any record of guards broken before it. Vetoed guard sets
	// narrow the same way: a write overlapping the result kills the set,
	// and a write overlapping a possible guard removes it.
	var errOut map[logosEFKey]logosEFKey
	brokeOut := s.mayBroke
	brokeChanged := false
	// hereOut records the same breaks for the per-invocation set,
	// including a repeated break of a guard the cumulative set already
	// holds: every live guard-breaking write records, so a repeated
	// break on a returning path stays distinguishable from an inherited
	// break plus a panic-path write.
	hereOut := s.brokeHere
	hereChanged := false
	for v, ek := range s.mayErr {
		if v.root != k.root && ek.root != k.root {
			continue
		}
		vHit := v.root == k.root && (logosEFPathUnder(v.path, k.path) || logosEFPathUnder(k.path, v.path))
		guardHit := ek != (logosEFKey{}) && ek.root == k.root && (logosEFPathUnder(ek.path, k.path) || logosEFPathUnder(k.path, ek.path))
		if !vHit && !guardHit {
			continue
		}
		if errOut == nil {
			errOut = maps.Clone(s.mayErr)
		}
		delete(errOut, v)
		if vHit {
			// A fresh store of the result supersedes it: drop any
			// record of guards broken before it.
			if _, ok := brokeOut[v]; ok {
				if !brokeChanged {
					brokeOut = maps.Clone(s.mayBroke)
					brokeChanged = true
				}
				delete(brokeOut, v)
			}
			if _, ok := hereOut[v]; ok {
				if !hereChanged {
					hereOut = maps.Clone(s.brokeHere)
					hereChanged = true
				}
				delete(hereOut, v)
			}
			continue
		}
		// A checked result carries no live pairing to break: overwriting
		// its guard records nothing.
		if !s.may[v] {
			continue
		}
		merged := append([]logosEFKey(nil), brokeOut[v]...)
		if !slices.Contains(merged, ek) {
			merged = append(merged, ek)
		}
		slices.SortFunc(merged, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if !brokeChanged {
			brokeOut = maps.Clone(s.mayBroke)
			brokeChanged = true
		}
		if brokeOut == nil {
			brokeOut = make(map[logosEFKey][]logosEFKey, 1)
		}
		brokeOut[v] = merged
		if !hereChanged {
			hereOut = maps.Clone(s.brokeHere)
			hereChanged = true
		}
		hereOut = noteBrokeHere(hereOut, v, ek)
	}
	// A write that supersedes the result drops any record of guards
	// broken before it, even when no pairing remains to drive the
	// removal: the reset value carries no broken guard. Overlap in
	// either direction supersedes, mirroring the pairing drop above.
	for v := range s.mayBroke {
		if _, ok := brokeOut[v]; !ok {
			continue
		}
		if v.root != k.root || (!logosEFPathUnder(v.path, k.path) && !logosEFPathUnder(k.path, v.path)) {
			continue
		}
		if !brokeChanged {
			brokeOut = maps.Clone(s.mayBroke)
			brokeChanged = true
		}
		delete(brokeOut, v)
		if _, ok := hereOut[v]; ok {
			if !hereChanged {
				hereOut = maps.Clone(s.brokeHere)
				hereChanged = true
			}
			delete(hereOut, v)
		}
	}
	var altOut map[logosEFKey][]logosEFKey
	for v, gs := range s.mayAlt {
		vHit := v.root == k.root && (logosEFPathUnder(v.path, k.path) || logosEFPathUnder(k.path, v.path))
		var kept []logosEFKey
		var broken []logosEFKey
		for _, g := range gs {
			if g.root == k.root && (logosEFPathUnder(g.path, k.path) || logosEFPathUnder(k.path, g.path)) {
				broken = append(broken, g)
				continue
			}
			kept = append(kept, g)
		}
		if !vHit && len(broken) == 0 {
			continue
		}
		if altOut == nil {
			altOut = maps.Clone(s.mayAlt)
		}
		if vHit || len(kept) == 0 {
			delete(altOut, v)
		} else {
			altOut[v] = kept
		}
		if vHit {
			// A fresh store of the result supersedes it: drop any
			// record of guards broken before it.
			if _, ok := brokeOut[v]; ok {
				if !brokeChanged {
					brokeOut = maps.Clone(s.mayBroke)
					brokeChanged = true
				}
				delete(brokeOut, v)
			}
			if _, ok := hereOut[v]; ok {
				if !hereChanged {
					hereOut = maps.Clone(s.brokeHere)
					hereChanged = true
				}
				delete(hereOut, v)
			}
			continue
		}
		if len(broken) != 0 && s.may[v] {
			merged := append([]logosEFKey(nil), brokeOut[v]...)
			for _, g := range broken {
				if !slices.Contains(merged, g) {
					merged = append(merged, g)
				}
			}
			slices.SortFunc(merged, func(x, y logosEFKey) int {
				if x.root.name != y.root.name {
					return strings.Compare(x.root.name, y.root.name)
				}
				return strings.Compare(x.path, y.path)
			})
			if !brokeChanged {
				brokeOut = maps.Clone(s.mayBroke)
				brokeChanged = true
			}
			if brokeOut == nil {
				brokeOut = make(map[logosEFKey][]logosEFKey, 1)
			}
			brokeOut[v] = merged
			if !hereChanged {
				hereOut = maps.Clone(s.brokeHere)
				hereChanged = true
			}
			hereOut = noteBrokeHere(hereOut, v, broken...)
		}
	}
	if out == nil && mayOut == nil && errOut == nil && altOut == nil && !brokeChanged && !hereChanged {
		return s
	}
	m := s.m
	if out != nil {
		m = out
	}
	may := s.may
	if mayOut != nil {
		may = mayOut
	}
	mayErr := s.mayErr
	if errOut != nil {
		mayErr = errOut
	}
	mayAlt := s.mayAlt
	if altOut != nil {
		mayAlt = altOut
	}
	mayBroke := s.mayBroke
	if brokeChanged {
		mayBroke = brokeOut
		if len(mayBroke) == 0 {
			mayBroke = nil
		}
	}
	brokeHere := s.brokeHere
	if hereChanged {
		brokeHere = hereOut
	}
	return &logosEFState{m: m, may: may, mayErr: mayErr, mayAlt: mayAlt, mayBroke: mayBroke, brokeHere: brokeHere, cleanups: s.cleanups}
}

// dropCovered forgets the entries a quiet field write fully overwrites:
// the destination itself and anything nested inside it. It keeps strict
// ancestors: resetting one field does not prove the whole value was
// reset. Pairings whose error destination the write overlaps are still
// dropped, mirroring the flow state.
func (s *logosEFState) dropCovered(k logosEFKey) *logosEFState {
	var out map[logosEFKey]logosEFEntry
	for v := range s.m {
		if v.root != k.root {
			continue
		}
		if logosEFPathUnder(v.path, k.path) {
			if out == nil {
				out = maps.Clone(s.m)
			}
			delete(out, v)
		}
	}
	var mayOut map[logosEFKey]bool
	for v := range s.may {
		if v.root != k.root {
			continue
		}
		if logosEFPathUnder(v.path, k.path) {
			if mayOut == nil {
				mayOut = maps.Clone(s.may)
			}
			delete(mayOut, v)
		}
	}
	var errOut map[logosEFKey]logosEFKey
	brokeOut := s.mayBroke
	brokeChanged := false
	// hereOut records the same breaks for the per-invocation set,
	// including a repeated break of a guard the cumulative set already
	// holds: every live guard-breaking write records, so a repeated
	// break on a returning path stays distinguishable from an inherited
	// break plus a panic-path write.
	hereOut := s.brokeHere
	hereChanged := false
	for v, ek := range s.mayErr {
		vHit := v.root == k.root && logosEFPathUnder(v.path, k.path)
		guardHit := ek != (logosEFKey{}) && ek.root == k.root && (logosEFPathUnder(ek.path, k.path) || logosEFPathUnder(k.path, ek.path))
		if !vHit && !guardHit {
			continue
		}
		if errOut == nil {
			errOut = maps.Clone(s.mayErr)
		}
		delete(errOut, v)
		if vHit {
			if _, ok := brokeOut[v]; ok {
				if !brokeChanged {
					brokeOut = maps.Clone(s.mayBroke)
					brokeChanged = true
				}
				delete(brokeOut, v)
			}
			if _, ok := hereOut[v]; ok {
				if !hereChanged {
					hereOut = maps.Clone(s.brokeHere)
					hereChanged = true
				}
				delete(hereOut, v)
			}
			continue
		}
		if !s.may[v] {
			continue
		}
		merged := append([]logosEFKey(nil), brokeOut[v]...)
		if !slices.Contains(merged, ek) {
			merged = append(merged, ek)
		}
		slices.SortFunc(merged, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if !brokeChanged {
			brokeOut = maps.Clone(s.mayBroke)
			brokeChanged = true
		}
		if brokeOut == nil {
			brokeOut = make(map[logosEFKey][]logosEFKey, 1)
		}
		brokeOut[v] = merged
		if !hereChanged {
			hereOut = maps.Clone(s.brokeHere)
			hereChanged = true
		}
		hereOut = noteBrokeHere(hereOut, v, ek)
	}
	// A write that covers the result drops any record of guards broken
	// before it, even when no pairing remains to drive the removal: the
	// reset value carries no broken guard. Full coverage supersedes,
	// mirroring the pairing drop above.
	for v := range s.mayBroke {
		if _, ok := brokeOut[v]; !ok {
			continue
		}
		if v.root != k.root || !logosEFPathUnder(v.path, k.path) {
			continue
		}
		if !brokeChanged {
			brokeOut = maps.Clone(s.mayBroke)
			brokeChanged = true
		}
		delete(brokeOut, v)
		if _, ok := hereOut[v]; ok {
			if !hereChanged {
				hereOut = maps.Clone(s.brokeHere)
				hereChanged = true
			}
			delete(hereOut, v)
		}
	}
	var altOut map[logosEFKey][]logosEFKey
	for v, gs := range s.mayAlt {
		vHit := v.root == k.root && logosEFPathUnder(v.path, k.path)
		var kept []logosEFKey
		var broken []logosEFKey
		for _, g := range gs {
			if g.root == k.root && (logosEFPathUnder(g.path, k.path) || logosEFPathUnder(k.path, g.path)) {
				broken = append(broken, g)
				continue
			}
			kept = append(kept, g)
		}
		if !vHit && len(broken) == 0 {
			continue
		}
		if altOut == nil {
			altOut = maps.Clone(s.mayAlt)
		}
		if vHit || len(kept) == 0 {
			delete(altOut, v)
		} else {
			altOut[v] = kept
		}
		if vHit {
			if _, ok := brokeOut[v]; ok {
				if !brokeChanged {
					brokeOut = maps.Clone(s.mayBroke)
					brokeChanged = true
				}
				delete(brokeOut, v)
			}
			if _, ok := hereOut[v]; ok {
				if !hereChanged {
					hereOut = maps.Clone(s.brokeHere)
					hereChanged = true
				}
				delete(hereOut, v)
			}
			continue
		}
		if len(broken) != 0 && s.may[v] {
			merged := append([]logosEFKey(nil), brokeOut[v]...)
			for _, g := range broken {
				if !slices.Contains(merged, g) {
					merged = append(merged, g)
				}
			}
			slices.SortFunc(merged, func(x, y logosEFKey) int {
				if x.root.name != y.root.name {
					return strings.Compare(x.root.name, y.root.name)
				}
				return strings.Compare(x.path, y.path)
			})
			if !brokeChanged {
				brokeOut = maps.Clone(s.mayBroke)
				brokeChanged = true
			}
			if brokeOut == nil {
				brokeOut = make(map[logosEFKey][]logosEFKey, 1)
			}
			brokeOut[v] = merged
			if !hereChanged {
				hereOut = maps.Clone(s.brokeHere)
				hereChanged = true
			}
			hereOut = noteBrokeHere(hereOut, v, broken...)
		}
	}
	if out == nil && mayOut == nil && errOut == nil && altOut == nil && !brokeChanged && !hereChanged {
		return s
	}
	m := s.m
	if out != nil {
		m = out
	}
	may := s.may
	if mayOut != nil {
		may = mayOut
	}
	mayErr := s.mayErr
	if errOut != nil {
		mayErr = errOut
	}
	mayAlt := s.mayAlt
	if altOut != nil {
		mayAlt = altOut
	}
	mayBroke := s.mayBroke
	if brokeChanged {
		mayBroke = brokeOut
		if len(mayBroke) == 0 {
			mayBroke = nil
		}
	}
	brokeHere := s.brokeHere
	if hereChanged {
		brokeHere = hereOut
	}
	return &logosEFState{m: m, may: may, mayErr: mayErr, mayAlt: mayAlt, mayBroke: mayBroke, brokeHere: brokeHere, cleanups: s.cleanups}
}

// logosEFPathUnder reports whether path denotes prefix or a destination
// nested inside it; the empty prefix is the whole root.
func logosEFPathUnder(path, prefix string) bool {
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	if len(path) == len(prefix) {
		return true
	}
	switch path[len(prefix)] {
	case '.', '[':
		return true
	}
	return false
}

// breakGuard forgets the error pairings a destination guards without
// touching the values themselves: a call that receives the destination's
// address may clear the guard through the pointer after the pairing was
// established, so no later nil check can validate the values it guarded.
// Unlike dropWriting, an opaque write never supersedes the value: the
// pairing drops and the break is recorded, keeping later reads loud. A
// whole-root address breaks every pairing rooted there.
func (s *logosEFState) breakGuard(k logosEFKey) *logosEFState {
	var errOut map[logosEFKey]logosEFKey
	brokeOut := s.mayBroke
	brokeChanged := false
	hereOut := s.brokeHere
	hereChanged := false
	for v, ek := range s.mayErr {
		if ek == (logosEFKey{}) {
			continue
		}
		overlaps := func(a, b string) bool {
			return b == "" || logosEFPathUnder(a, b) || logosEFPathUnder(b, a)
		}
		if v.root != k.root && ek.root != k.root {
			continue
		}
		vHit := v.root == k.root && overlaps(v.path, k.path)
		guardHit := ek.root == k.root && overlaps(ek.path, k.path)
		if !vHit && !guardHit {
			continue
		}
		if errOut == nil {
			errOut = maps.Clone(s.mayErr)
		}
		delete(errOut, v)
		if !s.may[v] {
			continue
		}
		merged := append([]logosEFKey(nil), brokeOut[v]...)
		if !slices.Contains(merged, ek) {
			merged = append(merged, ek)
		}
		slices.SortFunc(merged, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if !brokeChanged {
			brokeOut = maps.Clone(s.mayBroke)
			brokeChanged = true
		}
		if brokeOut == nil {
			brokeOut = make(map[logosEFKey][]logosEFKey, 1)
		}
		brokeOut[v] = merged
		if !hereChanged {
			hereOut = maps.Clone(s.brokeHere)
			hereChanged = true
		}
		hereOut = noteBrokeHere(hereOut, v, ek)
	}
	if errOut == nil && !brokeChanged && !hereChanged {
		return s
	}
	mayBroke := s.mayBroke
	if brokeChanged {
		mayBroke = brokeOut
		if len(mayBroke) == 0 {
			mayBroke = nil
		}
	}
	brokeHere := s.brokeHere
	if hereChanged {
		brokeHere = hereOut
	}
	mayErr := s.mayErr
	if errOut != nil {
		mayErr = errOut
	}
	return &logosEFState{m: s.m, may: s.may, mayErr: mayErr, mayAlt: s.mayAlt, mayBroke: mayBroke, brokeHere: brokeHere, cleanups: s.cleanups}
}

// logosEFPathPrefixes lists the proper prefixes of a destination path:
// ".a[0].b" yields ".a" and ".a[0]".
func logosEFPathPrefixes(path string) []string {
	var out []string
	for i := 0; i < len(path); {
		j := i + 1
		if path[i] == '.' {
			for j < len(path) && path[j] != '.' && path[j] != '[' {
				j++
			}
		} else {
			for j < len(path) && path[j] != ']' {
				j++
			}
			j++
		}
		i = j
		if i < len(path) {
			out = append(out, path[:i])
		}
	}
	return out
}

func (s *logosEFState) remap(f func(logosEFEntry) logosEFEntry) *logosEFState {
	var out map[logosEFKey]logosEFEntry
	for v, e := range s.m {
		ne := f(e)
		if ne == e {
			continue
		}
		if out == nil {
			out = maps.Clone(s.m)
		}
		out[v] = ne
	}
	if out == nil {
		return s
	}
	return &logosEFState{m: out, may: s.may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
}

func (s *logosEFState) prove(errV *Var) *logosEFState {
	return s.remap(func(e logosEFEntry) logosEFEntry {
		e.proven = e.proven || e.err == errV
		return e
	})
}

// dropMayFor stops marking the results guarded by errKey as may-reach:
// the nil test proved the guarding call succeeded on this path. It also
// discharges seeded entries that every live store pairs with errKey, so a
// nil check inside the deferred literal can prove its own read. A store
// that only runs after the literal registers leaves no flow pairing, so a
// unanimous inventory pairing with no other writer proves the same way,
// while any plain write or differently-paired store keeps the rejection.
// Results that rewritten wrote since the guard was read keep their marks.
func (p *logosEFPass) dropMayFor(st *logosEFState, errKey logosEFKey, rewritten *logosEFEffects) *logosEFState {
	s := st
	if (s.may == nil || len(s.mayErr) == 0) && len(s.m) == 0 {
		return s
	}
	var out map[logosEFKey]bool
	for v := range s.may {
		if ek, ok := s.mayErr[v]; !ok || ek != errKey || (rewritten != nil && rewritten.writes(v)) {
			continue
		}
		if out == nil {
			out = maps.Clone(s.may)
		}
		delete(out, v)
	}
	var mout map[logosEFKey]logosEFEntry
	for k, e := range s.m {
		if e.proven || e.err != nil || e.errKey != errKey || errKey == (logosEFKey{}) {
			continue
		}
		if s.mayErr[k] == errKey {
			if rewritten != nil && rewritten.writes(k) {
				continue
			}
		} else if len(s.mayAlt[k]) != 0 || s.mayErr[k] != (logosEFKey{}) || (rewritten != nil && rewritten.writes(k)) || !p.futurePairClean(k, errKey) {
			continue
		}
		if mout == nil {
			mout = maps.Clone(s.m)
		}
		e.proven = true
		mout[k] = e
	}
	if out == nil && mout == nil {
		return s
	}
	m := s.m
	if mout != nil {
		m = mout
	}
	may := s.may
	if out != nil {
		may = out
		if len(may) == 0 {
			may = nil
		}
	}
	return &logosEFState{m: m, may: may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
}

// futurePairClean reports whether every recorded write of the value k and
// of its paired error errKey belongs to a call store pairing k with
// errKey. The inventory pairing a seed carries is then the only one any
// later statement can establish: a plain write of either side, or a store
// with a different error, fails the counts and keeps the read unproven,
// so an intervening overwrite still invalidates the proof. Pairings are
// matched by the assignment that wrote them, not by count alone: one call
// assigning the same result twice still pairs it, so a separate reset of
// the error can no longer balance the duplicate.
func (p *logosEFPass) futurePairClean(k, errKey logosEFKey) bool {
	if p.assigns == nil {
		p.collectAssigns()
	}
	// An error destination exposed through an address-taking use cannot
	// borrow an inventory pairing: a clearing call the inventory never
	// sees would still balance the counts.
	if !p.trackable(errKey) {
		return false
	}
	if len(p.assigns[k]) != len(p.storePos[k]) {
		return false
	}
	if len(p.pairSrc[k]) != len(p.storeErrKey[k]) {
		return false
	}
	paired := 0
	pairing := make(map[syntax.Node]bool)
	for i, ek := range p.storeErrKey[k] {
		if ek == errKey {
			paired++
			pairing[p.pairSrc[k][i]] = true
		}
	}
	if len(p.assigns[errKey]) != paired {
		return false
	}
	for _, src := range p.writeSrc[errKey] {
		if !pairing[src] {
			return false
		}
	}
	for k2, eks := range p.storeErrKey {
		if k2 == k {
			continue
		}
		for _, ek := range eks {
			if ek == errKey {
				return false
			}
		}
	}
	return true
}

func (s *logosEFState) detach(errV *Var) *logosEFState {
	return s.remap(func(e logosEFEntry) logosEFEntry {
		if e.err == errV {
			e.err = nil
		}
		return e
	})
}

// clearBrokeHere forgets the break events established before the current
// invocation began. The cumulative mayBroke history stays: only the
// per-invocation set restarts, so the exit set holds exactly the breaks
// this invocation established on a normal or recovered exit.
func (s *logosEFState) clearBrokeHere() *logosEFState {
	if s == nil || s.brokeHere == nil {
		return s
	}
	return &logosEFState{m: s.m, may: s.may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, cleanups: s.cleanups}
}

// unionBrokeHere joins break events established on another path reaching
// the same point, keeping the per-invocation set separate from the
// cumulative mayBroke history. Keys and guards defined inside the current
// literal stay local.
func (s *logosEFState) unionBrokeHere(other *logosEFState, inside map[*Var]bool) *logosEFState {
	if other == nil || len(other.brokeHere) == 0 {
		return s
	}
	merged := s.brokeHere
	changed := false
	for k, gs := range other.brokeHere {
		if inside[k.root] {
			continue
		}
		var fresh []logosEFKey
		for _, g := range gs {
			if inside[g.root] || slices.Contains(merged[k], g) {
				continue
			}
			fresh = append(fresh, g)
		}
		if len(fresh) == 0 {
			continue
		}
		union := append([]logosEFKey(nil), merged[k]...)
		union = append(union, fresh...)
		slices.SortFunc(union, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if !changed {
			merged = maps.Clone(s.brokeHere)
			changed = true
		}
		if merged == nil {
			merged = make(map[logosEFKey][]logosEFKey, 1)
		}
		merged[k] = union
	}
	if !changed {
		return s
	}
	return &logosEFState{m: s.m, may: s.may, mayErr: s.mayErr, mayAlt: s.mayAlt, mayBroke: s.mayBroke, brokeHere: merged, cleanups: s.cleanups}
}

func (p *logosEFPass) capture(st *logosEFState) *logosEFState {
	if st == nil {
		return nil
	}
	if p.assigns == nil {
		p.collectAssigns()
	}
	var out map[logosEFKey]logosEFEntry
	for k, e := range st.m {
		if !e.proven || p.stable(k) {
			continue
		}
		if out == nil {
			out = maps.Clone(st.m)
		}
		e.proven = false
		out[k] = e
	}
	if out == nil {
		return st
	}
	return &logosEFState{m: out, may: st.may, mayErr: st.mayErr, mayAlt: st.mayAlt, mayBroke: st.mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
}

// projectInvocationMay seeds ordinary entries for field pairings that
// survive a directly invoked literal: after the invocation, later reads
// check the guard instead of staying silent. Only results the invocation
// wrote, or whose incoming guard it broke, project: an unrelated write
// leaves incoming marks silent. A pairing the invocation broke, a vetoed
// possible guard it broke, and a possible guard it broke on a returning
// path even when an earlier break already recorded it, each seed an entry
// no check can discharge. With no live pairing and no surviving veto or
// break, every path discarded the latest store and ordinary reads stay
// silent. Results never paired with a named error stay silent. On a
// recovered continuation every surviving live pairing projects: the
// recovered exit still holds each unchecked result, and no normal path
// exists that could have discharged it.
func (p *logosEFPass) projectInvocationMay(before, end *logosEFState, lit *syntax.FuncLit, eff *logosEFEffects, recovered bool) *logosEFState {
	if end == nil || len(end.may) == 0 {
		return end
	}
	if p.assigns == nil {
		p.collectAssigns()
	}
	var out map[logosEFKey]logosEFEntry
	for k := range end.may {
		if _, ok := end.m[k]; ok {
			continue
		}
		brokeIncoming := false
		if !invocationWrote(eff, k) {
			ekIn, ok := before.mayErr[k]
			if ok && ekIn != (logosEFKey{}) && invocationWrote(eff, ekIn) {
				// Live guard broken: fall into the paired seeding below.
				brokeIncoming = true
			} else if brokeVetoedGuard(before.mayBroke[k], end.mayBroke[k]) ||
				invocationBrokePossible(before, end, k) {
				// A vetoed possible guard broken on a normal or
				// recovered exit leaves no single guard a later check
				// could use. The broken set survives joins by union,
				// so a path that skips the write cannot restore the
				// guard; writes on unrecovered panic paths die with
				// the path and never enter the set. Breaking a possible
				// guard on a returning path counts the same even when
				// an earlier break already recorded it.
				name := "its error"
				if n, ok := p.tracked[k]; ok {
					name = n
				}
				if out == nil {
					out = maps.Clone(end.m)
					if out == nil {
						out = make(map[logosEFKey]logosEFEntry, 1)
					}
				}
				out[k] = logosEFEntry{name: name, pos: lit.Pos()}
				continue
			} else if !recovered {
				continue
			}
		}
		// The exit state decides: a discarded store on every path stays
		// silent for ordinary reads, so the invocation projects nothing
		// for it. A surviving possible guard or break, a broken incoming
		// live guard, and a named pairing from any path that survives in
		// no pairing at exit each mean some path lost the guard the value
		// needs: seed an entry no check can discharge. A live pairing
		// seeds an entry the guard check discharges.
		ek, ok := end.mayErr[k]
		if ok && ek == (logosEFKey{}) {
			continue
		}
		if !ok {
			if !brokeIncoming && len(end.mayAlt[k]) == 0 && len(end.mayBroke[k]) == 0 && !effPaired(eff, k) {
				continue
			}
		}
		name := "its error"
		if ek != (logosEFKey{}) {
			name = ek.displayName()
		} else if n, ok := p.tracked[k]; ok {
			name = n
		}
		if out == nil {
			out = maps.Clone(end.m)
			if out == nil {
				out = make(map[logosEFKey]logosEFEntry, 1)
			}
		}
		out[k] = logosEFEntry{name: name, errKey: ek, pos: lit.Pos()}
	}
	if out == nil {
		return end
	}
	return &logosEFState{m: out, may: end.may, mayErr: end.mayErr, mayAlt: end.mayAlt, mayBroke: end.mayBroke, brokeHere: end.brokeHere, cleanups: end.cleanups}
}

// invocationWrote reports whether the effects of a directly invoked
// literal wrote a destination that overlaps k: a plain, created, or
// may-reach store in its body, or in a cleanup it registered (those run
// when the literal returns, before the caller continues).
func invocationWrote(eff *logosEFEffects, k logosEFKey) bool {
	if eff == nil {
		return false
	}
	if eff.writes(k) {
		return true
	}
	return eff.deferred != nil && eff.deferred.writes(k)
}

// brokeVetoedGuard reports whether the invocation broke a vetoed
// possible guard on a normal or recovered exit: a guard in after that
// no path reaching the invocation had already broken. The broken set
// survives joins by union, so a path that skips the write cannot hide
// the break; writes on paths that panic without recovery die with the
// path and never enter the set.
func brokeVetoedGuard(before, after []logosEFKey) bool {
	for _, g := range after {
		if !slices.Contains(before, g) {
			return true
		}
	}
	return false
}

// invocationBrokePossible reports whether the invocation broke an error
// destination that could guard k before the call, on a path that reaches
// a normal or recovered exit. A guard already broken before the call still
// counts when this invocation breaks it again: the exit's own break set,
// cleared at entry, holds the repeated break even though the cumulative
// broken set cannot show it. Writes on paths that panic without recovery
// die with the path and never enter the set.

// effPaired reports whether the invocation ever paired k with a named
// error on any path, even when a later store discarded the error or broke
// the pairing: the value may still hold the older guarded result.
func effPaired(eff *logosEFEffects, k logosEFKey) bool {
	return eff != nil && eff.paired[k]
}
func invocationBrokePossible(before, end *logosEFState, k logosEFKey) bool {
	if end == nil || before == nil {
		return false
	}
	for _, g := range end.mayBroke[k] {
		if !slices.Contains(end.brokeHere[k], g) {
			continue
		}
		if ek, ok := before.mayErr[k]; ok && ek == g {
			return true
		}
		if slices.Contains(before.mayAlt[k], g) {
			return true
		}
	}
	return false
}

// seedCleanupReads materializes ordinary entries for unchecked field
// pairings live at a cleanup's entry, so a cleanup read needs the same
// check a flow read would. The entries exist only for the cleanup body:
// ordinary reads elsewhere stay silent. A cleanup that checks the guard
// first proves its own read through dropMayFor.
func (p *logosEFPass) seedCleanupReads(lit *syntax.FuncLit, st *logosEFState) *logosEFState {
	if st == nil || len(st.may) == 0 {
		return st
	}
	if p.assigns == nil {
		p.collectAssigns()
	}
	var out map[logosEFKey]logosEFEntry
	for k := range st.may {
		if _, ok := st.m[k]; ok {
			continue
		}
		ek := st.mayErr[k]
		name := "its error"
		if ek != (logosEFKey{}) {
			name = ek.displayName()
		} else if n, ok := p.tracked[k]; ok {
			name = n
		}
		if out == nil {
			out = maps.Clone(st.m)
			if out == nil {
				out = make(map[logosEFKey]logosEFEntry, 1)
			}
		}
		out[k] = logosEFEntry{name: name, errKey: ek, pos: lit.Pos()}
	}
	if out == nil {
		return st
	}
	return &logosEFState{m: out, may: st.may, mayErr: st.mayErr, mayAlt: st.mayAlt, mayBroke: st.mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
}

// stable reports whether a destination's memory can no longer change
// before a deferred body runs: a variable written exactly once, at its
// declaration; a field or element written exactly once, by the tracked
// call, inside a root that nothing else writes and whose address is never
// taken.
func (p *logosEFPass) stable(k logosEFKey) bool {
	if p.addr[k.root] {
		return false
	}
	if k.path == "" {
		return p.initialized[k.root] && len(p.assigns[k]) == 1
	}
	if len(p.assigns[k]) != 1 {
		return false
	}
	if n := len(p.assigns[logosEFKey{root: k.root}]); n > 0 && !(p.initialized[k.root] && n == 1) {
		return false
	}
	if p.inLoop[k] {
		return false
	}
	for _, pre := range logosEFPathPrefixes(k.path) {
		if len(p.assigns[logosEFKey{root: k.root, path: pre}]) > 0 {
			return false
		}
	}
	return true
}

func logosEFJoin(a, b *logosEFState) *logosEFState {
	switch {
	case a == nil:
		return b
	case b == nil || a == b:
		return a
	}
	m := maps.Clone(a.m)
	if m == nil {
		m = make(map[logosEFKey]logosEFEntry, len(b.m))
	}
	// A may-only input vetoes a proof the other branch holds: the merged
	// value may come from a path that never checked it, so a carried
	// entry stays unproven. A checked branch contributes only a safe
	// value, so the merged guard comes from the still-unchecked input:
	// a later check of that guard proves the joined read, while a check
	// of the checked branch's stale guard proves nothing.
	for v := range a.m {
		if _, ok := b.m[v]; !ok && b.may[v] {
			e := m[v]
			bGuard, bHas := b.mayErr[v]
			if !a.unchecked(v) {
				// The checked side contributes only a safe value, so
				// the merged guard comes from the still-unchecked
				// input, and the message names that guard.
				if bHas && bGuard != (logosEFKey{}) {
					e.errKey = bGuard
					e.name = bGuard.displayName()
				} else {
					e.errKey = logosEFKey{}
				}
			} else if e.errKey == (logosEFKey{}) || !bHas || e.errKey != bGuard {
				// Unchecked on both sides: no single guard proves the
				// joined read when the other input uses a different
				// guard or none.
				e.errKey = logosEFKey{}
			}
			e.err, e.proven = nil, false
			m[v] = e
		}
	}
	for v, eb := range b.m {
		ea, ok := m[v]
		if !ok {
			if a.may[v] {
				aGuard, aHas := a.mayErr[v]
				if !b.unchecked(v) {
					if aHas && aGuard != (logosEFKey{}) {
						eb.errKey = aGuard
						eb.name = aGuard.displayName()
					} else {
						eb.errKey = logosEFKey{}
					}
				} else if eb.errKey == (logosEFKey{}) || !aHas || eb.errKey != aGuard {
					eb.errKey = logosEFKey{}
				}
				eb.err, eb.proven = nil, false
			}
			m[v] = eb
			continue
		}
		if ea.err != eb.err {
			ea.err = nil
		}
		ea.proven = ea.proven && eb.proven
		if ea.errKey != eb.errKey {
			ea.errKey = logosEFKey{}
		}
		m[v] = ea
	}
	var may map[logosEFKey]bool
	if a.may != nil || b.may != nil {
		may = make(map[logosEFKey]bool)
		for v := range a.may {
			may[v] = true
		}
		for v := range b.may {
			may[v] = true
		}
		if len(may) == 0 {
			may = nil
		}
	}
	return &logosEFState{m: m, may: may, mayErr: mayErrJoin(a, b), mayAlt: mayAltJoin(a, b), mayBroke: mayBrokeJoin(a, b), brokeHere: brokeHereJoin(a, b), cleanups: logosEFCleanupJoin(a.cleanups, b.cleanups)}
}

// mayErrJoin keeps a pairing when every live branch agrees on it, and
// keeps one branch's pairing when the other branch holds nothing
// unchecked for the result: a branch with no may mark, no unproven
// entry, and no pairing for the key contributes only a safe value, so
// it cannot invalidate the pairing. A branch with an unpaired or
// differently paired unchecked value still vetoes it, so a check on
// one branch never proves a value the other branch paired elsewhere.
func mayErrJoin(a, b *logosEFState) map[logosEFKey]logosEFKey {
	if len(a.mayErr) == 0 && len(b.mayErr) == 0 {
		return nil
	}
	var out map[logosEFKey]logosEFKey
	keep := func(k logosEFKey, ek logosEFKey) {
		if out == nil {
			out = make(map[logosEFKey]logosEFKey)
		}
		out[k] = ek
	}
	for k, ea := range a.mayErr {
		eb, ok := b.mayErr[k]
		switch {
		case ok && eb == ea:
			keep(k, ea)
		case ok:
			// Disagreeing pairings veto each other, unless only one
			// side still holds an unchecked result: the checked side
			// is safe, so the live side's guard governs alone.
			la, lb := a.unchecked(k), b.unchecked(k)
			switch {
			case la && !lb:
				keep(k, ea)
			case lb && !la:
				keep(k, eb)
			}
		default:
			if !b.unchecked(k) {
				keep(k, ea)
			}
		}
	}
	for k, eb := range b.mayErr {
		if _, ok := a.mayErr[k]; ok {
			continue
		}
		if !a.unchecked(k) {
			keep(k, eb)
		}
	}
	return out
}

// liveGuard returns the guard s still enforces for an unchecked k: a
// pairing counts only while its input still holds an unchecked result
// under it. A checked input contributes only a safe value, so its
// guard can neither prove nor block a later read.
// mayAltJoin keeps the possible guards a mayErrJoin veto hides: when
// branches pair one result with different errors, or one branch pairs
// it while the other holds it unchecked without a pairing, no single
// guard proves a later read. The vetoed guards stay as possibilities
// for invocation-exit projection. Results with a kept single pairing
// hold no set. Sets are stored sorted by guard name for stable state
// comparison.
func mayAltJoin(a, b *logosEFState) map[logosEFKey][]logosEFKey {
	if len(a.mayErr) == 0 && len(b.mayErr) == 0 && len(a.mayAlt) == 0 && len(b.mayAlt) == 0 {
		return nil
	}
	liveGuard := func(s *logosEFState, k logosEFKey) (logosEFKey, bool) {
		if s == nil || !s.unchecked(k) {
			return logosEFKey{}, false
		}
		ek, ok := s.mayErr[k]
		if !ok || ek == (logosEFKey{}) {
			return logosEFKey{}, false
		}
		return ek, true
	}
	// keptSingles holds the keys whose live inputs agree on one guard:
	// mayErrJoin keeps that pairing, so no veto set survives for them.
	// The condition mirrors mayErrJoin exactly: agreement, sole-live
	// input with a named guard, or an unchecked-free other branch.
	keptSingles := make(map[logosEFKey]bool)
	for k, ea := range a.mayErr {
		eb, ok := b.mayErr[k]
		if !ok {
			if !b.unchecked(k) {
				keptSingles[k] = true
			}
			continue
		}
		if eb != ea {
			au, bu := a.unchecked(k), b.unchecked(k)
			if au && !bu && ea != (logosEFKey{}) {
				keptSingles[k] = true
			}
			if bu && !au && eb != (logosEFKey{}) {
				keptSingles[k] = true
			}
			continue
		}
		keptSingles[k] = true
	}
	for k := range b.mayErr {
		if _, ok := a.mayErr[k]; ok {
			continue
		}
		if !a.unchecked(k) {
			keptSingles[k] = true
		}
	}
	var out map[logosEFKey][]logosEFKey
	add := func(k logosEFKey, gs ...logosEFKey) {
		if keptSingles[k] {
			if out != nil {
				delete(out, k)
			}
			return
		}
		have := make(map[logosEFKey]bool)
		var union []logosEFKey
		push := func(g logosEFKey) {
			if g == (logosEFKey{}) || have[g] {
				return
			}
			have[g] = true
			union = append(union, g)
		}
		for _, g := range out[k] {
			push(g)
		}
		for _, g := range a.mayAlt[k] {
			push(g)
		}
		for _, g := range b.mayAlt[k] {
			push(g)
		}
		for _, g := range gs {
			push(g)
		}
		slices.SortFunc(union, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if len(union) == 0 {
			if out != nil {
				delete(out, k)
			}
			return
		}
		if out == nil {
			out = make(map[logosEFKey][]logosEFKey)
		}
		out[k] = union
	}
	for k, ea := range a.mayErr {
		eb, ok := b.mayErr[k]
		switch {
		case ok && eb == ea:
			add(k)
		case ok:
			// Disagreeing pairings veto each other, but only live
			// inputs contribute possible guards: a checked branch
			// holds a safe value, so its guard stays out of the set.
			if g, ok := liveGuard(a, k); ok {
				add(k, g)
			}
			if g, ok := liveGuard(b, k); ok {
				add(k, g)
			}
			add(k)
		default:
			if g, ok := liveGuard(a, k); ok && b.unchecked(k) {
				add(k, g)
			} else {
				add(k)
			}
		}
	}
	for k := range b.mayErr {
		if _, ok := a.mayErr[k]; ok {
			continue
		}
		if g, ok := liveGuard(b, k); ok && a.unchecked(k) {
			add(k, g)
		} else {
			add(k)
		}
	}
	// Vetoes from an earlier join survive where neither branch pairs
	// the result now.
	for k := range a.mayAlt {
		if _, ok := a.mayErr[k]; ok {
			continue
		}
		if _, ok := b.mayErr[k]; ok {
			continue
		}
		add(k)
	}
	for k := range b.mayAlt {
		if _, ok := a.mayErr[k]; ok {
			continue
		}
		if _, ok := b.mayErr[k]; ok {
			continue
		}
		add(k)
	}
	return out
}

// mayBrokeJoin unions the guards broken on a normal or recovered path on
// either side: a break on one path stays broken after the join even when
// the other path skips the write. Sets stay sorted for stable comparison.
func mayBrokeJoin(a, b *logosEFState) map[logosEFKey][]logosEFKey {
	if len(a.mayBroke) == 0 && len(b.mayBroke) == 0 {
		return nil
	}
	var out map[logosEFKey][]logosEFKey
	add := func(k logosEFKey, gs []logosEFKey) {
		merged := append([]logosEFKey(nil), out[k]...)
		for _, g := range gs {
			if !slices.Contains(merged, g) {
				merged = append(merged, g)
			}
		}
		if len(merged) == 0 {
			return
		}
		slices.SortFunc(merged, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if out == nil {
			out = make(map[logosEFKey][]logosEFKey)
		}
		out[k] = merged
	}
	for k, gs := range a.mayBroke {
		add(k, gs)
	}
	for k, gs := range b.mayBroke {
		add(k, gs)
	}
	return out
}

// brokeHereJoin unions the break events established on either path, so a
// break on one path survives the join even when the other path skips the
// write. Events on paths that panic without recovery never reach a join.
func brokeHereJoin(a, b *logosEFState) map[logosEFKey][]logosEFKey {
	if len(a.brokeHere) == 0 && len(b.brokeHere) == 0 {
		return nil
	}
	var out map[logosEFKey][]logosEFKey
	add := func(k logosEFKey, gs []logosEFKey) {
		merged := append([]logosEFKey(nil), out[k]...)
		for _, g := range gs {
			if !slices.Contains(merged, g) {
				merged = append(merged, g)
			}
		}
		if len(merged) == 0 {
			return
		}
		slices.SortFunc(merged, func(x, y logosEFKey) int {
			if x.root.name != y.root.name {
				return strings.Compare(x.root.name, y.root.name)
			}
			return strings.Compare(x.path, y.path)
		})
		if out == nil {
			out = make(map[logosEFKey][]logosEFKey)
		}
		out[k] = merged
	}
	for k, gs := range a.brokeHere {
		add(k, gs)
	}
	for k, gs := range b.brokeHere {
		add(k, gs)
	}
	return out
}

// unchecked reports whether k may hold a value no proof covers: a
// may-reach mark or an unproven entry.
func (s *logosEFState) unchecked(k logosEFKey) bool {
	if s.may[k] {
		return true
	}
	e, ok := s.m[k]
	return ok && !e.proven
}

func logosEFSame(a, b *logosEFState) bool {
	if a == nil || b == nil {
		return a == b
	}
	return maps.Equal(a.m, b.m) && maps.Equal(a.may, b.may) && maps.Equal(a.mayErr, b.mayErr) && logosEFAltSame(a.mayAlt, b.mayAlt) && logosEFAltSame(a.mayBroke, b.mayBroke) && logosEFAltSame(a.brokeHere, b.brokeHere) && logosEFCleanupSame(a.cleanups, b.cleanups)
}

// logosEFAltSame reports whether two vetoed-guard sets hold the same
// guards per result. Sets are stored sorted, so slices compare directly.
func logosEFAltSame(a, b map[logosEFKey][]logosEFKey) bool {
	if len(a) != len(b) {
		return false
	}
	for k, gs := range a {
		bs, ok := b[k]
		if !ok || !slices.Equal(gs, bs) {
			return false
		}
	}
	return true
}

// noteBrokeHere unions guards broken on a live path into the
// per-invocation break set, keeping it separate from the cumulative
// mayBroke history. The caller clones the destination before the first
// addition. Sets stay sorted for stable state comparison.
func noteBrokeHere(dst map[logosEFKey][]logosEFKey, v logosEFKey, gs ...logosEFKey) map[logosEFKey][]logosEFKey {
	merged := append([]logosEFKey(nil), dst[v]...)
	for _, g := range gs {
		if !slices.Contains(merged, g) {
			merged = append(merged, g)
		}
	}
	slices.SortFunc(merged, func(x, y logosEFKey) int {
		if x.root.name != y.root.name {
			return strings.Compare(x.root.name, y.root.name)
		}
		return strings.Compare(x.path, y.path)
	})
	if dst == nil {
		dst = make(map[logosEFKey][]logosEFKey, 1)
	}
	dst[v] = merged
	return dst
}

type logosEFFrame struct {
	label      string
	loop       bool
	brk, cnt   *logosEFState
	scopeDepth int
}

type logosEFCtx struct {
	precise    bool
	scopes     []syntax.Node
	labelNodes map[string]*syntax.LabeledStmt
	labels     map[string]*logosEFState
	frames     []*logosEFFrame
	exit       *logosEFState
	fall       *logosEFState
	changed    bool
}

type logosEFEffects struct {
	inline   bool
	inside   map[*Var]bool
	assigned map[logosEFKey]bool
	created  map[logosEFKey]string
	paired   map[logosEFKey]bool
	may      map[logosEFKey]logosEFKey
	// argMay holds may-reach marks established by function literals
	// passed as arguments to the deferred call: those callbacks run when
	// the deferred body invokes them at exit, after the body, so the
	// callee's exit filter in afterDeferred must not drop them.
	argMay   map[logosEFKey]logosEFKey
	deferred *logosEFEffects
	// panicked collects the pre-panic states of builtin panic calls
	// executed while this summary was on top. A directly invoked
	// literal joins the recovered exits with its ordinary exits;
	// summaries that never inline drop the inventory with the effects.
	panicked []*logosEFState
	// lit names the deferred literal this summary describes, or nil.
	// exit is that literal's exit state. Both are set only while the
	// summary describes exactly one deferred call; merging a second
	// call clears exit, and the consumer falls back to the
	// order-unknown treatment.
	lit  syntax.Node
	exit *logosEFState
}

// writes reports whether the effects wrote a destination that overlaps k.
func (e *logosEFEffects) writes(k logosEFKey) bool {
	for w := range e.assigned {
		if k.overlaps(w) {
			return true
		}
	}
	for w := range e.created {
		if k.overlaps(w) {
			return true
		}
	}
	for w := range e.may {
		if k.overlaps(w) {
			return true
		}
	}
	return false
}

// overlaps reports whether a write to w can change the value stored in k.
func (k logosEFKey) overlaps(w logosEFKey) bool {
	return k.root == w.root && (logosEFPathUnder(k.path, w.path) || logosEFPathUnder(w.path, k.path))
}

type logosEFPass struct {
	check       *Checker
	body        *syntax.BlockStmt
	seen        map[syntax.Pos]bool
	spines      map[syntax.Pos]bool
	ctx         *logosEFCtx
	eff         *logosEFEffects
	assigns     map[logosEFKey][]syntax.Expr
	addr        map[*Var]bool
	initialized map[*Var]bool
	declared    map[*Var]bool
	tracked     map[logosEFKey]string
	storeErr    map[logosEFKey][]*Var
	storeErrKey map[logosEFKey][]logosEFKey
	sliced      map[logosEFKey]bool
	storePos    map[logosEFKey][]syntax.Pos
	writeSrc    map[logosEFKey][]syntax.Node
	pairSrc     map[logosEFKey][]syntax.Node
	inLoop      map[logosEFKey]bool
	loopFresh   map[*syntax.ForStmt]map[*Var]bool
	loopMaybe   map[*syntax.ForStmt]map[*Var]bool
	loopTuple   map[*syntax.ForStmt]map[logosEFKey]bool
	reenter     map[*syntax.ForStmt]bool
	runsOnce    map[*syntax.ForStmt]bool
	// litParents records the direct parent of every node in the analyzed
	// body, built lazily when cleanup mode meets an escaping position.
	litParents map[syntax.Node]syntax.Node
	loopDepth  int
	// activeCb maps a deferred body's callback parameters to their stashed
	// arguments while runCleanup analyzes that body. A call to a mapped
	// parameter runs the stashed callbacks at that point in the flow, so a
	// later unconditional reset dominates the callbacks' stores. A variadic
	// parameter maps to every stashed argument past its position.
	activeCb map[*Var][]syntax.Node
	// invalidCb maps the parameters whose binding dropped (escaped or
	// reassigned) to their stashed arguments while runCleanup analyzes
	// that body. Any read of a mapped parameter is an escape: each
	// callback runs with the flow state at that point and its exit joins
	// as may-run. Joining instead of sequencing never propagates a
	// callback panic, so a reassigned parameter never inherits
	// nonreturning from the registration-time callback. A nil exit (a
	// callback that never returns) joins as no change.
	invalidCb map[*Var][]syntax.Node
	// invalidSeen records which dropped parameters the flow visited while
	// runCleanup analyzes the body. The body-exit fallback only covers
	// parameters the flow never visited.
	invalidSeen   map[*Var]bool
	inCleanup     int
	carve         map[syntax.Node]*logosEFState
	litLoops      map[syntax.Node]map[*syntax.ForStmt]bool
	trackedByRoot map[*Var][]logosEFKey
	results       map[*Var]bool
}

func (check *Checker) logosErrorFirst(body *syntax.BlockStmt) {
	if !check.conf.Logos || body == nil || check.Uses == nil || check.Defs == nil {
		return
	}
	p := &logosEFPass{check: check, body: body, seen: make(map[syntax.Pos]bool)}
	if len(check.logosEFResults) > 0 {
		p.results = make(map[*Var]bool, len(check.logosEFResults))
		for _, v := range check.logosEFResults {
			p.results[v] = true
		}
	}
	if p.hasTuple() {
		p.run(body, &logosEFState{})
	}
}

func (p *logosEFPass) hasTuple() bool {
	found := false
	syntax.Inspect(p.body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.AssignStmt:
			if n.Rhs != nil {
				lhs := syntax.UnpackListExpr(n.Lhs)
				errV, _ := p.tuple(lhs, n.Rhs)
				found = found || errV != nil
				if errV == nil {
					if rhs := syntax.UnpackListExpr(n.Rhs); len(rhs) == 1 {
						found = found || p.errCallShape(lhs, rhs[0])
					}
				}
			}
		case *syntax.VarDecl:
			if n.Values != nil {
				lhs := logosEFNames(n)
				errV, _ := p.tuple(lhs, n.Values)
				found = found || errV != nil
				if errV == nil {
					if rhs := syntax.UnpackListExpr(n.Values); len(rhs) == 1 {
						found = found || p.errCallShape(lhs, rhs[0])
					}
				}
			}
		}
		return !found
	})
	return found
}

func logosEFNames(d *syntax.VarDecl) []syntax.Expr {
	lhs := make([]syntax.Expr, len(d.NameList))
	for i, name := range d.NameList {
		lhs[i] = name
	}
	return lhs
}

func (p *logosEFPass) run(body *syntax.BlockStmt, in *logosEFState) *logosEFState {
	if in == nil {
		return nil
	}
	saved := p.ctx
	outerCleanups := in.cleanups
	in = in.withCleanups(nil)
	ctx := &logosEFCtx{labels: make(map[string]*logosEFState), labelNodes: make(map[string]*syntax.LabeledStmt)}
	ctx.precise = p.eff != nil && p.eff.inline
	syntax.Inspect(body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.LabeledStmt:
			ctx.labelNodes[n.Label.Value] = n
		}
		return true
	})
	p.ctx = ctx
	var end *logosEFState
	for {
		ctx.frames, ctx.exit, ctx.fall, ctx.changed = nil, nil, nil, false
		fallState := p.stmt(body, in)
		fallState = p.finishCleanups(fallState, func(call logosEFDeferredCall) bool { return call.scope == nil })
		end = logosEFJoin(fallState, ctx.exit)
		if !ctx.changed {
			break
		}
	}
	p.ctx = saved
	return end.withCleanups(outerCleanups)
}

func (p *logosEFPass) varOf(e syntax.Expr) *Var {
	id, ok := syntax.Unparen(e).(*syntax.Name)
	if !ok || id.Value == "_" {
		return nil
	}
	obj := p.check.Defs[id]
	if obj == nil {
		obj = p.check.Uses[id]
	}
	v, _ := obj.(*Var)
	return v
}

func (p *logosEFPass) addressRoot(e syntax.Expr) *Var {
	switch e := syntax.Unparen(e).(type) {
	case *syntax.SelectorExpr:
		if sel := p.check.Selections[e]; sel != nil && sel.Kind() == FieldVal && !sel.Indirect() {
			return p.addressRoot(e.X)
		}
	case *syntax.IndexExpr:
		if typ, _, ok := p.check.logosChecked(e.X); ok {
			for _, u := range typeset(typ) {
				if _, ok := u.(*Array); ok {
					return p.addressRoot(e.X)
				}
			}
		}
	default:
		return p.varOf(e)
	}
	return nil
}

func (p *logosEFPass) errVar(e syntax.Expr) *Var {
	v := p.varOf(e)
	if v == nil || v.typ == nil || !Identical(v.typ, universeError) {
		return nil
	}
	return v
}

func (p *logosEFPass) isNil(e syntax.Expr) bool {
	id, ok := e.(*syntax.Name)
	if !ok {
		return false
	}
	_, isNil := p.check.Uses[id].(*Nil)
	return isNil
}

func (p *logosEFPass) nilTest(op *syntax.Operation) (errV *Var, isNeq bool) {
	if op.Y == nil || (op.Op != syntax.Eql && op.Op != syntax.Neq) {
		return nil, false
	}
	x, y := syntax.Unparen(op.X), syntax.Unparen(op.Y)
	switch {
	case p.isNil(y):
		errV = p.errVar(x)
	case p.isNil(x):
		errV = p.errVar(y)
	}
	return errV, op.Op == syntax.Neq
}

// nilTestFieldKey names the trackable destination a nil comparison tests
// when the tested side is not a plain error variable: a field or element
// path whose nil proof drops the may-reach marks of the results stored
// under it.
func (p *logosEFPass) nilTestFieldKey(op *syntax.Operation) (logosEFKey, bool) {
	if op.Y == nil || (op.Op != syntax.Eql && op.Op != syntax.Neq) {
		return logosEFKey{}, false
	}
	x, y := syntax.Unparen(op.X), syntax.Unparen(op.Y)
	var tested syntax.Expr
	switch {
	case p.isNil(y):
		tested = x
	case p.isNil(x):
		tested = y
	default:
		return logosEFKey{}, false
	}
	if p.varOf(tested) != nil {
		return logosEFKey{}, false
	}
	return p.destKey(tested)
}

func (p *logosEFPass) tuple(lhs []syntax.Expr, rhs syntax.Expr) (errV *Var, keys []logosEFKey) {
	call, ok := syntax.Unparen(rhs).(*syntax.CallExpr)
	if !ok || len(lhs) < 2 {
		return nil, nil
	}
	typ, _, ok := p.check.logosChecked(call)
	tup, isTuple := typ.(*Tuple)
	if !ok || !isTuple || tup.Len() != len(lhs) || !Identical(tup.At(tup.Len()-1).typ, universeError) {
		return nil, nil
	}
	if !p.calleeInLgo(call.Fun) {
		return nil, nil
	}
	errV = p.errVar(lhs[len(lhs)-1])
	if errV == nil {
		return nil, nil
	}
	errKey := logosEFKey{root: errV}
	for _, e := range lhs[:len(lhs)-1] {
		if k, ok := p.destKey(e); ok && k != errKey {
			keys = append(keys, k)
		}
	}
	return errV, keys
}

// errCallShape reports whether lhs, rhs is a multi-assignment from a call
// whose result shape matches the LoGOs trailing-error convention: the
// tuple has exactly len(lhs) elements, the last one is an error type, and
// the callee is in LoGOs code. Go-contract calls and calls whose result
// does not pair a trailing error keep no nil-error store, because their
// last destination is not an error check.
func (p *logosEFPass) errCallShape(lhs []syntax.Expr, rhs syntax.Expr) bool {
	call, ok := syntax.Unparen(rhs).(*syntax.CallExpr)
	if !ok || len(lhs) < 2 || !p.calleeInLgo(call.Fun) {
		return false
	}
	typ, _, ok := p.check.logosChecked(call)
	tup, isTuple := typ.(*Tuple)
	return ok && isTuple && tup.Len() == len(lhs) && Identical(tup.At(tup.Len()-1).typ, universeError)
}

func (p *logosEFPass) staticFunc(e syntax.Expr) *Func {
	switch e := syntax.Unparen(e).(type) {
	case *syntax.Name:
		fn, _ := p.check.Uses[e].(*Func)
		return fn
	case *syntax.SelectorExpr:
		if sel := p.check.Selections[e]; sel != nil {
			fn, _ := sel.Obj().(*Func)
			return fn
		}
		fn, _ := p.check.Uses[e.Sel].(*Func)
		return fn
	case *syntax.IndexExpr:
		return p.staticFunc(e.X)
	}
	return nil
}

func (p *logosEFPass) calleeInLgo(fun syntax.Expr) bool {
	if fn := p.staticFunc(fun); fn != nil {
		return p.check.logosFuncInLgo(fn)
	}
	id, ok := syntax.Unparen(fun).(*syntax.Name)
	if !ok {
		return true
	}
	v, _ := p.check.Uses[id].(*Var)
	if origin := p.sole(v); origin != nil {
		if fn := p.staticFunc(origin); fn != nil {
			return p.check.logosFuncInLgo(fn)
		}
	}
	// A body-local variable rebound across several Go-only origins is
	// still a Go call: every write is recorded and resolves to a Go
	// declaration, so the call keeps the Go contract. Unknown, aliased,
	// or mixed origins stay conservative.
	return !p.allGoOrigins(v)
}

func (p *logosEFPass) sole(v *Var) syntax.Expr {
	if v == nil {
		return nil
	}
	if p.assigns == nil {
		p.collectAssigns()
	}
	// A parameter, package variable, or captured outer variable carries
	// an incoming value the body inventory never sees, so its recorded
	// assignments cannot name the call's origin. Only a variable the
	// body declares starts from a recorded origin.
	if !p.declared[v] {
		return nil
	}
	if exprs := p.assigns[logosEFKey{root: v}]; len(exprs) == 1 && !p.addr[v] {
		return exprs[0]
	}
	return nil
}

// allGoOrigins reports whether v is declared in this body and every
// recorded assignment of v statically resolves to a Go declaration, so
// a call through a rebound variable keeps the Go contract. A variable
// declared elsewhere carries an incoming value the inventory never
// sees. A missing inventory, an address-taken variable, an unresolvable
// or varying origin, and any LoGOs origin all answer false: a write
// through the address never reaches the inventory.
func (p *logosEFPass) allGoOrigins(v *Var) bool {
	if v == nil {
		return false
	}
	if p.assigns == nil {
		p.collectAssigns()
	}
	if !p.declared[v] {
		return false
	}
	if p.addr[v] {
		return false
	}
	exprs, ok := p.assigns[logosEFKey{root: v}]
	if !ok || len(exprs) == 0 {
		return false
	}
	for _, r := range exprs {
		if r == nil {
			return false
		}
		fn := p.staticFunc(r)
		if fn == nil || p.check.logosFuncInLgo(fn) {
			return false
		}
	}
	return true
}

func (p *logosEFPass) collectAssigns() {
	p.assigns = make(map[logosEFKey][]syntax.Expr)
	p.addr = make(map[*Var]bool)
	p.initialized = make(map[*Var]bool)
	p.declared = make(map[*Var]bool)
	p.tracked = make(map[logosEFKey]string)
	p.storeErr = make(map[logosEFKey][]*Var)
	p.storeErrKey = make(map[logosEFKey][]logosEFKey)
	p.sliced = make(map[logosEFKey]bool)
	p.storePos = make(map[logosEFKey][]syntax.Pos)
	p.writeSrc = make(map[logosEFKey][]syntax.Node)
	p.pairSrc = make(map[logosEFKey][]syntax.Node)
	p.inLoop = make(map[logosEFKey]bool)
	p.loopFresh = make(map[*syntax.ForStmt]map[*Var]bool)
	p.loopMaybe = make(map[*syntax.ForStmt]map[*Var]bool)
	p.loopTuple = make(map[*syntax.ForStmt]map[logosEFKey]bool)
	p.reenter = make(map[*syntax.ForStmt]bool)
	mark := func(src syntax.Node, lhs []syntax.Expr, rhs syntax.Expr) {
		errV, keys := p.tuple(lhs, rhs)
		if errV == nil {
			// A LoGOs call whose trailing error is discarded still writes
			// the destination: record the store without an error identity
			// so deferred captures know the value can be overwritten.
			// Calls that do not return a trailing error, and Go-contract
			// calls, need no check and record nothing.
			if p.errCallShape(lhs, rhs) {
				errName := "its error"
				var errKey logosEFKey
				if k, ok := p.destKey(lhs[len(lhs)-1]); ok {
					errName = k.displayName()
					errKey = k
				}
				for _, e := range lhs[:len(lhs)-1] {
					if k, ok := p.destKey(e); ok {
						if _, ok := p.tracked[k]; !ok {
							p.tracked[k] = errName
						}
						p.storePos[k] = append(p.storePos[k], e.Pos())
						p.storeErr[k] = append(p.storeErr[k], nil)
						p.storeErrKey[k] = append(p.storeErrKey[k], errKey)
						p.pairSrc[k] = append(p.pairSrc[k], src)
					}
				}
			}
			return
		}
		for _, k := range keys {
			if _, ok := p.tracked[k]; !ok {
				p.tracked[k] = errV.name
			}
			p.storePos[k] = append(p.storePos[k], p.logosEFDestPos(lhs, k))
			p.storeErr[k] = append(p.storeErr[k], errV)
			p.storeErrKey[k] = append(p.storeErrKey[k], logosEFKey{})
			p.pairSrc[k] = append(p.pairSrc[k], src)
		}
	}
	note := func(src syntax.Node, lhs []syntax.Expr, rhs []syntax.Expr, plain bool) {
		for i, l := range lhs {
			var r syntax.Expr
			if plain && len(lhs) == len(rhs) {
				r = rhs[i]
			}
			k, ok := p.destKey(l)
			if !ok {
				continue
			}
			p.assigns[k] = append(p.assigns[k], r)
			p.writeSrc[k] = append(p.writeSrc[k], src)
			if id, isName := syntax.Unparen(l).(*syntax.Name); isName && p.check.Defs[id] == k.root {
				p.initialized[k.root] = true
				p.declared[k.root] = true
			}
		}
	}
	syntax.Inspect(p.body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.AssignStmt:
			lhs := syntax.UnpackListExpr(n.Lhs)
			rhs := syntax.UnpackListExpr(n.Rhs)
			note(n, lhs, rhs, n.Op == 0 || n.Op == syntax.Def)
		case *syntax.VarDecl:
			if n.Values != nil {
				names := logosEFNames(n)
				note(n, names, syntax.UnpackListExpr(n.Values), true)
				break
			}
			// A declaration without values declares the names in this
			// body, which the Go-origin proof needs for `var f T`
			// followed by `f = g`. It stores nothing, so a later
			// assignment stays a store besides the declaration and the
			// result never counts as initialized at its declaration.
			for _, id := range n.NameList {
				if v, _ := p.check.Defs[id].(*Var); v != nil {
					p.declared[v] = true
				}
			}
		case *syntax.RangeClause:
			note(n, syntax.UnpackListExpr(n.Lhs), nil, false)
		case *syntax.SliceExpr:
			if k, ok := p.rawKey(n.X); ok {
				p.sliced[k] = true
			}
		case *syntax.Operation:
			if n.Op == syntax.And && n.Y == nil {
				if v := p.addressRoot(n.X); v != nil {
					p.addr[v] = true
				}
			}
		case *syntax.SelectorExpr:
			sel := p.check.Selections[n]
			if sel == nil || sel.Kind() != MethodVal || sel.Indirect() {
				break
			}
			if sel.Obj().(*Func).hasPtrRecv() {
				if v := p.addressRoot(n.X); v != nil {
					p.addr[v] = true
				}
			}
		}
		return true
	})
	// Classify tuple stores only after the assignment inventory is
	// complete: a call through a variable reassigned later in the body
	// (for example parse := strconv.Atoi then parse = parseLogos) must
	// see every assignment before its callee is resolved, or an in-loop
	// LoGOs store is mistaken for a Go call and its error pairing lost.
	syntax.Inspect(p.body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.AssignStmt:
			if (n.Op == 0 || n.Op == syntax.Def) && len(syntax.UnpackListExpr(n.Rhs)) == 1 {
				mark(n, syntax.UnpackListExpr(n.Lhs), syntax.UnpackListExpr(n.Rhs)[0])
			}
		case *syntax.VarDecl:
			if n.Values != nil {
				mark(n, logosEFNames(n), n.Values)
			}
		}
		return true
	})
	syntax.Inspect(p.body, func(n syntax.Node) bool {
		f, ok := n.(*syntax.ForStmt)
		if !ok {
			return true
		}
		fresh := p.defsIn(f.Body)
		// maybe is the possibly-fresh set. Under GOCOMPILEDEBUG=loopvarhash a
		// clause variable can stay shared even when loopDistinctVars holds,
		// so the deferred-proof unpairing assumes freshness from
		// loopDistinctVars alone while the carry checks below require the
		// certain loopVarsFresh.
		maybe := p.defsIn(f.Body)
		// Under Go 1.22 loop-var semantics a variable a := range clause or
		// a three-clause init declares gets a new instance each iteration;
		// under earlier semantics it is one shared instance, so a deferred
		// literal can observe a later iteration's store.
		distinct := p.loopDistinctVars(f)
		certain := p.loopVarsFresh(f)
		if rc, ok := f.Init.(*syntax.RangeClause); ok {
			for v := range p.defsIn(rc) {
				if distinct {
					maybe[v] = true
				}
				if certain {
					fresh[v] = true
				}
			}
		} else if f.Init != nil {
			for v := range p.defsIn(f.Init) {
				if distinct {
					maybe[v] = true
				}
				if certain {
					fresh[v] = true
				}
			}
		}
		if f.Post != nil {
			for v := range p.defsIn(f.Post) {
				fresh[v] = true
				maybe[v] = true
			}
		}
		p.loopFresh[f] = fresh
		p.loopMaybe[f] = maybe
		tuple := p.loopTuple[f]
		if tuple == nil {
			tuple = make(map[logosEFKey]bool)
			p.loopTuple[f] = tuple
		}
		note := func(l syntax.Expr) {
			k, ok := p.destKey(l)
			if !ok || fresh[k.root] {
				return
			}
			p.inLoop[k] = true
		}
		markLoop := func(m syntax.Node) bool {
			switch m := m.(type) {
			case *syntax.AssignStmt:
				lhs := syntax.UnpackListExpr(m.Lhs)
				for _, l := range lhs {
					note(l)
				}
				if (m.Op == 0 || m.Op == syntax.Def) && len(syntax.UnpackListExpr(m.Rhs)) == 1 {
					rhs := syntax.UnpackListExpr(m.Rhs)[0]
					if _, keys := p.tuple(lhs, rhs); keys != nil {
						for _, k := range keys {
							tuple[k] = true
						}
					} else if p.errCallShape(lhs, rhs) {
						for _, e := range lhs[:len(lhs)-1] {
							if k, ok := p.destKey(e); ok {
								tuple[k] = true
							}
						}
					}
				}
			case *syntax.VarDecl:
				if m.Values != nil {
					names := logosEFNames(m)
					for _, l := range names {
						note(l)
					}
					if _, keys := p.tuple(names, m.Values); keys != nil {
						for _, k := range keys {
							tuple[k] = true
						}
					} else if p.errCallShape(names, m.Values) {
						for _, e := range names[:len(names)-1] {
							if k, ok := p.destKey(e); ok {
								tuple[k] = true
							}
						}
					}
				}
			case *syntax.RangeClause:
				if m.Lhs != nil {
					for _, l := range syntax.UnpackListExpr(m.Lhs) {
						note(l)
					}
				}
			}
			return true
		}
		syntax.Inspect(f.Body, markLoop)
		if f.Post != nil {
			syntax.Inspect(f.Post, markLoop)
		}
		return true
	})
	p.trackedByRoot = make(map[*Var][]logosEFKey)
	for k := range p.tracked {
		p.trackedByRoot[k.root] = append(p.trackedByRoot[k.root], k)
	}
	// A backward goto re-enters a loop when its target sits at or before
	// the loop (the jump runs the whole loop again) or inside the loop
	// body (the jump re-runs part of the body, recreating a loop-local
	// error and rewriting a shared result). A label placed at or before a
	// loop reaches it on the way forward.
	labels := make(map[string]syntax.Stmt)
	var gotos []*syntax.BranchStmt
	syntax.Inspect(p.body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.LabeledStmt:
			labels[n.Label.Value] = n.Stmt
		case *syntax.BranchStmt:
			if n.Tok == syntax.Goto && n.Label != nil {
				gotos = append(gotos, n)
			}
		}
		return true
	})
	for _, g := range gotos {
		ls := labels[g.Label.Value]
		if ls == nil || g.Pos().Cmp(ls.Pos()) < 0 {
			continue
		}
		for f := range p.loopFresh {
			if g.Pos().Cmp(f.Pos()) < 0 {
				// A goto before the loop cannot run it again.
				continue
			}
			if ls.Pos().Cmp(f.Pos()) <= 0 || inSubtree(f, ls) {
				p.reenter[f] = true
			}
		}
	}
}

// A logosEFCand is an unproven entry eligible for one diagnostic.
type logosEFCand struct {
	key logosEFKey
	ent logosEFEntry
}

// logosEFCands collects the unproven entries rooted at v in deterministic
// order: by creation position, then by destination path, then by root name.
// Map iteration order must never choose the reported result.
func logosEFCands(st *logosEFState, v *Var) []logosEFCand {
	var cands []logosEFCand
	for key, e := range st.m {
		if key.root != v || e.proven {
			continue
		}
		cands = append(cands, logosEFCand{key, e})
	}
	slices.SortFunc(cands, func(a, b logosEFCand) int {
		if c := a.ent.pos.Cmp(b.ent.pos); c != 0 {
			return c
		}
		if a.key.path != b.key.path {
			if a.key.path < b.key.path {
				return -1
			}
			return 1
		}
		if a.key.root.name != b.key.root.name {
			if a.key.root.name < b.key.root.name {
				return -1
			}
			return 1
		}
		return 0
	})
	return cands
}

// mayGuardName names the guard a cleanup read must check for a may-marked
// k: the live pairing when the latest store named one, else the tracked
// error name, else a generic error. It mirrors the entry names
// seedCleanupReads materializes for the same marks.
func (p *logosEFPass) mayGuardName(st *logosEFState, k logosEFKey) string {
	if ek := st.mayErr[k]; ek != (logosEFKey{}) {
		return ek.displayName()
	}
	if n, ok := p.tracked[k]; ok {
		return n
	}
	return "its error"
}

// logosEFDestPos reports the source position of the destination naming k.
func (p *logosEFPass) logosEFDestPos(lhs []syntax.Expr, k logosEFKey) syntax.Pos {
	for _, e := range lhs {
		if kk, ok := p.destKey(e); ok && kk == k {
			return e.Pos()
		}
	}
	return nopos
}

func (p *logosEFPass) read(n *syntax.Name, st *logosEFState) {
	v, _ := p.check.Uses[n].(*Var)
	if v == nil {
		return
	}
	k := logosEFKey{root: v}
	if e, ok := st.m[k]; ok {
		if e.proven || p.seen[n.Pos()] {
			return
		}
		p.seen[n.Pos()] = true
		p.check.errorf(n, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, k.displayName(), e.name, k.displayName(), e.name)
		return
	}
	if p.inCleanup > 0 && st.may[k] {
		if p.seen[n.Pos()] {
			return
		}
		p.seen[n.Pos()] = true
		name := p.mayGuardName(st, k)
		p.check.errorf(n, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, k.displayName(), name, k.displayName(), name)
		return
	}
	// A whole-value read loads every result stored inside the value, so it
	// fails while any nested destination is still unproven. A name that is
	// the root of a selector or index spine is not a whole-value read; the
	// spine's own check names the element.
	if p.spines[n.Pos()] {
		return
	}
	cands := logosEFCands(st, v)
	if len(cands) == 0 && p.inCleanup > 0 {
		for key := range st.may {
			if key.root != v || key.path == "" {
				continue
			}
			cands = append(cands, logosEFCand{key: key, ent: logosEFEntry{name: p.mayGuardName(st, key)}})
		}
		slices.SortFunc(cands, func(a, b logosEFCand) int {
			if a.key.path != b.key.path {
				return strings.Compare(a.key.path, b.key.path)
			}
			return strings.Compare(a.key.root.name, b.key.root.name)
		})
	}
	if len(cands) == 0 {
		return
	}
	if p.seen[n.Pos()] {
		return
	}
	p.seen[n.Pos()] = true
	first := cands[0]
	p.check.errorf(n, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, first.key.displayName(), first.ent.name, first.key.displayName(), first.ent.name)
}

// rawKey decomposes a trackable destination: a plain name, or a chain of
// direct value-struct fields and constant array indices rooted at a plain
// name. Pointer dereferences, promoted fields, slices, maps, and
// non-constant indices denote memory this pass cannot follow without
// aliasing guesses, and return ok false.
func (p *logosEFPass) rawKey(e syntax.Expr) (logosEFKey, bool) {
	var rev []string
	for {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.SelectorExpr:
			sel := p.check.Selections[x]
			if sel == nil || sel.Kind() != FieldVal || sel.Indirect() || len(sel.Index()) != 1 {
				return logosEFKey{}, false
			}
			rev = append(rev, "."+x.Sel.Value)
			e = x.X
		case *syntax.IndexExpr:
			n, ok := p.constArrayIndex(x)
			if !ok {
				return logosEFKey{}, false
			}
			rev = append(rev, "["+strconv.FormatInt(n, 10)+"]")
			e = x.X
		default:
			v := p.varOf(e)
			if v == nil {
				return logosEFKey{}, false
			}
			slices.Reverse(rev)
			return logosEFKey{root: v, path: strings.Join(rev, "")}, true
		}
	}
}

// constArrayIndex reports the canonical value of a constant array index:
// the checked constant, not the source spelling, so a named constant, a
// hexadecimal literal, and an octal literal name the same slot as the
// decimal form the checker validated.
func (p *logosEFPass) constArrayIndex(x *syntax.IndexExpr) (int64, bool) {
	_, val, ok := p.check.logosChecked(x.Index)
	// Only an integer constant can name an array slot. Any other index, such
	// as a string map key, a variable, or a tuple element access, is not a
	// constant the checker can place, so it stays untracked. There is no
	// integer to read in that case: handing a non-Int value to
	// constant.Int64Val panics.
	if !ok || val == nil || val.Kind() != constant.Int {
		return 0, false
	}
	n, ok := constant.Int64Val(val)
	if !ok || n < 0 {
		return 0, false
	}
	typ, _, ok := p.check.logosChecked(x.X)
	if !ok {
		return 0, false
	}
	for _, u := range typeset(typ) {
		if _, ok := u.(*Array); ok {
			return n, true
		}
	}
	return 0, false
}

func (p *logosEFPass) arrayBase(e syntax.Expr) bool {
	typ, _, ok := p.check.logosChecked(e)
	if !ok {
		return false
	}
	found := false
	for _, u := range typeset(typ) {
		if _, ok := u.(*Array); !ok {
			return false
		}
		found = true
	}
	return found
}

func (p *logosEFPass) valueSpine(e syntax.Expr) bool {
	for {
		switch x := syntax.Unparen(e).(type) {
		case *syntax.SelectorExpr:
			sel := p.check.Selections[x]
			if sel == nil || sel.Kind() != FieldVal || sel.Indirect() {
				return false
			}
			e = x.X
		case *syntax.IndexExpr:
			if _, ok := p.constArrayIndex(x); !ok {
				return false
			}
			e = x.X
		default:
			return p.varOf(e) != nil
		}
	}
}

// spineRoot names the plain variable a trackable spine is rooted at, or nil
// when the spine grows out of a call, a dereference, or another value this
// pass cannot name.
func spineRoot(x syntax.Expr) *syntax.Name {
	for {
		switch t := syntax.Unparen(x).(type) {
		case *syntax.SelectorExpr:
			x = t.X
		case *syntax.IndexExpr:
			x = t.X
		default:
			id, _ := syntax.Unparen(x).(*syntax.Name)
			return id
		}
	}
}

// trackable reports whether a destination can hold tracked state: the
// root's address is never taken in this body, and nothing that contains
// the destination is ever sliced, because writes through such a pointer
// or slice alias are invisible here and would leave a stale entry.
func (p *logosEFPass) trackable(k logosEFKey) bool {
	if p.addr == nil {
		p.collectAssigns()
	}
	if p.addr[k.root] {
		return false
	}
	for s := range p.sliced {
		if s.root == k.root && logosEFPathUnder(k.path, s.path) {
			return false
		}
	}
	return true
}

// destKey names any assignment destination: a plain variable or a rawKey
// path.
func (p *logosEFPass) destKey(e syntax.Expr) (logosEFKey, bool) {
	if v := p.varOf(e); v != nil {
		return logosEFKey{root: v}, true
	}
	return p.rawKey(e)
}

// addrKey names the destination an argument exposes by address: &x names
// x itself. Only direct address-taking counts; anything the callee
// reaches through other means stays untracked as before.
func (p *logosEFPass) addrKey(e syntax.Expr) (logosEFKey, bool) {
	op, ok := syntax.Unparen(e).(*syntax.Operation)
	if !ok || op.Op != syntax.And || op.Y != nil {
		return logosEFKey{}, false
	}
	return p.destKey(op.X)
}

// breakAddrArgs invalidates the error pairings guarded by destinations
// whose address an opaque call receives: the callee may clear the guard
// through the pointer after the pairing was established. A directly
// invoked function literal is modelled precisely, so its own body
// accounts for writes through its parameters instead.
func (p *logosEFPass) breakAddrArgs(x *syntax.CallExpr, st *logosEFState) *logosEFState {
	top := true
	var keys []logosEFKey
	seen := make(map[logosEFKey]bool)
	syntax.Inspect(x, func(n syntax.Node) bool {
		c, ok := n.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if top {
			top = false
			if lit, ok := syntax.Unparen(c.Fun).(*syntax.FuncLit); ok && lit.Body != nil {
				return true
			}
		}
		for _, arg := range c.ArgList {
			if k, ok := p.addrKey(arg); ok && !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
		return true
	})
	for _, k := range keys {
		st = st.breakGuard(k)
		p.noteAssigned(k)
	}
	return st
}

func (p *logosEFPass) markSpine(x syntax.Expr) {
	if p.spines == nil {
		p.spines = make(map[syntax.Pos]bool)
	}
	for d := x; ; {
		var nx syntax.Expr
		switch t := syntax.Unparen(d).(type) {
		case *syntax.SelectorExpr:
			nx = t.X
		case *syntax.IndexExpr:
			nx = t.X
		default:
			nx = nil
		}
		if nx == nil {
			break
		}
		if _, ok := syntax.Unparen(nx).(*syntax.SelectorExpr); ok {
			p.spines[nx.Pos()] = true
			p.spines[syntax.Unparen(nx).Pos()] = true
		} else if _, ok := syntax.Unparen(nx).(*syntax.IndexExpr); ok {
			p.spines[nx.Pos()] = true
			p.spines[syntax.Unparen(nx).Pos()] = true
		}
		d = nx
	}
	if id := spineRoot(x); id != nil {
		p.spines[id.Pos()] = true
	}
}

func (p *logosEFPass) readWholeRoot(x syntax.Expr, st *logosEFState) {
	id := spineRoot(x)
	if id == nil {
		return
	}
	v, _ := p.check.Uses[id].(*Var)
	if v == nil {
		return
	}
	e, found := st.m[logosEFKey{root: v}]
	if !found || e.proven || p.seen[id.Pos()] {
		return
	}
	p.seen[id.Pos()] = true
	p.check.errorf(id, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, v.name, e.name, v.name, e.name)
}

func (p *logosEFPass) promotedStep(cur Type, i int) (string, Type, bool) {
	name := ""
	var next Type
	for _, u := range typeset(cur) {
		st, ok := u.(*Struct)
		if !ok || i < 0 || i >= st.NumFields() {
			return "", nil, false
		}
		f := st.Field(i)
		if name == "" {
			name = f.name
			next = f.typ
		} else if f.name != name || !Identical(f.typ, next) {
			return "", nil, false
		}
	}
	if name == "" {
		return "", nil, false
	}
	return "." + name, next, true
}

func (p *logosEFPass) promotedKey(x syntax.Expr) (logosEFKey, bool) {
	var rev []string
	multi := false
	for {
		if ix, isIx := syntax.Unparen(x).(*syntax.IndexExpr); isIx {
			n, ok := p.constArrayIndex(ix)
			if !ok {
				return logosEFKey{}, false
			}
			rev = append(rev, "["+strconv.FormatInt(n, 10)+"]")
			x = ix.X
			continue
		}
		sel, isSel := syntax.Unparen(x).(*syntax.SelectorExpr)
		if !isSel {
			break
		}
		s := p.check.Selections[sel]
		if s == nil || s.Kind() != FieldVal || s.Indirect() {
			return logosEFKey{}, false
		}
		if len(s.Index()) == 1 {
			rev = append(rev, "."+sel.Sel.Value)
			x = sel.X
			continue
		}
		bt, _, ok := p.check.logosChecked(sel.X)
		if !ok {
			return logosEFKey{}, false
		}
		base := len(rev)
		for _, i := range s.Index() {
			var seg string
			seg, bt, ok = p.promotedStep(bt, i)
			if !ok {
				return logosEFKey{}, false
			}
			rev = append(rev, seg)
		}
		slices.Reverse(rev[base:])
		multi = true
		x = sel.X
	}
	if !multi {
		return logosEFKey{}, false
	}
	v := p.varOf(x)
	if v == nil {
		return logosEFKey{}, false
	}
	slices.Reverse(rev)
	return logosEFKey{root: v, path: strings.Join(rev, "")}, true
}

func (p *logosEFPass) reportPromoted(x syntax.Expr, k logosEFKey, st *logosEFState) bool {
	at, pos := x, x.Pos()
	if sel, isSel := x.(*syntax.SelectorExpr); isSel {
		at, pos = sel.Sel, sel.Sel.Pos()
	}
	pres := logosEFPathPrefixes(k.path)
	keys := make([]logosEFKey, 0, len(pres)+2)
	keys = append(keys, k)
	for i := len(pres) - 1; i >= 0; i-- {
		keys = append(keys, logosEFKey{root: k.root, path: pres[i]})
	}
	keys = append(keys, logosEFKey{root: k.root})
	for _, ck := range keys {
		e, found := st.m[ck]
		if !found || e.proven {
			continue
		}
		if p.seen[pos] {
			return true
		}
		p.seen[pos] = true
		if id := spineRoot(x); id != nil {
			p.seen[id.Pos()] = true
		}
		p.check.errorf(at, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, ck.displayName(), e.name, ck.displayName(), e.name)
		return true
	}
	// A promoted read loads the whole embedded value, so it also fails while
	// any tracked destination nested under the read path is unproven.
	var cands []logosEFCand
	for _, c := range logosEFCands(st, k.root) {
		if c.key == k || !logosEFPathUnder(c.key.path, k.path) {
			continue
		}
		cands = append(cands, c)
	}
	if len(cands) == 0 {
		return false
	}
	if p.seen[pos] {
		return true
	}
	p.seen[pos] = true
	if id := spineRoot(x); id != nil {
		p.seen[id.Pos()] = true
	}
	first := cands[0]
	p.check.errorf(at, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, first.key.displayName(), first.ent.name, first.key.displayName(), first.ent.name)
	return true
}

func (p *logosEFPass) readDest(x syntax.Expr, st *logosEFState) {
	k, ok := p.rawKey(x)
	if !ok {
		// A segment below an outer spine is a path step, not a standalone
		// copy: the outer check decides what the read loads.
		if p.spines[x.Pos()] {
			return
		}
		if p.valueSpine(x) {
			p.markSpine(x)
			if k2, ok := p.promotedKey(x); !ok || !p.reportPromoted(x, k2, st) {
				p.readWholeRoot(x, st)
			}
		}
		return
	}
	if p.spines == nil {
		p.spines = make(map[syntax.Pos]bool)
	}
	p.markSpine(x)
	at := x
	pos := x.Pos()
	if sel, isSel := x.(*syntax.SelectorExpr); isSel {
		at, pos = sel.Sel, sel.Sel.Pos()
	}
	if e, found := st.m[k]; found {
		if e.proven || p.seen[pos] {
			return
		}
		p.seen[pos] = true
		p.check.errorf(at, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, k.displayName(), e.name, k.displayName(), e.name)
		return
	}
	// A cleanup read observes the stored value, so a may-reach mark the
	// cleanup body itself left behind fails here even though ordinary
	// reads stay silent for it. A guard check first discharges the mark
	// through dropMayFor.
	if p.inCleanup > 0 && st.may[k] {
		if p.seen[pos] {
			return
		}
		p.seen[pos] = true
		name := p.mayGuardName(st, k)
		p.check.errorf(at, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, k.displayName(), name, k.displayName(), name)
		return
	}
	// A segment below an outer spine is not a standalone read: the outer
	// check names the entry, so this check stays silent for it.
	if p.spines[x.Pos()] {
		return
	}
	var cands []logosEFCand
	for _, c := range logosEFCands(st, k.root) {
		if c.key == k || !logosEFPathUnder(c.key.path, k.path) {
			continue
		}
		cands = append(cands, c)
	}
	if len(cands) == 0 && p.inCleanup > 0 {
		for key := range st.may {
			if key.root != k.root || key == k || !logosEFPathUnder(key.path, k.path) {
				continue
			}
			cands = append(cands, logosEFCand{key: key, ent: logosEFEntry{name: p.mayGuardName(st, key)}})
		}
		slices.SortFunc(cands, func(a, b logosEFCand) int {
			if a.key.path != b.key.path {
				return strings.Compare(a.key.path, b.key.path)
			}
			return strings.Compare(a.key.root.name, b.key.root.name)
		})
	}
	if len(cands) == 0 {
		return
	}
	if p.seen[pos] {
		return
	}
	p.seen[pos] = true
	first := cands[0]
	p.check.errorf(at, IncompatibleAssign, "%s read of %s before %s is checked (read %s only after %s is checked)", logosResultBeforeErr, first.key.displayName(), first.ent.name, first.key.displayName(), first.ent.name)
}

// quietPath walks the destination spine of a plain assignment's left side
// and marks the trackable part as written, not read: a direct value-struct
// field or a constant array element names the memory without loading a
// value. Anything else on the spine loads a value first: a pointer the
// selector runs through, a slice or map the index runs on, a dereference,
// or a call. That remainder is checked as a read.
func (p *logosEFPass) quietPath(l syntax.Expr, st *logosEFState) *logosEFState {
	for {
		switch x := syntax.Unparen(l).(type) {
		case *syntax.SelectorExpr:
			sel := p.check.Selections[x]
			if sel == nil || sel.Kind() != FieldVal || sel.Indirect() || len(sel.Index()) != 1 {
				if !p.valueSpine(l) {
					return p.expr(l, st)
				}
			}
			p.seen[x.Sel.Pos()] = true
			l = x.X
		case *syntax.IndexExpr:
			if _, ok := p.constArrayIndex(x); !ok {
				if !p.arrayBase(x.X) {
					return p.expr(l, st)
				}
				st = p.quietPath(x.X, st)
				st = p.expr(x.Index, st)
				p.seen[x.Pos()] = true
				return st
			}
			p.seen[x.Pos()] = true
			st = p.expr(x.Index, st)
			l = x.X
		default:
			if id, ok := syntax.Unparen(l).(*syntax.Name); ok {
				p.seen[id.Pos()] = true
				return st
			}
			return p.expr(l, st)
		}
	}
}

func (p *logosEFPass) noteAssigned(k logosEFKey) {
	if p.eff != nil && !p.eff.inside[k.root] {
		p.eff.assigned[k] = true
	}
}

func (p *logosEFPass) noteCreated(k logosEFKey, errName string) {
	if p.eff != nil && !p.eff.inside[k.root] {
		p.eff.created[k] = errName
	}
}

func (p *logosEFPass) noteMay(k logosEFKey, errKey logosEFKey) {
	if p.eff != nil && !p.eff.inside[k.root] {
		if p.eff.may == nil {
			p.eff.may = make(map[logosEFKey]logosEFKey)
		}
		p.eff.may[k] = errKey
		// A named pairing on any path counts even when a later store
		// discards or breaks it: the value may still hold the older
		// guarded result, so losing every live pairing leaves the
		// exit with no guard to check.
		if errKey != (logosEFKey{}) {
			if p.eff.paired == nil {
				p.eff.paired = make(map[logosEFKey]bool)
			}
			p.eff.paired[k] = true
		}
	}
}

func (p *logosEFPass) assigned(st *logosEFState, v *Var) *logosEFState {
	k := logosEFKey{root: v}
	p.noteAssigned(k)
	return st.dropWriting(k).detach(v)
}

func (p *logosEFPass) track(lhs []syntax.Expr, rhs syntax.Expr, st *logosEFState) *logosEFState {
	errV, keys := p.tuple(lhs, rhs)
	if errV == nil {
		// A trailing-error call whose error has no tracked identity
		// (field or discarded) still leaves a value that can reach a
		// deferred read: mark it may-reach. The marker is killed by any
		// overwrite through dropDest and merged by union across branches.
		// Ordinary reads stay silent; the marker is consulted when
		// seeding a deferred capture or projecting an invocation exit.
		if !p.errCallShape(lhs, rhs) {
			return st
		}
		for _, e := range lhs[:len(lhs)-1] {
			k, ok := p.destKey(e)
			if !ok {
				continue
			}
			if k.path != "" && !p.trackable(k) {
				continue
			}
			// A field-error store re-pairs the result: record the guard.
			// Reset any entry a previous pairing left behind first, so
			// a later check proves only the latest call. The reset runs
			// before the marks because set drops may-reach on overwrite.
			// A discarded error records an empty pairing: the live value
			// has no guard, so an invocation exit projects nothing for
			// it while a broken pairing still seeds an entry no check
			// can discharge. The empty pairing keeps prior vetoes: the
			// value may still be an older guarded one.
			if _, ok := st.m[k]; ok {
				e2 := st.m[k]
				e2.err, e2.proven, e2.errKey = nil, false, logosEFKey{}
				st = st.set(k, e2)
			}
			st = st.setMay(k)
			var ek logosEFKey
			if dk, ok := p.destKey(lhs[len(lhs)-1]); ok {
				st = p.setMayErr(st, k, dk)
				ek = dk
			} else {
				st = st.setMayDiscarded(k)
			}
			p.noteMay(k, ek)
		}
		return st
	}
	// Plain results track regardless of later address-taking or slicing: a
	// read before the alias still needs the check, and stable withholds the
	// proof from closures. Field and element destinations keep the alias
	// inventory because a write through the alias is invisible.
	for _, k := range keys {
		if k.path != "" && !p.trackable(k) {
			continue
		}
		st = st.set(k, logosEFEntry{err: errV, name: errV.name, pos: p.logosEFDestPos(lhs, k)})
		// A plain-error store supersedes any field pairing for the same
		// result: the variable proof owns the value from here on. Vetoed
		// possibilities and broken-guard records for it are dead for the
		// same reason.
		if _, ok := st.mayErr[k]; ok {
			mayErr := maps.Clone(st.mayErr)
			delete(mayErr, k)
			st = &logosEFState{m: st.m, may: st.may, mayErr: mayErr, mayAlt: st.mayAlt, mayBroke: st.mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
		}
		if _, ok := st.mayAlt[k]; ok {
			mayAlt := maps.Clone(st.mayAlt)
			delete(mayAlt, k)
			st = &logosEFState{m: st.m, may: st.may, mayErr: st.mayErr, mayAlt: mayAlt, mayBroke: st.mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
		}
		if _, ok := st.mayBroke[k]; ok {
			mayBroke := maps.Clone(st.mayBroke)
			delete(mayBroke, k)
			st = &logosEFState{m: st.m, may: st.may, mayErr: st.mayErr, mayAlt: st.mayAlt, mayBroke: mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
		}
		p.noteCreated(k, errV.name)
	}
	return st
}

func (p *logosEFPass) expr(n syntax.Node, st *logosEFState) *logosEFState {
	if n == nil || st == nil {
		return st
	}
	syntax.Inspect(n, func(x syntax.Node) bool {
		if st == nil {
			// A subexpression with no normal continuation (for example a
			// directly invoked literal that panics) leaves no state to
			// check the rest against: the remainder is unreachable.
			return false
		}
		switch x := x.(type) {
		case *syntax.Name:
			p.read(x, st)
			// A read of a dropped callback parameter is an escape: the
			// callback may run here, so its effects join as may-run.
			st = p.joinInvalidCb(x, st)
		case *syntax.SelectorExpr:
			p.readDest(x, st)
		case *syntax.IndexExpr:
			p.readDest(x, st)
		case *syntax.CallExpr:
			if _, val, ok := p.check.logosChecked(x); ok && val != nil {
				return false
			}
			// A directly invoked function literal runs synchronously:
			// use its normal exit state, not the may-run-later join.
			// Deferred, concurrent, and escaping literals keep the
			// conservative path. Direct deferred and go invocations are
			// analyzed by callStmt and never reach here as top-level.
			if lit, ok := syntax.Unparen(x.Fun).(*syntax.FuncLit); ok && lit.Body != nil {
				for _, arg := range x.ArgList {
					st = p.expr(arg, st)
					if st == nil {
						return false
					}
				}
				st = p.inlineFuncLit(lit, st)
				return false
			}
			// A deferred body's callback runs when the body invokes its
			// parameter: run the stashed callbacks at that point in the
			// flow. A later unconditional reset then dominates the
			// callbacks' stores, while a reset before the invocation
			// does not hide them. A variadic parameter runs every stashed
			// argument past its position in order.
			if p.activeCb != nil {
				if name, ok := syntax.Unparen(x.Fun).(*syntax.Name); ok {
					if v, ok := p.check.Uses[name].(*Var); ok {
						if cbs, ok := p.activeCb[v]; ok {
							for _, arg := range x.ArgList {
								st = p.expr(arg, st)
								if st == nil {
									return false
								}
							}
							savedCb := p.activeCb
							p.activeCb = nil
							for _, cb := range cbs {
								st = p.runStashed(cb, st)
								if st == nil {
									break
								}
							}
							p.activeCb = savedCb
							return false
						}
					}
				}
			}
			// An opaque call that receives a destination's address may
			// write it through the pointer: invalidate the pairings it
			// guards before the arguments are read.
			st = p.breakAddrArgs(x, st)
			// An optional callee evaluates the receiver once, then runs the
			// arguments and the call only when present. Join the path that
			// skips them with the path that runs them, so a store in an
			// argument cannot hide an unchecked result on the absent path.
			if optionalChainCallee(x.Fun) {
				st = p.expr(x.Fun, st)
				if st == nil {
					return false
				}
				absent := st
				for _, arg := range x.ArgList {
					st = p.expr(arg, st)
					if st == nil {
						return false
					}
				}
				st = logosEFJoin(absent, st)
				return false
			}
		case *syntax.TryExpr:
			// A ?-call propagates its error: the failure edge exits
			// through the applicable cleanup, so a cleanup read on that
			// edge must see the pre-reset state. Keep only the success
			// edge for subsequent statements. A TryExpr that marks an
			// absent optional receiver is not an exit: evaluate it
			// transparently and let the optional-chain call join the
			// skipping path itself.
			if _, ok := syntax.Unparen(x.X).(*syntax.CallExpr); !ok {
				st = p.expr(x.X, st)
				return false
			}
			st = p.expr(x.X, st)
			if st == nil {
				return false
			}
			// Exit cleanups run only when the call fails, so check them on
			// a separate failure-edge state: their writes must not reach
			// the success continuation the try returns below. Drain scope
			// cleanups before function cleanups, in the same order as
			// lowering exits scopes before returning.
			p.finishCleanups(p.finishCleanups(st, func(call logosEFDeferredCall) bool { return call.scope != nil }), func(call logosEFDeferredCall) bool { return call.scope == nil })
			return false
		case *syntax.CoalesceExpr:
			// The fallback runs only when the option is absent: join the
			// path that skips it with the path that runs it, so a store
			// in the fallback cannot hide an unchecked result.
			st = p.expr(x.X, st)
			if st == nil {
				return false
			}
			st = logosEFJoin(st, p.expr(x.Y, st))
			return false
		case *syntax.SwitchExpr:
			st = p.stmt(x.Init, st)
			var tagErr *Var
			switch tag := x.Tag.(type) {
			case *syntax.TypeSwitchGuard:
				tagErr = p.errVar(tag.X)
				st = p.expr(tag.X, st)
			case nil:
			default:
				tagErr = p.errVar(tag)
				st = p.expr(tag, st)
			}
			// Case operands run after the tag was read, so a store they
			// make can replace the value the tag described. Collect their
			// writes in a scratch summary exactly like a statement switch:
			// once the tag destination was rewritten, a later nil match
			// proves nothing, and a result rewritten since the tag was
			// read stays unproven.
			var tagKey logosEFKey
			if x.Tag != nil {
				tagKey, _ = p.destKey(x.Tag)
			}
			savedEff := p.eff
			scratch := &logosEFEffects{inside: make(map[*Var]bool), assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
			p.eff = scratch
			enter := make([]*logosEFState, len(x.Arms))
			miss := st
			for i, arm := range x.Arms {
				for _, operand := range syntax.UnpackListExpr(arm.Cases) {
					var hit *logosEFState
					if x.Tag == nil {
						hit, miss = p.cond(operand, miss)
					} else if _, isGuard := x.Tag.(*syntax.TypeSwitchGuard); isGuard {
						miss = p.expr(operand, miss)
						hit = miss
					} else {
						hit, miss = p.caseCond(x.Tag, tagErr, tagKey, operand, miss, scratch)
					}
					enter[i] = logosEFJoin(enter[i], hit)
				}
			}
			p.eff = savedEff
			if savedEff != nil {
				for k := range scratch.assigned {
					p.noteAssigned(k)
				}
				for k, v := range scratch.created {
					p.noteCreated(k, v)
				}
				for k, v := range scratch.may {
					p.noteMay(k, v)
				}
			}
			var out *logosEFState
			for i, arm := range x.Arms {
				if arm.Cases == nil {
					enter[i] = miss
				}
				out = logosEFJoin(out, p.expr(arm.Body, enter[i]))
			}
			st = out
			return false
		case *syntax.Operation:
			if x.Y == nil || (x.Op != syntax.AndAnd && x.Op != syntax.OrOr) {
				return true
			}
			t, f := p.cond(x, st)
			st = logosEFJoin(t, f)
			return false
		case *syntax.FuncLit:
			st = p.later(x, x.Body, st)
			return false
		case *syntax.LambdaExpr:
			st = p.lambda(x, st)
			return false
		}
		return true
	})
	return st
}

func (p *logosEFPass) cond(e syntax.Expr, st *logosEFState) (t, f *logosEFState) {
	if st == nil {
		return nil, nil
	}
	e = syntax.Unparen(e)
	op, ok := e.(*syntax.Operation)
	if !ok {
		st = p.expr(e, st)
		return st, st
	}
	switch {
	case op.Op == syntax.Not && op.Y == nil:
		t, f = p.cond(op.X, st)
		return f, t
	case op.Op == syntax.AndAnd && op.Y != nil:
		xt, xf := p.cond(op.X, st)
		yt, yf := p.cond(op.Y, xt)
		return yt, logosEFJoin(xf, yf)
	case op.Op == syntax.OrOr && op.Y != nil:
		xt, xf := p.cond(op.X, st)
		yt, yf := p.cond(op.Y, xf)
		return logosEFJoin(xt, yt), yf
	}
	st = p.expr(op, st)
	errV, isNeq := p.nilTest(op)
	if errV == nil {
		// A nil test on a field error proves the guarding call on the
		// passing path just like a variable test does: it drops the
		// may-reach mark, so a later deferred read stays accepted.
		if fk, ok := p.nilTestFieldKey(op); ok {
			if isNeq {
				return st, p.dropMayFor(st, fk, nil)
			}
			return p.dropMayFor(st, fk, nil), st
		}
		return st, st
	}
	if isNeq {
		return st, st.prove(errV)
	}
	return st.prove(errV), st
}

func (p *logosEFPass) stmts(list []syntax.Stmt, st *logosEFState, top bool) *logosEFState {
	for i, s := range list {
		if next, ok := p.deferStmt(s, list[i+1:], st, top); ok {
			st = next
			continue
		}
		st = p.stmt(s, st)
	}
	return st
}

// deferStmt analyzes a direct defer of a function literal, letting a later
// unconditional plain overwrite in the same list satisfy the deferred read:
// the literal observes the value at function exit, not at registration.
// The carve applies only at the function body's top level, where the rest
// of the list is everything that can still run: inside a nested block a
// later store after the enclosing block is invisible to the remainder
// check. The carve touches only the literal's capture input; the flow
// state is untouched, so reads between the defer and the overwrite still
// fail. Any other statement returns false for normal handling.
func (p *logosEFPass) deferStmt(s syntax.Stmt, rest []syntax.Stmt, st *logosEFState, top bool) (*logosEFState, bool) {
	cs, ok := s.(*syntax.CallStmt)
	if !ok || cs.Tok != syntax.Defer || p.loopDepth > 0 || !top {
		return nil, false
	}
	call, ok := syntax.Unparen(cs.Call).(*syntax.CallExpr)
	if !ok {
		return nil, false
	}
	lit, ok := syntax.Unparen(call.Fun).(*syntax.FuncLit)
	if !ok || lit.Body == nil {
		return nil, false
	}
	carved, ok := p.carveAfter(rest, st)
	if !ok {
		return nil, false
	}
	if p.carve == nil {
		p.carve = make(map[syntax.Node]*logosEFState)
	}
	p.carve[lit] = carved
	st = p.stmt(s, st)
	delete(p.carve, lit)
	return st, true
}

// carveAfter folds the overwrites of straight-line panic-free statements
// onto a scratch copy of st, so a deferred literal registered before an
// unconditional reset observes the reset value. It stops at the first
// statement that can do more than a quiet write; the caller then rejects
// the carve if the remainder can still rewrite a dropped value.
func (p *logosEFPass) carveAfter(rest []syntax.Stmt, st *logosEFState) (*logosEFState, bool) {
	if st == nil || (len(st.m) == 0 && len(st.may) == 0) {
		return nil, false
	}
	ks := &logosEFState{m: maps.Clone(st.m), may: maps.Clone(st.may), mayErr: maps.Clone(st.mayErr), mayAlt: maps.Clone(st.mayAlt), mayBroke: maps.Clone(st.mayBroke), brokeHere: maps.Clone(st.brokeHere), cleanups: st.cleanups}
	i := 0
	for i < len(rest) {
		var cont bool
		ks, cont = p.carveStep(ks, rest[i])
		if !cont {
			break
		}
		i++
	}
	if logosEFSame(ks, st) {
		return nil, false
	}
	// A MustNonNil store can panic, but the resets folded before it
	// already ran on every path, so keep them and fold only tails that
	// change nothing after it. The checking store itself writes a
	// platform pointer, never an unchecked result, and its panic
	// preserves the prior resets.
	if i < len(rest) && p.isCheckStore(rest[i]) {
		for j := i + 1; j < len(rest); j++ {
			trial, cont := p.carveStep(ks, rest[j])
			if !cont {
				if p.remainderHazards(rest[j:], p.carvedRoots(st, trial)) {
					return nil, false
				}
				return ks, true
			}
			if !logosEFSame(trial, ks) {
				return nil, false
			}
			ks = trial
		}
		return ks, true
	}
	if p.remainderHazards(rest[i:], p.carvedRoots(st, ks)) {
		return nil, false
	}
	return ks, true
}

// carvedRoots lists the variables the carve dropped: an explicit return
// that writes any of them through the named results cancels the carve.
func (p *logosEFPass) carvedRoots(st, ks *logosEFState) map[*Var]bool {
	out := make(map[*Var]bool)
	for k := range st.m {
		if _, ok := ks.m[k]; !ok {
			out[k.root] = true
		}
	}
	for k := range st.may {
		if _, ok := ks.may[k]; !ok {
			out[k.root] = true
		}
	}
	for k := range st.mayErr {
		if _, ok := ks.mayErr[k]; !ok {
			out[k.root] = true
		}
	}
	return out
}

// carveStep folds one overwriting statement into the scratch state, or
// reports false when the statement can do anything beyond a quiet write.
func (p *logosEFPass) carveStep(ks *logosEFState, s syntax.Stmt) (*logosEFState, bool) {
	switch s := s.(type) {
	case *syntax.AssignStmt:
		if s.Op != 0 && s.Op != syntax.Def {
			return ks, false
		}
		lhs := syntax.UnpackListExpr(s.Lhs)
		rhs := syntax.UnpackListExpr(s.Rhs)
		for _, r := range rhs {
			if !p.quietExpr(r) {
				return ks, false
			}
			if p.platformChecked(r) {
				return ks, false
			}
		}
		for _, l := range lhs {
			if !p.quietDest(l) {
				return ks, false
			}
		}
		for _, l := range lhs {
			ks = p.carveDrop(ks, l)
		}
		return ks, true
	case *syntax.DeclStmt:
		for _, d := range s.DeclList {
			vd, ok := d.(*syntax.VarDecl)
			if !ok {
				continue
			}
			if vd.Values != nil {
				for _, r := range syntax.UnpackListExpr(vd.Values) {
					if !p.quietExpr(r) {
						return ks, false
					}
					if p.platformChecked(r) {
						return ks, false
					}
				}
				for _, name := range vd.NameList {
					ks = p.carveDrop(ks, name)
				}
			}
		}
		return ks, true
	}
	return ks, false
}

// quietExpr reports whether e can neither panic nor exit: a literal, a
// plain name, or a direct value-struct field path over quiet operands.
// Anything else, including calls, indices, and operations, ends the scan.
func (p *logosEFPass) quietExpr(e syntax.Expr) bool {
	switch e := syntax.Unparen(e).(type) {
	case *syntax.BasicLit:
		return true
	case *syntax.Name:
		return true
	case *syntax.SelectorExpr:
		sel := p.check.Selections[e]
		if sel == nil || sel.Kind() != FieldVal || sel.Indirect() || len(sel.Index()) != 1 {
			return false
		}
		return p.quietExpr(e.X)
	}
	return false
}

// quietDest reports whether l is a write that can neither panic nor exit:
// a plain name, including the blank identifier, or a direct value-struct
// field path over quiet destinations.
func (p *logosEFPass) quietDest(l syntax.Expr) bool {
	switch l := syntax.Unparen(l).(type) {
	case *syntax.Name:
		return true
	case *syntax.SelectorExpr:
		sel := p.check.Selections[l]
		if sel == nil || sel.Kind() != FieldVal || sel.Indirect() || len(sel.Index()) != 1 {
			return false
		}
		return p.quietDest(l.X)
	}
	return false
}

// platformChecked reports whether e is the recorded source of a MustNonNil
// store: the lowering wraps it in a check that can panic, so the scan stops
// before it instead of folding past it.
func (p *logosEFPass) platformChecked(e syntax.Expr) bool {
	info := p.check.Info
	if info == nil || len(info.LogosChecks) == 0 {
		return false
	}
	_, ok := info.LogosChecks[syntax.Unparen(e)]
	return ok
}

// isCheckStore reports whether carveStep stops at s because of a recorded
// MustNonNil source rather than a louder statement: a plain assignment or
// declaration whose operands are all quiet with one of them checked. It
// mirrors the scan order so the partial carve keeps only the resets that
// already ran before the checking store.
func (p *logosEFPass) isCheckStore(s syntax.Stmt) bool {
	switch s := s.(type) {
	case *syntax.AssignStmt:
		if s.Op != 0 && s.Op != syntax.Def {
			return false
		}
		rhs := syntax.UnpackListExpr(s.Rhs)
		if len(rhs) == 0 {
			return false
		}
		for _, r := range rhs {
			if !p.quietExpr(r) {
				return false
			}
			if p.platformChecked(r) {
				return true
			}
		}
		return false
	case *syntax.DeclStmt:
		for _, d := range s.DeclList {
			vd, ok := d.(*syntax.VarDecl)
			if !ok || vd.Values == nil {
				continue
			}
			for _, r := range syntax.UnpackListExpr(vd.Values) {
				if !p.quietExpr(r) {
					return false
				}
				if p.platformChecked(r) {
					return true
				}
			}
		}
		return false
	}
	return false
}

// carveDrop drops the entries a quiet write overwrites: whole-variable
// writes mirror dropDest, while field writes drop only covered
// destinations and keep strict ancestors. It touches only the scratch
// state, never effects.
func (p *logosEFPass) carveDrop(st *logosEFState, l syntax.Expr) *logosEFState {
	l = syntax.Unparen(l)
	if v := p.varOf(l); v != nil {
		return st.dropWriting(logosEFKey{root: v}).detach(v)
	}
	if k, ok := p.rawKey(l); ok {
		return st.dropCovered(k)
	}
	return st
}

// remainderHazards reports whether rest can still rewrite a dropped value
// or steer control off the straight line: any call, any assignment-like
// statement, any branch, loop, label, or literal that may run later, and
// any result-carrying return that writes a dropped named result.
func (p *logosEFPass) remainderHazards(rest []syntax.Stmt, dropped map[*Var]bool) bool {
	hazard := false
	for _, s := range rest {
		syntax.Inspect(s, func(n syntax.Node) bool {
			if rs, ok := n.(*syntax.ReturnStmt); ok && len(syntax.UnpackListExpr(rs.Results)) > 0 {
				for v := range dropped {
					if p.results[v] {
						hazard = true
						return false
					}
				}
			}
			switch n.(type) {
			case *syntax.CallExpr,
				*syntax.AssignStmt,
				*syntax.DeclStmt,
				*syntax.RangeClause,
				*syntax.BranchStmt,
				*syntax.LabeledStmt,
				*syntax.ForStmt,
				*syntax.IfStmt,
				*syntax.SwitchStmt,
				*syntax.SelectStmt,
				*syntax.GroupStmt,
				*syntax.GroupChild,
				*syntax.FuncLit,
				*syntax.LambdaExpr:
				hazard = true
				return false
			}
			return !hazard
		})
		if hazard {
			return true
		}
	}
	return false
}

func (p *logosEFPass) stmt(s syntax.Stmt, st *logosEFState) *logosEFState {
	if s == nil {
		return st
	}
	if ls, ok := s.(*syntax.LabeledStmt); ok {
		return p.labeled(ls, st)
	}
	if st == nil {
		return nil
	}
	switch s := s.(type) {
	case *syntax.BlockStmt:
		return p.scopeStmts(s, s.List, st, s == p.body)
	case *syntax.ExprStmt:
		return p.exprStmt(s, st)
	case *syntax.SendStmt:
		return p.expr(s.Value, p.expr(s.Chan, st))
	case *syntax.DeclStmt:
		return p.decls(s, st)
	case *syntax.AssignStmt:
		return p.assign(s, st)
	case *syntax.BranchStmt:
		return p.branch(s, st)
	case *syntax.ReturnStmt:
		return p.ret(s, st)
	case *syntax.IfStmt:
		return p.ifStmt(s, st)
	case *syntax.ForStmt:
		return p.forStmt(s, "", st)
	case *syntax.SwitchStmt:
		return p.switchStmt(s, "", st)
	case *syntax.SelectStmt:
		return p.selectStmt(s, "", st)
	case *syntax.CallStmt:
		return p.callStmt(s, st)
	}
	return p.logosStmt(s, st)
}

// splitDeferArgs evaluates the immediate arguments of a deferred call and
// stashes function literals for deferred analysis: a callback runs when
// the deferred body invokes it at exit, not at registration, so analyzing
// it now would let an intervening reset kill marks the callback re-establishes
// when the function returns. The returned slice aligns with args: a
// non-callback position holds nil, so the caller maps each stashed
// callback to the parameter at the same index.
func (p *logosEFPass) splitDeferArgs(args []syntax.Expr, st *logosEFState) (*logosEFState, []syntax.Node) {
	stashed := make([]syntax.Node, len(args))
	for i, arg := range args {
		switch a := syntax.Unparen(arg).(type) {
		case *syntax.FuncLit:
			if a.Body != nil {
				stashed[i] = a
				continue
			}
		case *syntax.LambdaExpr:
			stashed[i] = a
			continue
		}
		st = p.expr(arg, st)
		if st == nil {
			return nil, nil
		}
	}
	return st, stashed
}

// runStashed analyzes a function literal stashed from a deferred call's
// arguments: a callback the deferred body invokes at exit.
func (p *logosEFPass) runStashed(a syntax.Node, st *logosEFState) *logosEFState {
	switch a := a.(type) {
	case *syntax.FuncLit:
		if a.Body == nil {
			return st
		}
		return p.inlineFuncLit(a, st)
	case *syntax.LambdaExpr:
		return p.lambda(a, st)
	}
	return st
}

// callStmt analyzes a defer or go statement. Inside a literal, a deferred
// call runs when the literal returns, after its exit state, so its writes
// are also kept apart for the literal's summary.
func (p *logosEFPass) callStmt(s *syntax.CallStmt, st *logosEFState) *logosEFState {
	if s.Tok != syntax.Defer && s.Tok != syntax.Go {
		return p.expr(s, st)
	}
	outer := p.eff
	stmt := s
	if s.Tok == syntax.Defer || s.Tok == syntax.Go {
		if _, isTry := syntax.Unparen(s.Call).(*syntax.TryExpr); isTry {
			// A deferred ?-call runs at exit: the statement evaluates
			// the callee and arguments now, but the failure edge must
			// not run cleanups at registration.
			inner := s.Call
			for {
				t, ok := syntax.Unparen(inner).(*syntax.TryExpr)
				if !ok {
					break
				}
				inner = t.X
			}
			if _, ok := syntax.Unparen(inner).(*syntax.CallExpr); ok {
				cp := *s
				cp.Call = inner
				stmt = &cp
			}
		}
	}
	call, ok := syntax.Unparen(stmt.Call).(*syntax.CallExpr)
	if !ok {
		// A ?-deferred literal call still defers its body: the callee
		// and arguments run now, the body runs at exit.
		if inner, lit := unwrapDeferredCall(s.Call); lit != nil && lit.Body != nil &&
			(s.Tok == syntax.Defer || s.Tok == syntax.Go) {
			if _, isLam := syntax.Unparen(inner.Fun).(*syntax.LambdaExpr); !isLam {
				if s.DeferAt != nil {
					st = p.expr(s.DeferAt, st)
					if st == nil {
						return nil
					}
				}
				if s.Tok == syntax.Go {
					for _, arg := range inner.ArgList {
						st = p.expr(arg, st)
						if st == nil {
							return nil
						}
					}
					return p.later(lit, lit.Body, st)
				}
				var stashed []syntax.Node
				st, stashed = p.splitDeferArgs(inner.ArgList, st)
				if st == nil {
					return nil
				}
				return p.deferredFunBody(outer, lit, st, stashed)
			}
		}
		if outer == nil || s.Tok != syntax.Defer {
			return p.expr(stmt, st)
		}
		d := &logosEFEffects{inside: outer.inside, assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
		p.eff = d
		st = p.expr(stmt, st)
		p.eff = outer
		for k := range d.assigned {
			p.noteAssigned(k)
		}
		for k, v := range d.created {
			p.noteCreated(k, v)
		}
		for k, v := range d.may {
			p.noteMay(k, v)
		}
		if outer.deferred == nil {
			outer.deferred = d
			return st
		}
		maps.Copy(outer.deferred.assigned, d.assigned)
		maps.Copy(outer.deferred.created, d.created)
		maps.Copy(outer.deferred.may, d.may)
		return st
	}
	funU := syntax.Unparen(call.Fun)
	if _, isLam := funU.(*syntax.LambdaExpr); isLam {
		// Lambda callees keep the conservative path.
		if outer == nil || s.Tok != syntax.Defer {
			return p.expr(stmt, st)
		}
		d := &logosEFEffects{inside: outer.inside, assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
		p.eff = d
		st = p.expr(stmt, st)
		p.eff = outer
		for k := range d.assigned {
			p.noteAssigned(k)
		}
		for k, v := range d.created {
			p.noteCreated(k, v)
		}
		for k, v := range d.may {
			p.noteMay(k, v)
		}
		if outer.deferred == nil {
			outer.deferred = d
			return st
		}
		maps.Copy(outer.deferred.assigned, d.assigned)
		maps.Copy(outer.deferred.created, d.created)
		maps.Copy(outer.deferred.may, d.may)
		return st
	}
	if _, isLit := funU.(*syntax.FuncLit); !isLit {
		st = p.expr(funU, st)
		if st == nil {
			return nil
		}
	}
	if s.DeferAt != nil {
		st = p.expr(s.DeferAt, st)
		if st == nil {
			return nil
		}
	}
	if s.Tok == syntax.Go {
		for _, arg := range call.ArgList {
			st = p.expr(arg, st)
			if st == nil {
				return nil
			}
		}
		lit, isLit := funU.(*syntax.FuncLit)
		if !isLit || lit.Body == nil {
			return st
		}
		st = p.later(lit, lit.Body, st)
		return st
	}
	var stashed []syntax.Node
	st, stashed = p.splitDeferArgs(call.ArgList, st)
	if st == nil {
		return nil
	}
	lit, isLit := funU.(*syntax.FuncLit)
	if !isLit || lit.Body == nil {
		// A named callee may invoke a function-literal argument, or never
		// call it: analyze the stashed callbacks through the conservative
		// escaping path instead of discarding them.
		for _, a := range stashed {
			st = p.expr(a, st)
			if st == nil {
				return nil
			}
		}
		return st
	}
	return p.deferredFunBody(outer, lit, st, stashed)
}

// deferredFunBody runs the body of a deferred literal call at exit under a
// deferred summary merged into the outer effects. The caller evaluates the
// callee and the immediate arguments first: they run now with ordinary
// effects. Function literals passed as arguments are stashed: a callback
// runs when the deferred body invokes it at exit, so its writes join the
// deferred summary instead of the registration flow.
func (p *logosEFPass) deferredFunBody(outer *logosEFEffects, lit *syntax.FuncLit, st *logosEFState, stashed []syntax.Node) *logosEFState {
	if p.ctx.precise {
		return st.deferCall(logosEFDeferredCall{lit: lit, args: stashed})
	}
	var inside map[*Var]bool
	if outer != nil {
		inside = outer.inside
	}
	d := &logosEFEffects{inside: inside, assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
	p.eff = d
	// Every deferred body runs at exit under the cleanup check, whether
	// a named function or an invoked literal registered it. Escaping
	// bodies analyzed inside keep ordinary mode through later.
	p.inCleanup++
	for _, a := range stashed {
		if a == nil {
			continue
		}
		s := &logosEFEffects{inside: inside, assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
		s.lit = a
		p.eff = s
		switch a := a.(type) {
		case *syntax.FuncLit:
			if a.Body != nil {
				p.later(a, a.Body, st)
			}
		case *syntax.LambdaExpr:
			p.lambda(a, st)
		}
		p.eff = d
		for k := range s.assigned {
			d.assigned[k] = true
		}
		if len(s.created) != 0 {
			if d.created == nil {
				d.created = make(map[logosEFKey]string, len(s.created))
			}
			maps.Copy(d.created, s.created)
		}
		if len(s.paired) != 0 {
			if d.paired == nil {
				d.paired = make(map[logosEFKey]bool, len(s.paired))
			}
			maps.Copy(d.paired, s.paired)
		}
		if len(s.may) != 0 {
			if d.argMay == nil {
				d.argMay = make(map[logosEFKey]logosEFKey, len(s.may))
			}
			maps.Copy(d.argMay, s.may)
		}
		if s.deferred != nil {
			if d.deferred == nil {
				d.deferred = s.deferred
			} else {
				maps.Copy(d.deferred.assigned, s.deferred.assigned)
				maps.Copy(d.deferred.created, s.deferred.created)
				maps.Copy(d.deferred.may, s.deferred.may)
				d.deferred.exit = nil
			}
		}
	}
	d.lit = lit
	st = p.later(lit, lit.Body, st)
	p.inCleanup--
	p.eff = outer
	if outer == nil {
		return st
	}
	for k := range d.assigned {
		p.noteAssigned(k)
	}
	for k, v := range d.created {
		p.noteCreated(k, v)
	}
	for k, v := range d.may {
		p.noteMay(k, v)
	}
	if outer.deferred == nil {
		outer.deferred = d
		return st
	}
	maps.Copy(outer.deferred.assigned, d.assigned)
	maps.Copy(outer.deferred.created, d.created)
	maps.Copy(outer.deferred.may, d.may)
	if len(d.argMay) != 0 {
		if outer.deferred.argMay == nil {
			outer.deferred.argMay = make(map[logosEFKey]logosEFKey, len(d.argMay))
		}
		maps.Copy(outer.deferred.argMay, d.argMay)
	}
	// Several deferred calls land in unknown order: no single exit
	// state describes them, so drop the precise one.
	outer.deferred.exit = nil
	return st
}

// optionalChainCallee reports whether fun calls through an absent-checked
// receiver: a `?.` optional selection, or a TryExpr marker whose operand
// is a plain optional value rather than an error-propagating call. A call
// result under TryExpr exits the function on failure instead of skipping
// the call, so only plain values mark an absent path that continues. Only
// the outer callee form decides: lowering guards arguments only when the
// callee itself is the optional selection, so a nested `?.` inside a
// factory argument keeps the outer call eager.
func optionalChainCallee(fun syntax.Expr) bool {
	fun = syntax.Unparen(fun)
	if _, ok := fun.(*syntax.OptSelectExpr); ok {
		return true
	}
	if t, ok := fun.(*syntax.TryExpr); ok {
		if _, isCall := syntax.Unparen(t.X).(*syntax.CallExpr); !isCall {
			return true
		}
	}
	return false
}

// unwrapDeferredCall separates the immediately evaluated callee and
// arguments of a deferred call from the literal body that waits for exit.
// TryExpr (?-calls) wraps the call; a direct literal call needs no
// unwrapping. Any other shape reports nil: only an immediately invoked
// literal can run where a deferred body must wait.
func unwrapDeferredCall(call syntax.Expr) (*syntax.CallExpr, *syntax.FuncLit) {
	inner := call
	for {
		t, ok := syntax.Unparen(inner).(*syntax.TryExpr)
		if !ok {
			break
		}
		inner = t.X
	}
	c, ok := syntax.Unparen(inner).(*syntax.CallExpr)
	if !ok {
		return nil, nil
	}
	lit, ok := syntax.Unparen(c.Fun).(*syntax.FuncLit)
	if !ok {
		return nil, nil
	}
	return c, lit
}

// deferredStmtCall analyzes a scope defer or errdefer statement with the
// same split a defer statement uses: the callee and arguments run now,
// the literal body runs at exit under a deferred summary.
func (p *logosEFPass) deferredStmtCall(call syntax.Expr, scope syntax.Node, onError bool, st *logosEFState) *logosEFState {
	inner, lit := unwrapDeferredCall(call)
	if lit == nil || lit.Body == nil {
		if _, isTry := syntax.Unparen(call).(*syntax.TryExpr); isTry {
			innerTry := call
			for {
				t, ok := syntax.Unparen(innerTry).(*syntax.TryExpr)
				if !ok {
					break
				}
				innerTry = t.X
			}
			if _, ok := syntax.Unparen(innerTry).(*syntax.CallExpr); ok {
				return p.expr(innerTry, st)
			}
		}
		return p.expr(call, st)
	}
	if _, isLam := syntax.Unparen(inner.Fun).(*syntax.LambdaExpr); isLam {
		return p.expr(call, st)
	}
	var stashed []syntax.Node
	st, stashed = p.splitDeferArgs(inner.ArgList, st)
	if st == nil {
		return nil
	}
	if scope != nil || p.ctx.precise {
		return st.deferCall(logosEFDeferredCall{lit: lit, scope: scope, args: stashed, onError: onError})
	}
	return p.deferredFunBody(p.eff, lit, st, stashed)
}

func (p *logosEFPass) logosStmt(s syntax.Stmt, st *logosEFState) *logosEFState {
	switch s := s.(type) {
	case *syntax.GroupStmt:
		return p.stmt(s.Body, p.expr(s.Limit, p.expr(s.Ctx, st)))
	case *syntax.GroupChild:
		return p.later(s.Body, s.Body, st)
	case *syntax.ScopeDeferStmt:
		// A scope defer runs at scope exit, not at the statement: the
		// callee and arguments run now, the body runs later.
		return p.deferredStmtCall(s.Call, p.ctx.scopes[len(p.ctx.scopes)-1], false, st)
	case *syntax.ErrdeferStmt:
		// An errdefer runs on the error path, not at the statement.
		return p.deferredStmtCall(s.Call, nil, true, st)
	case *syntax.ConstIfStmt:
		st = p.expr(s.Cond, st)
		return logosEFJoin(p.stmt(s.Then, st), p.stmt(s.Else, st))
	case *syntax.ConstSwitchStmt:
		out := st
		for _, c := range s.Cases {
			out = logosEFJoin(out, p.scopeStmts(s, c.Body, st, false))
		}
		return out
	case *syntax.ConstForStmt:
		return p.loop(s.Body, nil, nil, "", p.expr(s.Range, st), nil)
	}
	return p.expr(s, st)
}

func (p *logosEFPass) labeled(s *syntax.LabeledStmt, st *logosEFState) *logosEFState {
	st = logosEFJoin(st, p.ctx.labels[s.Label.Value])
	if st == nil {
		return nil
	}
	switch inner := s.Stmt.(type) {
	case *syntax.ForStmt:
		return p.forStmt(inner, s.Label.Value, st)
	case *syntax.SwitchStmt:
		return p.switchStmt(inner, s.Label.Value, st)
	case *syntax.SelectStmt:
		return p.selectStmt(inner, s.Label.Value, st)
	}
	return p.stmt(s.Stmt, st)
}

func (p *logosEFPass) exprStmt(s *syntax.ExprStmt, st *logosEFState) *logosEFState {
	st = p.expr(s.X, st)
	if st == nil {
		// Argument evaluation with no normal continuation (for example a
		// panic argument that never returns) never reaches a call here:
		// there is no panic to record and no state to drain.
		return nil
	}
	call, ok := syntax.Unparen(s.X).(*syntax.CallExpr)
	if !ok {
		return st
	}
	if fun, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
		if b, ok := p.check.Uses[fun].(*Builtin); ok && b.Name() == "panic" {
			if p.eff != nil {
				// A recovered panic resumes the caller after running the
				// literal's cleanups: keep the pre-panic state so an
				// enclosing direct invocation can join the recovered exit.
				p.eff.panicked = append(p.eff.panicked, st)
			}
			p.finishCleanups(st, func(logosEFDeferredCall) bool { return true })
			return nil
		}
	}
	if fn := p.staticFunc(call.Fun); fn != nil && logosNeverReturns(fn) {
		return nil
	}
	return st
}

// logosNeverReturns reports whether a call to fn cannot return to its
// caller, from facts the type checker already knows: the listed
// standard-library calls, each of which ends the process, panics, or
// ends the test goroutine through runtime.Goexit. A user-declared
// function is never inferred as never returning, even when it always
// exits, and a same-named method declared outside its listed package
// never counts.
func logosNeverReturns(fn *Func) bool {
	fn = fn.Origin()
	pkg := fn.Pkg()
	if pkg == nil {
		return false
	}
	sig, _ := fn.Type().(*Signature)
	if sig == nil {
		return false
	}
	switch pkg.Path() {
	case "os":
		return sig.Recv() == nil && fn.Name() == "Exit"
	case "runtime":
		return sig.Recv() == nil && fn.Name() == "Goexit"
	case "log":
		if sig.Recv() != nil {
			return false
		}
		switch fn.Name() {
		case "Fatal", "Fatalf", "Fatalln", "Panic", "Panicf", "Panicln":
			return true
		}
		return false
	case "testing":
		switch fn.Name() {
		case "Fatal", "Fatalf", "FailNow", "Skip", "Skipf", "SkipNow":
		default:
			return false
		}
		if sig.Recv() == nil {
			return true
		}
		base, _ := deref(sig.Recv().Type())
		if named, ok := base.(*Named); ok {
			obj := named.Obj()
			// Any receiver type declared in package testing: the Fatal,
			// FailNow and Skip families are declared on the unexported
			// *common and reach *T, *B, and *F by promotion. A same-named
			// method from any other package is rejected by this check.
			return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "testing"
		}
		// testing.TB declares the same names as interface methods, so the
		// receiver is the interface literal and there is no named type to
		// check. The method itself is declared in package testing (checked
		// above), which only testing.TB satisfies for these names.
		_, ok := base.(*Interface)
		return ok
	}
	return false
}

func (p *logosEFPass) decls(s *syntax.DeclStmt, st *logosEFState) *logosEFState {
	for _, d := range s.DeclList {
		vd, ok := d.(*syntax.VarDecl)
		if !ok {
			continue
		}
		st = p.expr(vd.Values, st)
		if st == nil {
			// A value with no normal continuation leaves nothing to
			// declare or track: the rest is unreachable.
			return nil
		}
		names := logosEFNames(vd)
		for _, name := range names {
			if v := p.varOf(name); v != nil {
				st = p.assigned(st, v)
			}
		}
		if vd.Values != nil {
			st = p.track(names, vd.Values, st)
		}
	}
	return st
}

func (p *logosEFPass) loop(body *syntax.BlockStmt, cond syntax.Expr, post syntax.SimpleStmt, label string, st *logosEFState, rc *syntax.RangeClause) *logosEFState {
	if st == nil {
		return nil
	}
	p.loopDepth++
	defer func() { p.loopDepth-- }()
	head := st
	for {
		f := p.pushFrame(label, true)
		in, out := head, (*logosEFState)(nil)
		switch {
		case rc != nil:
			in, out = p.rangeAssign(rc, head), head
		case cond != nil:
			in, out = p.cond(cond, head)
		}
		end := p.stmt(post, logosEFJoin(p.stmt(body, in), f.cnt))
		p.popFrame()
		next := logosEFJoin(head, end)
		if logosEFSame(next, head) {
			return logosEFJoin(out, f.brk)
		}
		head = next
	}
}

func (p *logosEFPass) assign(s *syntax.AssignStmt, st *logosEFState) *logosEFState {
	lhs := syntax.UnpackListExpr(s.Lhs)
	rhs := syntax.UnpackListExpr(s.Rhs)
	plain := s.Op == 0 || s.Op == syntax.Def
	// Calls run in lexical left-to-right order, so a destination call
	// reads before a right-hand call resets: check the destination reads
	// first, then the right-hand side.
	for _, l := range lhs {
		if !(plain && s.Rhs != nil && logosEFIsName(l)) {
			if plain && s.Rhs != nil {
				st = p.quietPath(l, st)
			} else {
				st = p.expr(l, st)
			}
			if st == nil {
				return nil
			}
		}
	}
	for i, r := range rhs {
		if s.Op == 0 && len(lhs) == len(rhs) && logosEFBlank(lhs[i]) && p.isBlankable(r) {
			continue
		}
		st = p.expr(r, st)
		if st == nil {
			return nil
		}
	}
	for _, l := range lhs {
		// Overwriting a dropped callback parameter ends the previous
		// value: it may have run before the overwrite, so its effects
		// join here as may-run.
		if id, ok := syntax.Unparen(l).(*syntax.Name); ok {
			st = p.joinInvalidCb(id, st)
			if st == nil {
				return nil
			}
		}
		st = p.dropDest(st, l)
	}
	if plain && len(rhs) == 1 {
		st = p.track(lhs, rhs[0], st)
	}
	return st
}

// isBlankable reports whether discarding r to the blank identifier drops a
// tracked destination without reading it: a plain name or a rawKey path.
// Anything larger, such as h.count+1, still reads its operands.
func (p *logosEFPass) isBlankable(r syntax.Expr) bool {
	if logosEFIsName(r) {
		return true
	}
	_, ok := p.rawKey(r)
	return ok
}

func logosEFIsName(e syntax.Expr) bool {
	_, ok := syntax.Unparen(e).(*syntax.Name)
	return ok
}

func logosEFBlank(e syntax.Expr) bool {
	id, ok := syntax.Unparen(e).(*syntax.Name)
	return ok && id.Value == "_"
}

// dropDest stops tracking a destination that a statement writes: the
// entry for that destination, everything nested inside it, and, for a
// whole-variable write, every entry rooted at that variable.
func (p *logosEFPass) dropDest(st *logosEFState, l syntax.Expr) *logosEFState {
	l = syntax.Unparen(l)
	if v := p.varOf(l); v != nil {
		return p.assigned(st, v)
	}
	if k, ok := p.rawKey(l); ok {
		p.noteAssigned(k)
		return st.dropWriting(k)
	}
	if k, ok := p.promotedKey(l); ok {
		// A promoted write names the same memory as its canonical path.
		p.noteAssigned(k)
		return st.dropWriting(k)
	}
	if v := p.derefRoot(l); v != nil {
		return p.assigned(st, v)
	}
	return st
}

func (p *logosEFPass) derefRoot(e syntax.Expr) *Var {
	op, ok := syntax.Unparen(e).(*syntax.Operation)
	if !ok || op.Op != syntax.Mul || op.Y != nil {
		return nil
	}
	id, ok := syntax.Unparen(op.X).(*syntax.Name)
	if !ok {
		return nil
	}
	v, _ := p.check.Uses[id].(*Var)
	if v == nil {
		return nil
	}
	if p.assigns == nil {
		p.collectAssigns()
	}
	origin := p.sole(v)
	if origin == nil {
		return nil
	}
	and, ok := syntax.Unparen(origin).(*syntax.Operation)
	if !ok || and.Op != syntax.And || and.Y != nil {
		return nil
	}
	return p.varOf(and.X)
}

func (p *logosEFPass) ret(s *syntax.ReturnStmt, st *logosEFState) *logosEFState {
	results := syntax.UnpackListExpr(s.Results)
	passed := make(map[*Var]bool, len(results))
	passedKeys := make(map[logosEFKey]bool, len(results))
	for _, r := range results {
		if v := p.varOf(r); v != nil {
			passed[v] = true
		}
		if k, ok := p.destKey(r); ok {
			passedKeys[k] = true
		}
	}
	for _, r := range results {
		if k, ok := p.destKey(r); ok {
			if e, found := st.m[k]; found && e.err != nil && passed[e.err] {
				continue
			}
			// A return that passes a result with its live field pairing
			// unchanged is forwarding, not a read: the same return
			// passes the exact error destination, so the caller still
			// checks the pair intact. Vetoed, discarded, and overwritten
			// pairings stay checked.
			if ek, ok := st.mayErr[k]; ok && ek != (logosEFKey{}) && passedKeys[ek] {
				if len(st.mayAlt[k]) == 0 {
					continue
				}
			}
			// A callback can forward a field pair the enclosing function
			// populates after the callback is created: the inventory seeds
			// the pairing on the capture entry, outside the live pairing
			// map. A return of that pair with its error unchanged is still
			// forwarding, not a read. Field stores never leave flow
			// entries, so a capture entry for a field path is
			// inventory-backed; a live pairing contradicting it keeps the
			// rejection, as does a vetoed guard.
			if e, found := st.m[k]; found && e.err == nil && e.errKey != (logosEFKey{}) && passedKeys[e.errKey] {
				if len(st.mayAlt[k]) == 0 && len(st.mayBroke[k]) == 0 {
					if _, live := st.mayErr[k]; !live {
						continue
					}
				}
			}
		}
		st = p.expr(r, st)
		if st == nil {
			// A result with no normal continuation never reaches the
			// caller: it contributes no exit.
			return nil
		}
	}
	st = p.leaveScopes(st, 0)
	// Apply this path's registered function cleanup before joining
	// other returns, which may precede registration or its error check.
	st = p.finishCleanups(st, func(call logosEFDeferredCall) bool { return call.scope == nil })
	p.ctx.exit = logosEFJoin(p.ctx.exit, st)
	return nil
}

func (p *logosEFPass) branch(s *syntax.BranchStmt, st *logosEFState) *logosEFState {
	switch s.Tok {
	case syntax.Break:
		if f := p.frame(s.Label, false); f != nil {
			f.brk = logosEFJoin(f.brk, p.leaveScopes(st, f.scopeDepth))
		}
	case syntax.Continue:
		if f := p.frame(s.Label, true); f != nil {
			f.cnt = logosEFJoin(f.cnt, p.leaveScopes(st, f.scopeDepth))
		}
	case syntax.Goto:
		target := p.ctx.labelNodes[s.Label.Value]
		st = p.finishCleanups(st, func(call logosEFDeferredCall) bool {
			return call.scope != nil && target != nil && !inSubtree(call.scope, target)
		})
		old := p.ctx.labels[s.Label.Value]
		if joined := logosEFJoin(old, st); !logosEFSame(old, joined) {
			p.ctx.labels[s.Label.Value] = joined
			p.ctx.changed = true
		}
	case syntax.Fallthrough:
		p.ctx.fall = logosEFJoin(p.ctx.fall, p.leaveScopes(st, len(p.ctx.scopes)-1))
	}
	return nil
}

func (p *logosEFPass) pushFrame(label string, loop bool) *logosEFFrame {
	f := &logosEFFrame{label: label, loop: loop, scopeDepth: len(p.ctx.scopes)}
	p.ctx.frames = append(p.ctx.frames, f)
	return f
}

func (p *logosEFPass) popFrame() {
	p.ctx.frames = p.ctx.frames[:len(p.ctx.frames)-1]
}

func (p *logosEFPass) frame(label *syntax.Name, loop bool) *logosEFFrame {
	for i := len(p.ctx.frames) - 1; i >= 0; i-- {
		f := p.ctx.frames[i]
		switch {
		case label != nil && f.label == label.Value:
			return f
		case label == nil && (f.loop || !loop):
			return f
		}
	}
	return nil
}

func (p *logosEFPass) ifStmt(s *syntax.IfStmt, st *logosEFState) *logosEFState {
	st = p.stmt(s.Init, st)
	t, f := p.cond(s.Cond, st)
	return logosEFJoin(p.stmt(s.Then, t), p.stmt(s.Else, f))
}

func (p *logosEFPass) forStmt(s *syntax.ForStmt, label string, st *logosEFState) *logosEFState {
	rc, isRange := s.Init.(*syntax.RangeClause)
	if !isRange {
		return p.loop(s.Body, s.Cond, s.Post, label, p.stmt(s.Init, st), nil)
	}
	return p.loop(s.Body, nil, nil, label, p.expr(rc.X, st), rc)
}

func (p *logosEFPass) rangeAssign(rc *syntax.RangeClause, st *logosEFState) *logosEFState {
	if rc.Lhs == nil || rc.Def {
		return st
	}
	for _, l := range syntax.UnpackListExpr(rc.Lhs) {
		if v := p.varOf(l); v != nil {
			st = p.assigned(st, v)
		} else if _, ok := p.rawKey(l); ok {
			st = p.quietPath(l, st)
			st = p.dropDest(st, l)
		} else {
			st = p.expr(l, st)
			if st == nil {
				return nil
			}
		}
	}
	return st
}

func (p *logosEFPass) switchStmt(s *syntax.SwitchStmt, label string, st *logosEFState) *logosEFState {
	st = p.stmt(s.Init, st)
	var tagErr *Var
	switch tag := s.Tag.(type) {
	case *syntax.TypeSwitchGuard:
		tagErr = p.errVar(tag.X)
		st = p.expr(tag.X, st)
	case nil:
	default:
		tagErr = p.errVar(tag)
		st = p.expr(tag, st)
	}
	f := p.pushFrame(label, false)
	enter := make([]*logosEFState, len(s.Body))
	miss := st
	// Case expressions run after the tag was evaluated, so a store they
	// make can replace the value the tag described. Collect their writes
	// in a scratch summary: once the tag destination was rewritten, a
	// later nil match proves nothing, and a result rewritten since the
	// tag was read stays unproven.
	var tagKey logosEFKey
	if s.Tag != nil {
		tagKey, _ = p.destKey(s.Tag)
	}
	savedEff := p.eff
	scratch := &logosEFEffects{inside: make(map[*Var]bool), assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
	p.eff = scratch
	hasDefault := false
	for i, c := range s.Body {
		if c.Cases == nil {
			hasDefault = true
			continue
		}
		for _, e := range syntax.UnpackListExpr(c.Cases) {
			var hit *logosEFState
			hit, miss = p.caseCond(s.Tag, tagErr, tagKey, e, miss, scratch)
			enter[i] = logosEFJoin(enter[i], hit)
		}
	}
	p.eff = savedEff
	if savedEff != nil {
		for k := range scratch.assigned {
			p.noteAssigned(k)
		}
		for k, v := range scratch.created {
			p.noteCreated(k, v)
		}
		for k, v := range scratch.may {
			p.noteMay(k, v)
		}
	}
	var out, fall *logosEFState
	for i, c := range s.Body {
		if c.Cases == nil {
			enter[i] = miss
		}
		p.ctx.fall = nil
		out = logosEFJoin(out, p.scopeStmts(c, c.Body, logosEFJoin(enter[i], fall), false))
		fall = p.ctx.fall
	}
	p.ctx.fall = nil
	p.popFrame()
	if !hasDefault {
		out = logosEFJoin(out, miss)
	}
	return logosEFJoin(out, f.brk)
}

func (p *logosEFPass) caseCond(tag syntax.Expr, tagErr *Var, tagKey logosEFKey, e syntax.Expr, miss *logosEFState, written *logosEFEffects) (hit, rest *logosEFState) {
	if miss == nil {
		// The tag has no normal continuation: no case runs.
		return nil, nil
	}
	switch {
	case tag == nil:
		return p.cond(e, miss)
	case !p.isNil(syntax.Unparen(e)):
	case tagKey != (logosEFKey{}) && written.writes(tagKey):
		return miss, miss
	case tagErr != nil:
		return miss.prove(tagErr), miss
	case tagKey != (logosEFKey{}):
		return p.dropMayFor(miss, tagKey, written), miss
	}
	miss = p.expr(e, miss)
	return miss, miss
}

func (p *logosEFPass) selectStmt(s *syntax.SelectStmt, label string, st *logosEFState) *logosEFState {
	f := p.pushFrame(label, false)
	var out *logosEFState
	for _, c := range s.Body {
		out = logosEFJoin(out, p.scopeStmts(c, c.Body, p.stmt(c.Comm, st), false))
	}
	p.popFrame()
	return logosEFJoin(out, f.brk)
}

func (p *logosEFPass) defsIn(n syntax.Node) map[*Var]bool {
	inside := make(map[*Var]bool)
	syntax.Inspect(n, func(x syntax.Node) bool {
		if id, ok := x.(*syntax.Name); ok {
			if v, _ := p.check.Defs[id].(*Var); v != nil {
				inside[v] = true
			}
		}
		return true
	})
	return inside
}

func inSubtree(root, target syntax.Node) bool {
	found := false
	syntax.Inspect(root, func(n syntax.Node) bool {
		if n == target {
			found = true
			return false
		}
		return !found
	})
	return found
}

// loopExitsAfterDefer reports whether lit's loop cannot run its tuple
// stores again before a deferred literal executes: lit sits in a top-level
// defer statement of the loop body and every later statement of that body
// is an unlabeled break or a return, so the loop exits on every path after
// registration. It answers only about this loop's own stores; a store
// positioned after the literal still counts through storePos.
func (p *logosEFPass) loopExitsAfterDefer(lit syntax.Node, f *syntax.ForStmt) bool {
	if f.Body == nil {
		return false
	}
	i := -1
	for j, s := range f.Body.List {
		if s == lit || inSubtree(s, lit) {
			i = j
			break
		}
	}
	if i < 0 || i+1 >= len(f.Body.List) {
		return false
	}
	cs, ok := f.Body.List[i].(*syntax.CallStmt)
	if !ok || cs.Tok != syntax.Defer {
		return false
	}
	for _, s := range f.Body.List[i+1:] {
		switch s := s.(type) {
		case *syntax.BranchStmt:
			if s.Tok != syntax.Break || s.Label != nil {
				return false
			}
		case *syntax.ReturnStmt:
		default:
			return false
		}
	}
	return true
}

// storeLiveAfter reports whether the store of k at pos can write the value
// a literal registered at lit later observes: the store is positioned after
// the literal, or it sits in a loop containing the literal that can reach
// it again before the literal runs.
func (p *logosEFPass) storeLiveAfter(pos syntax.Pos, k logosEFKey, lit syntax.Node) bool {
	if pos.Cmp(lit.Pos()) >= 0 {
		return true
	}
	for f := range p.loopsFor(lit) {
		keys := p.loopTuple[f]
		if !keys[k] {
			continue
		}
		// A variable declared inside f's own body or post is fresh each
		// iteration, but a variable from an outer loop is shared by f's
		// iterations: freshness is a property of this loop, not of the
		// variable.
		if p.loopFresh[f][k.root] {
			continue
		}
		if !p.reenter[f] && p.loopExitsAfterDefer(lit, f) {
			continue
		}
		if pos.Cmp(f.Pos()) >= 0 && pos.Cmp(syntax.EndPos(f)) <= 0 {
			return true
		}
	}
	return false
}

// loopDistinctVars reports whether f gives its declared variables a new
// instance each iteration, mirroring noder's distinctVars: go1.22 file
// semantics, or the loopvar debug knob.
func (p *logosEFPass) loopDistinctVars(f *syntax.ForStmt) bool {
	lv := base.Debug.LoopVar
	v := p.check.versions[f.Pos().FileBase()]
	return (v == "" || version.Compare(v, "go1.22") >= 0) || lv > 0 && lv != 3
}

// loopVarsFresh reports whether f's iteration variables (range clause,
// for-init, for-post) provably get a new instance each iteration.
// loopDistinctVars mirrors noder's syntactic eligibility, but ForCapture
// also hash-gates each variable under GOCOMPILEDEBUG=loopvarhash, so with
// base.LoopVarHash set a clause variable can stay shared; freshness is
// then not provable and the analysis must assume sharing.
func (p *logosEFPass) loopVarsFresh(f *syntax.ForStmt) bool {
	return base.LoopVarHash == nil && p.loopDistinctVars(f)
}

// loopsFor memoizes the loops whose bodies contain lit; lateCaptures asks
// for every tracked key, and rescanning each loop body per key made the
// pass cubic on large bodies.
func (p *logosEFPass) loopsFor(lit syntax.Node) map[*syntax.ForStmt]bool {
	if p.litLoops == nil {
		p.litLoops = make(map[syntax.Node]map[*syntax.ForStmt]bool)
	}
	if m, ok := p.litLoops[lit]; ok {
		return m
	}
	m := make(map[*syntax.ForStmt]bool)
	for f := range p.loopTuple {
		if inSubtree(f.Body, lit) {
			m[f] = true
		}
	}
	p.litLoops[lit] = m
	return m
}

func (p *logosEFPass) seedAfter(k logosEFKey, lit syntax.Node) bool {
	for _, pos := range p.storePos[k] {
		if p.storeLiveAfter(pos, k, lit) {
			return true
		}
	}
	return false
}

func (p *logosEFPass) seedEntry(k logosEFKey, lit syntax.Node) (logosEFEntry, bool) {
	errName, ok := p.tracked[k]
	if !ok {
		return logosEFEntry{}, false
	}
	e := logosEFEntry{name: errName, pos: lit.Pos()}
	// The entry's proof is valid only when every store that can write the
	// captured value pairs it with the same error variable; mixed error
	// variables leave the result unproven, so a check on the first error
	// cannot pass a value a different call may have failed on.
	var errV *Var
	seen := false
	// Only stores that can reach the captured value at function exit
	// contribute: flow analysis already keeps dead stores out, so a store
	// absent from st.m at lit names a value overwritten before lit.
	consider := func(ev *Var) {
		if seen && errV != ev {
			errV = nil
			seen = false
			return
		}
		errV = ev
		seen = true
	}
	first := true
	for i, ev := range p.storeErr[k] {
		if !p.storeLiveAfter(p.storePos[k][i], k, lit) {
			continue
		}
		// Live stores agree on one field-error destination only when
		// every one of them pairs with it. A plain-error store pairs
		// with its variable instead, and a blank store pairs with
		// nothing, so either breaks the agreement.
		ek := p.storeErrKey[k][i]
		if ek == (logosEFKey{}) || (!first && ek != e.errKey) {
			e.errKey = logosEFKey{}
		} else if first {
			e.errKey = ek
		}
		first = false
		consider(ev)
		if errV == nil && !seen {
			break
		}
	}
	if errV != nil && len(p.assigns[logosEFKey{root: errV}]) == 1 {
		e.err = errV
	}
	if e.err != nil && p.loopLocalErrShared(errV, k, lit) {
		// A loop-local error names a new instance each iteration, so a
		// check on the captured one cannot prove a value a later
		// iteration's store may have failed on.
		e.err = nil
	}
	if e.err == nil && e.errKey != (logosEFKey{}) && p.loopLocalErrShared(e.errKey.root, k, lit) {
		// A loop-local error field has the same cross-iteration hazard:
		// an earlier iteration's defer checks its own nil error while
		// a later iteration's failed store provides the shared result.
		e.errKey = logosEFKey{}
	}
	return e, true
}

// loopLocalErrShared reports whether errV is declared inside a loop that
// also holds a store of k which can write the captured value after lit
// registers: the seed pairs one iteration's error with another's result.
func (p *logosEFPass) loopLocalErrShared(errV *Var, k logosEFKey, lit syntax.Node) bool {
	for i := range p.storeErr[k] {
		pos := p.storePos[k][i]
		if !p.storeLiveAfter(pos, k, lit) {
			continue
		}
		for f, maybe := range p.loopMaybe {
			if !maybe[errV] {
				continue
			}
			if pos.Cmp(f.Pos()) < 0 || pos.Cmp(syntax.EndPos(f)) > 0 {
				continue
			}
			// A result root that is fresh in this loop names a new
			// instance each iteration, so a store in one iteration
			// cannot overwrite the value another iteration's defer
			// captured: the pairing is same-iteration.
			if p.loopFresh[f][k.root] && !p.reenter[f] {
				continue
			}
			// A loop that cannot run twice has no earlier iteration
			// whose defer could observe this store: the pairing is
			// the single iteration's own.
			if p.loopRunsOnce(f) {
				continue
			}
			// A break or return after the store exits only the iteration
			// that wrote the result: a defer registered by an earlier
			// iteration still observes the field at function exit, so
			// the pairing is cross-iteration and cannot be proven.
			return true
		}
	}
	return false
}

// loopRunsOnce reports whether f cannot register a defer in one iteration
// and store the captured value in a later one: every path through the
// body exits the loop (unlabeled break or return) without reaching the
// back edge, no continue targets f, and no goto can re-enter it. A nil
// body or an unknown branch target stays multi-iteration.
func (p *logosEFPass) loopRunsOnce(f *syntax.ForStmt) bool {
	if v, ok := p.runsOnce[f]; ok {
		return v
	}
	// The re-entry inventory is fixed once collectAssigns runs, and the
	// body never changes during the pass, so the answer is stable for
	// the whole pass and can be memoized per loop.
	v := p.loopRunsOnceScan(f)
	if p.runsOnce == nil {
		p.runsOnce = make(map[*syntax.ForStmt]bool)
	}
	p.runsOnce[f] = v
	return v
}

func (p *logosEFPass) loopRunsOnceScan(f *syntax.ForStmt) bool {
	if f.Body == nil || p.reenter[f] {
		return false
	}
	hasContinue := false
	syntax.Inspect(f.Body, func(n syntax.Node) bool {
		br, ok := n.(*syntax.BranchStmt)
		if !ok || br.Tok != syntax.Continue {
			return true
		}
		if br.Target == nil || br.Target == f {
			hasContinue = true
			return false
		}
		return true
	})
	if hasContinue {
		return false
	}
	return efBlockExitsLoop(f.Body.List, f)
}

// efBlockExitsLoop reports whether a statement list cannot fall through:
// its last statement always exits the loop f.
func efBlockExitsLoop(list []syntax.Stmt, f *syntax.ForStmt) bool {
	if len(list) == 0 {
		return false
	}
	return efStmtExitsLoop(list[len(list)-1], f)
}

// efStmtExitsLoop reports whether s always exits loop f through an
// unlabeled break targeting f or a return. Switches, selects, and nested
// loops capture unlabeled breaks, so they never count; labeled branches
// and gotos stay multi-iteration.
func efStmtExitsLoop(s syntax.Stmt, f *syntax.ForStmt) bool {
	switch s := s.(type) {
	case *syntax.BranchStmt:
		if s.Tok != syntax.Break || s.Label != nil {
			return false
		}
		return s.Target == nil || s.Target == f
	case *syntax.ReturnStmt:
		return true
	case *syntax.BlockStmt:
		return efBlockExitsLoop(s.List, f)
	case *syntax.IfStmt:
		if s.Else == nil {
			return false
		}
		return efStmtExitsLoop(s.Then, f) && efStmtExitsLoop(s.Else, f)
	case *syntax.LabeledStmt:
		return efStmtExitsLoop(s.Stmt, f)
	}
	return false
}

func (p *logosEFPass) lateCaptures(st *logosEFState, lit syntax.Node, inside map[*Var]bool) *logosEFState {
	if p.assigns == nil {
		p.collectAssigns()
	}
	unprove := func(st *logosEFState, k logosEFKey) *logosEFState {
		e, ok := st.m[k]
		if !ok {
			name := "its error"
			if n, ok := p.tracked[k]; ok {
				name = n
			}
			e = logosEFEntry{name: name, pos: lit.Pos()}
			// A capture with no live stores sees only the flow state's
			// pairing, which no later store can still rewrite past the
			// literal. Record it so a nil check inside the literal can
			// prove its own read.
			e.errKey = st.mayErr[k]
			return st.set(k, e)
		}
		if e.err == nil {
			return st
		}
		e.err = nil
		m := maps.Clone(st.m)
		m[k] = e
		return &logosEFState{m: m, may: st.may, mayErr: st.mayErr, mayAlt: st.mayAlt, mayBroke: st.mayBroke, brokeHere: st.brokeHere, cleanups: st.cleanups}
	}
	syntax.Inspect(lit, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Name:
			v, _ := p.check.Uses[n].(*Var)
			if v == nil || inside[v] {
				return true
			}
			k := logosEFKey{root: v}
			if _, ok := st.m[k]; ok {
				if st.may != nil && st.may[k] {
					st = unprove(st, k)
				}
				return true
			}
			hadMay := st.may != nil && st.may[k]
			if e, ok := p.seedEntry(k, lit); ok && p.seedAfter(k, lit) {
				st = st.set(k, e)
				if hadMay {
					st = unprove(st, k)
				}
			} else if hadMay {
				st = unprove(st, k)
			}
			for _, k2 := range p.trackedByRoot[v] {
				if k2.path == "" || !p.trackable(k2) || !p.seedAfter(k2, lit) {
					if k2.path == "" || !p.trackable(k2) {
						continue
					}
					if st.may == nil || !st.may[k2] {
						continue
					}
					if _, has := st.m[k2]; !has {
						st = unprove(st, k2)
					} else if st.may[k2] {
						st = unprove(st, k2)
					}
					continue
				}
				if _, has := st.m[k2]; !has {
					hadMay2 := st.may != nil && st.may[k2]
					if e, ok := p.seedEntry(k2, lit); ok {
						st = st.set(k2, e)
						if hadMay2 {
							st = unprove(st, k2)
						}
					} else if hadMay2 {
						st = unprove(st, k2)
					}
				} else if st.may != nil && st.may[k2] {
					st = unprove(st, k2)
				}
			}
		case *syntax.SelectorExpr, *syntax.IndexExpr:
			k, ok := p.rawKey(n.(syntax.Expr))
			if !ok || inside[k.root] {
				return true
			}
			if _, has := st.m[k]; has {
				if st.may != nil && st.may[k] {
					st = unprove(st, k)
				}
				return true
			}
			hadMaySel := st.may != nil && st.may[k]
			if e, tracked := p.seedEntry(k, lit); tracked && p.trackable(k) && p.seedAfter(k, lit) {
				st = st.set(k, e)
				if hadMaySel {
					st = unprove(st, k)
				}
			} else if hadMaySel && p.trackable(k) {
				st = unprove(st, k)
			}
			for _, k2 := range p.trackedByRoot[k.root] {
				if k2 == k || !logosEFPathUnder(k2.path, k.path) {
					continue
				}
				if !p.trackable(k2) || !p.seedAfter(k2, lit) {
					if p.trackable(k2) && st.may != nil && st.may[k2] {
						if _, has := st.m[k2]; !has {
							st = unprove(st, k2)
						} else {
							st = unprove(st, k2)
						}
					}
					continue
				}
				if _, has := st.m[k2]; !has {
					hadMay2 := st.may != nil && st.may[k2]
					if e, ok := p.seedEntry(k2, lit); ok {
						st = st.set(k2, e)
						if hadMay2 {
							st = unprove(st, k2)
						}
					} else if hadMay2 {
						st = unprove(st, k2)
					}
				} else if st.may != nil && st.may[k2] {
					st = unprove(st, k2)
				}
			}
		}
		return true
	})
	return st
}

// inlineFuncLit runs a directly invoked function literal synchronously:
// its body executes where it stands, so the caller observes the normal
// exit state, not a join with a path where the call never ran. Deferred
// calls registered inside run when the literal returns, before the
// caller continues, so they apply to the exit before it is returned.
// Arguments have already been checked in evaluation order. Definitions
// inside the literal start fresh on every invocation and never escape
// into the caller's flow state; captured writes do. Concurrent and
// escaping literals keep the conservative later path.
func (p *logosEFPass) inlineFuncLit(lit *syntax.FuncLit, st *logosEFState) *logosEFState {
	if lit.Body == nil || st == nil {
		return st
	}
	inside := p.defsIn(lit)
	saved := p.eff
	eff := &logosEFEffects{inline: true, inside: inside, assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
	p.eff = eff
	entry := st.withoutLocals(inside)
	if entry != nil {
		// Breaks the invocation establishes on its own returning paths
		// start from an empty set: the incoming cumulative history stays
		// in mayBroke, so a repeated break is distinguishable from an
		// inherited break plus a panic-path write.
		entry = entry.clearBrokeHere()
	}
	end := p.run(lit.Body, entry)
	p.eff = saved
	recovered := false
	if end == nil {
		// A panic the literal recovers lets the call return: keep the
		// conservative continuation instead of marking the caller dead.
		// The join below merges the recoverable panic exits so the
		// projection marks the unchecked results they still hold. A
		// cleanup that may recover on some path joins its exits even
		// when siblings unwind; an opaque recovery with no joinable
		// exit keeps later().
		if !p.litCanRecover(lit) && !p.litMayRecover(lit) {
			return nil
		}
		recovered = true
	}
	// A recovered panic exits through the literal's cleanups with the
	// pre-panic stores still visible: join those exits with the
	// ordinary ones before projecting onto caller-visible bindings.
	// Recovery counts only when a recover-capable cleanup was already
	// registered at the panic, or the literal holds an opaque one. A
	// may-recoverable cleanup joins too, so reads after a successful
	// conditional recovery keep their check.
	for _, pst := range eff.panicked {
		if p.panicCanRecover(pst, lit) || p.panicMayRecover(pst) {
			r := p.finishCleanups(pst, func(logosEFDeferredCall) bool { return true })
			if r != nil {
				end = logosEFJoin(end, r.withCleanups(st.cleanups))
			}
		}
	}
	if end == nil {
		return p.later(lit, lit.Body, st)
	}
	if eff.deferred != nil && !recovered {
		// A recovered exit already ran its cleanups in the join above;
		// running them again would model a second return.
		end = end.afterDeferred(eff.deferred)
	}
	if recovered || len(eff.assigned) != 0 || len(eff.created) != 0 || eff.deferred != nil {
		end = p.projectInvocationMay(st, end, lit, eff, recovered)
	}
	end = end.withoutLocals(inside)
	// A nested call starts from an empty per-invocation set so its exit
	// projection stays scoped to its own writes. Its empty exit must not
	// hide breaks the enclosing invocation already established: restore
	// caller breaks that survive in the cumulative history. A result the
	// nested call superseded drops its break, so only guards still in the
	// exit history return.
	if end != nil && len(st.brokeHere) != 0 {
		var restore map[logosEFKey][]logosEFKey
		for k, gs := range st.brokeHere {
			if inside[k.root] {
				continue
			}
			live, ok := end.mayBroke[k]
			if !ok {
				continue
			}
			for _, g := range gs {
				if inside[g.root] || !slices.Contains(live, g) || slices.Contains(end.brokeHere[k], g) {
					continue
				}
				if restore == nil {
					restore = make(map[logosEFKey][]logosEFKey)
				}
				restore[k] = append(restore[k], g)
			}
		}
		if len(restore) != 0 {
			end = end.unionBrokeHere(&logosEFState{brokeHere: restore}, inside)
		}
	}
	if saved != nil {
		for k := range eff.assigned {
			p.noteAssigned(k)
		}
		for k, v := range eff.created {
			p.noteCreated(k, v)
		}
		for k, errKey := range eff.may {
			if end != nil && !end.may[k] {
				continue
			}
			exitEk := errKey
			if end != nil {
				exitEk = end.mayErr[k]
			}
			p.noteMay(k, exitEk)
		}
	}
	return end
}

// withoutLocals projects an invocation state onto caller-visible keys.
// A captured result keeps its checked status, but an invocation-local
// error can no longer prove it after that invocation has returned.
func (s *logosEFState) withoutLocals(inside map[*Var]bool) *logosEFState {
	if s == nil {
		return nil
	}
	m, may, mayErr := s.m, s.may, s.mayErr
	changedM, changedMay, changedMayErr := false, false, false
	for k, e := range s.m {
		if !inside[k.root] && !inside[e.err] && !inside[e.errKey.root] {
			continue
		}
		if !changedM {
			m = maps.Clone(m)
			changedM = true
		}
		if inside[k.root] {
			delete(m, k)
			continue
		}
		if inside[e.err] {
			e.err = nil
		}
		if inside[e.errKey.root] {
			e.errKey = logosEFKey{}
		}
		m[k] = e
	}
	for k := range s.may {
		if inside[k.root] {
			if !changedMay {
				may = maps.Clone(may)
				changedMay = true
			}
			delete(may, k)
		}
	}
	for k, errKey := range s.mayErr {
		if inside[k.root] || inside[errKey.root] {
			if !changedMayErr {
				mayErr = maps.Clone(mayErr)
				changedMayErr = true
			}
			delete(mayErr, k)
		}
	}
	mayAlt := s.mayAlt
	changedAlt := false
	for k, gs := range s.mayAlt {
		if inside[k.root] {
			if !changedAlt {
				mayAlt = maps.Clone(mayAlt)
				changedAlt = true
			}
			delete(mayAlt, k)
			continue
		}
		var kept []logosEFKey
		narrowed := false
		for _, g := range gs {
			if inside[g.root] {
				narrowed = true
				continue
			}
			kept = append(kept, g)
		}
		if narrowed {
			if !changedAlt {
				mayAlt = maps.Clone(mayAlt)
				changedAlt = true
			}
			if len(kept) == 0 {
				delete(mayAlt, k)
			} else {
				mayAlt[k] = kept
			}
		}
	}
	mayBroke := s.mayBroke
	changedBroke := false
	for k, gs := range s.mayBroke {
		if inside[k.root] {
			if !changedBroke {
				mayBroke = maps.Clone(mayBroke)
				changedBroke = true
			}
			delete(mayBroke, k)
			continue
		}
		var kept []logosEFKey
		narrowed := false
		for _, g := range gs {
			if inside[g.root] {
				narrowed = true
				continue
			}
			kept = append(kept, g)
		}
		if narrowed {
			if !changedBroke {
				mayBroke = maps.Clone(mayBroke)
				changedBroke = true
			}
			if len(kept) == 0 {
				delete(mayBroke, k)
			} else {
				mayBroke[k] = kept
			}
		}
	}
	brokeHere := s.brokeHere
	changedHere := false
	for k, gs := range s.brokeHere {
		if inside[k.root] {
			if !changedHere {
				brokeHere = maps.Clone(brokeHere)
				changedHere = true
			}
			delete(brokeHere, k)
			continue
		}
		var kept []logosEFKey
		narrowed := false
		for _, g := range gs {
			if inside[g.root] {
				narrowed = true
				continue
			}
			kept = append(kept, g)
		}
		if narrowed {
			if !changedHere {
				brokeHere = maps.Clone(brokeHere)
				changedHere = true
			}
			if len(kept) == 0 {
				delete(brokeHere, k)
			} else {
				brokeHere[k] = kept
			}
		}
	}
	if !changedM && !changedMay && !changedMayErr && !changedAlt && !changedBroke && !changedHere {
		return s
	}
	return &logosEFState{m: m, may: may, mayErr: mayErr, mayAlt: mayAlt, mayBroke: mayBroke, brokeHere: brokeHere, cleanups: s.cleanups}
}

// litDefersRecover reports whether lit defers a recover-capable call: a
// named callee may call recover where the scan cannot see it, so it
// always counts; a literal callee counts when recover reports its body
// and the body does not always panic first. A ?-wrapped call cannot
// recover the enclosing panic, so it never counts, even when its body
// calls recover.
func (p *logosEFPass) litDefersRecover(lit *syntax.FuncLit, recover func(*syntax.BlockStmt) bool) bool {
	if lit.Body == nil {
		return false
	}
	hit := false
	syntax.Inspect(lit.Body, func(n syntax.Node) bool {
		if hit {
			return false
		}
		var call syntax.Expr
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.CallStmt:
			if n.Tok != syntax.Defer {
				return true
			}
			call = n.Call
		case *syntax.ScopeDeferStmt:
			call = n.Call
		case *syntax.ErrdeferStmt:
			call = n.Call
		default:
			return true
		}
		_, inner := unwrapDeferredCall(call)
		if _, ok := syntax.Unparen(call).(*syntax.TryExpr); ok {
			// Wrapped calls never recover: keep looking for a plain one.
		} else if inner == nil {
			hit = true
		} else if inner.Body != nil && recover(inner.Body) && !p.bodyAlwaysPanics(inner.Body) {
			hit = true
		}
		return true
	})
	return hit
}

// litCanRecover reports whether running lit can return after a panic: a
// plain call lit defers invokes recover on every normally completing
// cleanup path. An ordinary nested call and a recover in lit itself
// cannot recover lit's later panic.
func (p *logosEFPass) litCanRecover(lit *syntax.FuncLit) bool {
	return p.litDefersRecover(lit, func(body *syntax.BlockStmt) bool {
		return cleanupRecoversOnAllPaths(p, body)
	})
}

// litMayRecover reports whether running lit may return after a panic: a
// deferred cleanup may recover on some path even when siblings unwind.
// The join below keeps those reachable exits instead of marking the
// caller dead.
func (p *logosEFPass) litMayRecover(lit *syntax.FuncLit) bool {
	return p.litDefersRecover(lit, func(body *syntax.BlockStmt) bool {
		return cleanupMayRecover(p, body)
	})
}

// panicCleanupsRecover reports whether a cleanup already registered at
// the panic recovers it under recover: it walks the registrations in
// order, and a recovery defer registered after the panic never ran, so
// it cannot resume that path.
func (p *logosEFPass) panicCleanupsRecover(pst *logosEFState, recover func(*syntax.BlockStmt) bool) bool {
	for node := pst.cleanups; node != nil; node = node.next {
		if node.call.lit != nil {
			if node.call.lit.Body != nil && recover(node.call.lit.Body) && !p.bodyAlwaysPanics(node.call.lit.Body) {
				return true
			}
			continue
		}
		for _, call := range node.choice {
			if call.lit != nil && call.lit.Body != nil && recover(call.lit.Body) && !p.bodyAlwaysPanics(call.lit.Body) {
				return true
			}
		}
	}
	return false
}

// panicCanRecover reports whether the panic recorded in pst can resume
// the invocation: a cleanup already registered at the panic must be able
// to recover it, or the literal must hold an opaque recover-capable
// deferred call.
func (p *logosEFPass) panicCanRecover(pst *logosEFState, lit *syntax.FuncLit) bool {
	if p.panicCleanupsRecover(pst, func(body *syntax.BlockStmt) bool {
		return cleanupRecoversOnAllPaths(p, body)
	}) {
		return true
	}
	return p.litHasOpaqueRecover(lit)
}

// panicMayRecover reports whether a cleanup already registered at the
// panic may recover it on some path: the panic-edge facts rule out a
// conditional recovery that cannot execute, while a reachable one joins
// the caller continuation even when siblings unwind.
func (p *logosEFPass) panicMayRecover(pst *logosEFState) bool {
	return p.panicCleanupsRecover(pst, func(body *syntax.BlockStmt) bool {
		return cleanupMayRecover(p, body)
	})
}

// litHasOpaqueRecover reports whether lit defers a call the scan cannot
// see through: a named or otherwise non-literal callee may call recover,
// so those keep the conservative continuation. Unlike litCanRecover it
// says nothing about literal bodies, whose registration order the panic
// state decides.
func (p *logosEFPass) litHasOpaqueRecover(lit *syntax.FuncLit) bool {
	if lit.Body == nil {
		return false
	}
	hit := false
	syntax.Inspect(lit.Body, func(n syntax.Node) bool {
		if hit {
			return false
		}
		var call syntax.Expr
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.CallStmt:
			if n.Tok != syntax.Defer {
				return true
			}
			call = n.Call
		case *syntax.ScopeDeferStmt:
			call = n.Call
		case *syntax.ErrdeferStmt:
			call = n.Call
		default:
			return true
		}
		if _, ok := syntax.Unparen(call).(*syntax.TryExpr); ok {
			return true
		}
		_, inner := unwrapDeferredCall(call)
		if inner == nil {
			hit = true
		}
		return true
	})
	return hit
}

// bodyAlwaysPanics recognizes a straight-line path to a builtin panic.
// A branch, an early-return expression, or a cleanup may bypass that
// panic or recover it, so those bodies retain a possible continuation.
// Nested literal bodies cannot return from the containing invocation.
func (p *logosEFPass) bodyAlwaysPanics(body *syntax.BlockStmt) bool {
	for _, stmt := range body.List {
		switch stmt.(type) {
		case *syntax.EmptyStmt:
			continue
		case *syntax.AssignStmt, *syntax.DeclStmt, *syntax.ExprStmt:
		default:
			return false
		}
		linear := true
		syntax.Inspect(stmt, func(n syntax.Node) bool {
			if n == stmt {
				return true
			}
			switch n.(type) {
			case *syntax.FuncLit, *syntax.LambdaExpr:
				return false
			case *syntax.TryExpr, syntax.Stmt:
				linear = false
				return false
			}
			return linear
		})
		if !linear {
			return false
		}
		if expr, ok := stmt.(*syntax.ExprStmt); ok {
			if call, ok := syntax.Unparen(expr.X).(*syntax.CallExpr); ok {
				if name, ok := syntax.Unparen(call.Fun).(*syntax.Name); ok {
					if builtin, ok := p.check.Uses[name].(*Builtin); ok && builtin.Name() == "panic" {
						return true
					}
				}
			}
		}
	}
	return false
}

// cleanupRecoversOnAllPaths reports whether every path through body that
// completes normally executes a reached recover call. A recover under a
// condition, after a return, or inside an unexecuted branch leaves a
// normal path without one and does not count. Calls inside a nested
// literal do not count unless that literal is itself deferred, which the
// caller checks separately.
func cleanupRecoversOnAllPaths(p *logosEFPass, body *syntax.BlockStmt) bool {
	if body == nil {
		return false
	}
	cont, rec, ok := cleanupSeqRecovers(p, body.List, false)
	return ok && (!cont || rec)
}

func cleanupSeqRecovers(p *logosEFPass, list []syntax.Stmt, recovered bool) (cont, out, ok bool) {
	out = recovered
	for _, s := range list {
		c, r, o := cleanupStmtRecovers(p, s, out)
		if !o {
			return false, false, false
		}
		if !c {
			return false, false, true
		}
		out = r
	}
	return true, out, true
}

func cleanupStmtRecovers(p *logosEFPass, s syntax.Stmt, recovered bool) (cont, out, ok bool) {
	switch s := s.(type) {
	case *syntax.EmptyStmt:
		return true, recovered, true
	case *syntax.LabeledStmt:
		return cleanupStmtRecovers(p, s.Stmt, recovered)
	case *syntax.BlockStmt:
		if s == nil {
			return true, recovered, true
		}
		return cleanupSeqRecovers(p, s.List, recovered)
	case *syntax.BranchStmt:
		return false, recovered, recovered
	case *syntax.ReturnStmt:
		rec := recovered || cleanupExprRecovers(p, s.Results)
		return false, rec, rec
	case *syntax.ExprStmt:
		if call, isCall := syntax.Unparen(s.X).(*syntax.CallExpr); isCall {
			if name, isName := syntax.Unparen(call.Fun).(*syntax.Name); isName {
				if builtin, isBuiltin := p.check.Uses[name].(*Builtin); isBuiltin && builtin.Name() == "panic" {
					return false, recovered, true
				}
			}
		}
		return true, recovered || cleanupExprRecovers(p, s), true
	case *syntax.IfStmt:
		rec := recovered || cleanupExprRecovers(p, s.Init) || cleanupExprRecovers(p, s.Cond)
		if v, ok := logosEFConstBool(p, s.Cond); ok {
			if !v {
				ce, re, oe := cleanupElseRecovers(p, s.Else, rec)
				if !oe {
					return false, false, false
				}
				return ce, re, true
			}
			ct, rt, ot := cleanupElseRecovers(p, s.Then, rec)
			if !ot {
				return false, false, false
			}
			return ct, rt, true
		}
		ct, rt, ot := cleanupElseRecovers(p, s.Then, rec)
		ce, re, oe := cleanupElseRecovers(p, s.Else, rec)
		if !ot || !oe {
			return false, false, false
		}
		// Recovery inside a branch counts only on paths that continue
		// through it; a branch that ends drops out of the merge.
		return ct || ce, (!ct || rt) && (!ce || re), true
	case *syntax.ForStmt:
		rec := recovered || cleanupExprRecovers(p, s.Init) || cleanupExprRecovers(p, s.Cond)
		return true, rec, rec
	case *syntax.SwitchStmt:
		rec := recovered || cleanupExprRecovers(p, s.Init) || cleanupExprRecovers(p, s.Tag)
		return cleanupSwitchRecovers(p, s.Body, rec)
	case *syntax.SelectStmt:
		var bodies [][]syntax.Stmt
		hasDefault := false
		for _, c := range s.Body {
			if c.Comm == nil {
				hasDefault = true
			}
			bodies = append(bodies, c.Body)
		}
		return cleanupClausesRecovers(p, bodies, hasDefault, recovered)
	case *syntax.ConstIfStmt:
		rec := recovered || cleanupExprRecovers(p, s.Cond)
		if v, ok := logosEFConstBool(p, s.Cond); ok {
			if !v {
				ce, re, oe := cleanupElseRecovers(p, s.Else, rec)
				if !oe {
					return false, false, false
				}
				return ce, re, true
			}
			ct, rt, ot := cleanupElseRecovers(p, s.Then, rec)
			if !ot {
				return false, false, false
			}
			return ct, rt, true
		}
		ct, rt, ot := cleanupElseRecovers(p, s.Then, rec)
		ce, re, oe := cleanupElseRecovers(p, s.Else, rec)
		if !ot || !oe {
			return false, false, false
		}
		return ct || ce, (!ct || rt) && (!ce || re), true
	case *syntax.ConstSwitchStmt:
		rec := recovered || cleanupExprRecovers(p, s.Targ)
		var bodies [][]syntax.Stmt
		hasDefault := false
		for _, c := range s.Cases {
			if c.Default {
				hasDefault = true
			}
			bodies = append(bodies, c.Body)
		}
		return cleanupClausesRecovers(p, bodies, hasDefault, rec)
	case *syntax.ConstForStmt:
		rec := recovered || cleanupExprRecovers(p, s.Range)
		return true, rec, rec
	case *syntax.GroupStmt:
		rec := recovered || cleanupExprRecovers(p, s.Ctx) || cleanupExprRecovers(p, s.Limit)
		return true, rec, true
	case *syntax.GroupChild, *syntax.CallStmt, *syntax.ScopeDeferStmt, *syntax.ErrdeferStmt:
		return true, recovered, true
	case *syntax.SendStmt, *syntax.AssignStmt, *syntax.DeclStmt:
		return true, recovered || cleanupExprRecovers(p, s), true
	default:
		return true, recovered, recovered
	}
}

func cleanupElseRecovers(p *logosEFPass, e syntax.Stmt, recovered bool) (cont, out, ok bool) {
	if e == nil {
		// An absent branch falls through with the incoming recovery
		// state: it neither recovers nor blocks a later recover.
		return true, recovered, true
	}
	if b, isBlock := e.(*syntax.BlockStmt); isBlock {
		if b == nil {
			return true, recovered, true
		}
		return cleanupSeqRecovers(p, b.List, recovered)
	}
	return cleanupStmtRecovers(p, e, recovered)
}

func cleanupSwitchRecovers(p *logosEFPass, clauses []*syntax.CaseClause, recovered bool) (cont, out, ok bool) {
	var bodies [][]syntax.Stmt
	hasDefault := false
	for _, c := range clauses {
		if c.Cases == nil {
			hasDefault = true
		}
		bodies = append(bodies, c.Body)
	}
	return cleanupClausesRecovers(p, bodies, hasDefault, recovered)
}

// cleanupClausesRecovers merges the recovery result of every clause that
// continues: a clause that ends drops out of the merge. An unmatched path
// with no incoming recovery recovers nothing.
func cleanupClausesRecovers(p *logosEFPass, bodies [][]syntax.Stmt, hasDefault bool, recovered bool) (cont, out, ok bool) {
	if !hasDefault && !recovered {
		return false, false, false
	}
	out = hasDefault || recovered
	for _, body := range bodies {
		cc, rc, oc := cleanupSeqRecovers(p, body, recovered)
		if !oc {
			return false, false, false
		}
		cont = cont || cc
		if cc {
			out = out && rc
		}
	}
	return cont, out, true
}

func cleanupExprRecovers(p *logosEFPass, e syntax.Node) bool {
	if e == nil {
		return false
	}
	hit := false
	syntax.Inspect(e, func(n syntax.Node) bool {
		if hit {
			return false
		}
		switch n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		}
		if c, isCall := n.(*syntax.CallExpr); isCall {
			if f, isName := syntax.Unparen(c.Fun).(*syntax.Name); isName {
				if b, isBuiltin := p.check.Uses[f].(*Builtin); isBuiltin && b.Name() == "recover" {
					hit = true
					return false
				}
			}
		}
		return true
	})
	return hit
}

// logosEFConstBool reports the constant boolean value of e, if any.
// Only a reachable recovery counts: a constant-false condition is not a
// path, so recover behind it never resumes the caller.
func logosEFConstBool(p *logosEFPass, e syntax.Expr) (bool, bool) {
	if e == nil {
		return false, false
	}
	u := syntax.Unparen(e)
	if _, val, ok := p.check.logosChecked(u); ok && val != nil && val.Kind() == constant.Bool {
		return constant.BoolVal(val), true
	}
	if _, val, ok := p.check.logosChecked(e); ok && val != nil && val.Kind() == constant.Bool {
		return constant.BoolVal(val), true
	}
	if info, ok := p.check.untyped[u]; ok && info.val != nil && info.val.Kind() == constant.Bool {
		return constant.BoolVal(info.val), true
	}
	if info, ok := p.check.untyped[e]; ok && info.val != nil && info.val.Kind() == constant.Bool {
		return constant.BoolVal(info.val), true
	}
	return false, false
}

// cleanupMayRecover reports whether some path through body executes a
// reached recover call and then completes the body: that path resumes
// the caller when body runs as a deferred cleanup during unwinding. A
// recover call that no path can reach, or that only a panicking path
// reaches, resumes nothing. Calls inside a nested literal do not count
// unless that literal is itself deferred, which the caller checks
// separately.
func cleanupMayRecover(p *logosEFPass, body *syntax.BlockStmt) bool {
	if body == nil {
		return false
	}
	_, rec, _ := maySeqRecover(p, body.List)
	return rec
}

// maySeqRecover walks list in order. The result reports whether some path
// completes the list and whether such a path executed recover. A panic
// call starts fresh unwinding, so it clears the recovery seen so far on
// its path; a return ends its path but keeps a recovery it executed,
// since returning ends unwinding with the panic stopped.
func maySeqRecover(p *logosEFPass, list []syntax.Stmt) (completes, recovered, kills bool) {
	for _, s := range list {
		c, r, k := mayStmtRecover(p, s)
		if k {
			return false, false, true
		}
		recovered = recovered || r
		if !c {
			return false, recovered, false
		}
	}
	return true, recovered, false
}

// mayStmtRecover reports whether some path completes the statement and
// whether such a path executed recover. kills reports a fresh panic on
// every path through the statement: nothing before it on those paths
// can resume the caller.
func mayStmtRecover(p *logosEFPass, s syntax.Stmt) (completes, recovered, kills bool) {
	if s == nil {
		return true, false, false
	}
	switch s := s.(type) {
	case *syntax.EmptyStmt:
		return true, false, false
	case *syntax.LabeledStmt:
		return mayStmtRecover(p, s.Stmt)
	case *syntax.BlockStmt:
		if s == nil {
			return true, false, false
		}
		return maySeqRecover(p, s.List)
	case *syntax.BranchStmt:
		return false, false, false
	case *syntax.ReturnStmt:
		return false, cleanupExprRecovers(p, s.Results), false
	case *syntax.ExprStmt:
		if call, isCall := syntax.Unparen(s.X).(*syntax.CallExpr); isCall {
			if name, isName := syntax.Unparen(call.Fun).(*syntax.Name); isName {
				if builtin, isBuiltin := p.check.Uses[name].(*Builtin); isBuiltin && builtin.Name() == "panic" {
					return false, false, true
				}
			}
		}
		return true, cleanupExprRecovers(p, s), false
	case *syntax.IfStmt:
		rec := cleanupExprRecovers(p, s.Init) || cleanupExprRecovers(p, s.Cond)
		if v, ok := logosEFConstBool(p, s.Cond); ok {
			if !v {
				ce, re, ke := mayBranchRecover(p, s.Else)
				return ce, rec || re, ke
			}
			ct, rt, kt := mayBranchRecover(p, s.Then)
			return ct, rec || rt, kt
		}
		ct, rt, kt := mayBranchRecover(p, s.Then)
		ce, re, ke := mayBranchRecover(p, s.Else)
		return ct || ce, rec || rt || re, kt && ke
	case *syntax.ForStmt:
		rec := cleanupExprRecovers(p, s.Init) || cleanupExprRecovers(p, s.Cond) || cleanupExprRecovers(p, s.Post)
		if s.Body != nil {
			_, rb, _ := maySeqRecover(p, s.Body.List)
			rec = rec || rb
		}
		return true, rec, false
	case *syntax.SwitchStmt:
		rec := cleanupExprRecovers(p, s.Init) || cleanupExprRecovers(p, s.Tag)
		var bodies [][]syntax.Stmt
		hasDefault := false
		for _, c := range s.Body {
			if c.Cases == nil {
				hasDefault = true
			}
			bodies = append(bodies, c.Body)
		}
		return mayClausesRecover(p, bodies, hasDefault, rec)
	case *syntax.SelectStmt:
		var bodies [][]syntax.Stmt
		hasDefault := false
		for _, c := range s.Body {
			if c.Comm == nil {
				hasDefault = true
			}
			bodies = append(bodies, c.Body)
		}
		return mayClausesRecover(p, bodies, hasDefault, false)
	case *syntax.ConstIfStmt:
		rec := cleanupExprRecovers(p, s.Cond)
		if v, ok := logosEFConstBool(p, s.Cond); ok {
			if !v {
				ce, re, ke := mayBranchRecover(p, s.Else)
				return ce, rec || re, ke
			}
			ct, rt, kt := mayBranchRecover(p, s.Then)
			return ct, rec || rt, kt
		}
		ct, rt, kt := mayBranchRecover(p, s.Then)
		ce, re, ke := mayBranchRecover(p, s.Else)
		return ct || ce, rec || rt || re, kt && ke
	case *syntax.ConstSwitchStmt:
		rec := cleanupExprRecovers(p, s.Targ)
		var bodies [][]syntax.Stmt
		hasDefault := false
		for _, c := range s.Cases {
			if c.Default {
				hasDefault = true
			}
			bodies = append(bodies, c.Body)
		}
		return mayClausesRecover(p, bodies, hasDefault, rec)
	case *syntax.ConstForStmt:
		rec := cleanupExprRecovers(p, s.Range)
		return true, rec, false
	case *syntax.GroupStmt:
		rec := cleanupExprRecovers(p, s.Ctx) || cleanupExprRecovers(p, s.Limit)
		return true, rec, false
	case *syntax.GroupChild, *syntax.CallStmt, *syntax.ScopeDeferStmt, *syntax.ErrdeferStmt:
		return true, cleanupExprRecovers(p, s), false
	case *syntax.SendStmt, *syntax.AssignStmt, *syntax.DeclStmt:
		return true, cleanupExprRecovers(p, s), false
	default:
		return true, false, false
	}
}

func mayBranchRecover(p *logosEFPass, e syntax.Stmt) (completes, recovered, kills bool) {
	if e == nil {
		return true, false, false
	}
	if b, isBlock := e.(*syntax.BlockStmt); isBlock {
		if b == nil {
			return true, false, false
		}
		return maySeqRecover(p, b.List)
	}
	return mayStmtRecover(p, e)
}

// mayClausesRecover merges every clause that completes and reports whether
// any path resumes the caller. An unmatched path completes without
// recovering; it kills the recovery seen so far only when no path
// continues and none resumes.
func mayClausesRecover(p *logosEFPass, bodies [][]syntax.Stmt, hasDefault bool, rec bool) (completes, recovered, kills bool) {
	completes = !hasDefault
	recovered = rec
	kills = hasDefault
	for _, body := range bodies {
		cc, rc, kc := maySeqRecover(p, body)
		completes = completes || cc
		recovered = recovered || rc
		kills = kills && kc
	}
	return completes, recovered, kills
}

func (p *logosEFPass) later(lit syntax.Node, body *syntax.BlockStmt, st *logosEFState) *logosEFState {
	if body == nil || st == nil {
		return st
	}
	inside := p.defsIn(lit)
	saved := p.eff
	eff := &logosEFEffects{inside: inside, assigned: make(map[logosEFKey]bool), created: make(map[logosEFKey]string), may: make(map[logosEFKey]logosEFKey)}
	p.eff = eff
	in := p.capture(st)
	if p.carve != nil {
		if cs, ok := p.carve[lit]; ok {
			in = p.capture(cs)
		}
	}
	// An escaping or concurrent body runs outside the cleanup that
	// registers it: analyze it in ordinary mode so its own locals stay
	// silent, while captures keep their seeded checks. A deferred body
	// runs at exit under the cleanup, so it keeps the mode.
	suspended := false
	savedCleanup := p.inCleanup
	if savedCleanup > 0 && (saved == nil || saved.lit != lit) {
		p.inCleanup = 0
		suspended = true
	}
	end := p.run(body, p.lateCaptures(in, lit, inside))
	if suspended {
		p.inCleanup = savedCleanup
	}
	p.eff = saved
	if end != nil && eff.deferred != nil {
		end = end.afterDeferred(eff.deferred)
	}
	if saved != nil && saved.lit == lit {
		// The summary describes exactly this deferred literal: keep
		// its exit state so afterDeferred can tell marks the literal
		// still holds at return from ones it reset before returning.
		saved.exit = end
	}
	before := st
	for k := range eff.assigned {
		if k.path == "" {
			st = st.detach(k.root)
		}
		p.noteAssigned(k)
	}
	for k, errName := range eff.created {
		st = st.set(k, logosEFEntry{name: errName, pos: body.Pos()})
		p.noteCreated(k, errName)
	}
	for k, errKey := range eff.may {
		// Only the exit state's live marks describe values a later capture
		// can observe. A result the literal reset exports no mark and is
		// not recorded: recording it would resurrect the intermediate
		// store through afterDeferred. The write inventory in assigned
		// still invalidates overwritten pairings, and a live store with a
		// discarded error keeps its zero guard, so dead stores are dropped
		// without filtering on the zero key.
		exitEk := errKey
		if end != nil {
			if !end.may[k] {
				continue
			}
			exitEk = end.mayErr[k]
		}
		st = st.setMay(k)
		p.noteMay(k, exitEk)
	}
	// A literal that stores a result may run after a later capture
	// registers, so its may-reach marks join the outer flow. Keys
	// defined inside the literal stay local.
	if end != nil {
		for k := range end.may {
			if inside[k.root] {
				continue
			}
			st = st.setMay(k)
		}
	}
	// Guard breaks the literal establishes on its own paths join the
	// outer flow with its may-reach marks: a synchronously running
	// callback breaks the guard on a returning path of the enclosing
	// invocation. Keys defined inside the literal stay local, and a
	// callback that panics without recovery leaves no exit behind.
	if end != nil && len(end.brokeHere) != 0 {
		st = st.unionBrokeHere(end, inside)
	}
	return st.literalPairings(before, end, eff)
}

// afterDeferred applies the writes of literals deferred inside a literal
// to its exit state: they run when the literal returns, so a reset in its
// body cannot hide them. When the summary describes exactly one deferred
// call, only marks the call still holds at return reach the later capture,
// and a pairing the call's exit still holds survives; with several calls
// the landing order is unknown, so every written key is marked and every
// touched pairing still drops.
func (s *logosEFState) afterDeferred(d *logosEFEffects) *logosEFState {
	may := maps.Clone(s.may)
	if may == nil {
		may = make(map[logosEFKey]bool, len(d.may))
	}
	if exit := d.exit; exit != nil {
		// A result the single deferred call reset before returning
		// exports no mark: only the exit state's marks describe
		// values a later capture can observe.
		for k := range d.may {
			if exit.may[k] {
				may[k] = true
			}
		}
	} else {
		for k := range d.may {
			may[k] = true
		}
	}
	// Marks a stashed callback argument established run when the deferred
	// body invokes the callback at exit, after the body: the body's exit
	// cannot have reset them away.
	for k := range d.argMay {
		may[k] = true
	}
	mayErr := maps.Clone(s.mayErr)
	for k, ek := range s.mayErr {
		if d.writes(k) || d.writes(ek) {
			// A single deferred call whose exit still pairs the
			// result with this error rewrites both together on every
			// path, so the pairing survives; several calls land in
			// unknown order and the pairing still drops.
			if exit := d.exit; exit != nil {
				if x, ok := exit.mayErr[k]; ok && x == ek {
					continue
				}
			}
			delete(mayErr, k)
		}
	}
	m := s.m
	cloned := false
	clone := func() {
		if !cloned {
			m = maps.Clone(s.m)
			cloned = true
		}
	}
	for k, e := range s.m {
		if e.proven {
			continue
		}
		if e.err != nil && d.writes(logosEFKey{root: e.err}) {
			// A deferred write replaces the guarding error, so no check
			// can validate the value: keep an entry nothing discharges.
			clone()
			m[k] = logosEFEntry{name: e.name, pos: e.pos}
			continue
		}
		if e.errKey != (logosEFKey{}) && d.writes(e.errKey) {
			// A deferred write breaks a seeding agreement the same way.
			clone()
			e.errKey = logosEFKey{}
			m[k] = e
		}
	}
	// Vetoed possible guards do not cross a deferred boundary: the
	// deferred summary cannot say which vetoed guard its writes broke,
	// so later paths keep the current fail-silent behavior there. Broken
	// records drop with the sets they came from.
	return &logosEFState{m: m, may: may, mayErr: mayErr, mayAlt: nil, mayBroke: nil, cleanups: s.cleanups}
}

// literalPairings joins the caller's error pairings, held in before, with
// the pairings a literal leaves at exit. The literal may run where it
// stands, later, or never. A caller pairing survives when the exit keeps
// it, or when the literal neither wrote its error nor stored the result.
// An exit pairing survives only when the caller holds nothing unchecked
// for the result, so a check on either error never proves a value the
// other path stored.
func (s *logosEFState) literalPairings(before, end *logosEFState, eff *logosEFEffects) *logosEFState {
	exit := eff.may
	if end != nil {
		exit = end.mayErr
	}
	var out map[logosEFKey]logosEFKey
	keep := func(k, ek logosEFKey) {
		if out == nil {
			out = make(map[logosEFKey]logosEFKey)
		}
		out[k] = ek
	}
	for k, ek := range before.mayErr {
		if x, ok := exit[k]; ok && x == ek {
			keep(k, ek)
			continue
		}
		_, stored := eff.may[k]
		_, created := eff.created[k]
		if !stored && !created && !eff.writes(ek) && (end == nil || !end.may[k]) {
			keep(k, ek)
		}
	}
	for k, ek := range exit {
		if _, ok := before.mayErr[k]; ok {
			continue
		}
		if ek == (logosEFKey{}) || eff.inside[k.root] || eff.inside[ek.root] || before.unchecked(k) {
			continue
		}
		keep(k, ek)
	}
	if maps.Equal(out, s.mayErr) && len(s.mayAlt) == 0 && len(s.mayBroke) == 0 {
		return s
	}
	// Vetoed possible guards survive where no kept pairing governs the
	// result: an unrelated closure that pairs another result must not
	// let a later literal overwrite a forgotten guard silently.
	mayAlt := s.mayAlt
	mayBroke := s.mayBroke
	if len(out) != 0 && (len(mayAlt) != 0 || len(mayBroke) != 0) {
		kept := false
		for k := range out {
			if _, ok := mayAlt[k]; ok {
				kept = true
				break
			}
			if _, ok := mayBroke[k]; ok {
				kept = true
				break
			}
		}
		if kept {
			if len(mayAlt) != 0 {
				mayAlt = maps.Clone(mayAlt)
				for k := range out {
					delete(mayAlt, k)
				}
				if len(mayAlt) == 0 {
					mayAlt = nil
				}
			}
			if len(mayBroke) != 0 {
				mayBroke = maps.Clone(mayBroke)
				for k := range out {
					delete(mayBroke, k)
				}
				if len(mayBroke) == 0 {
					mayBroke = nil
				}
			}
		}
	}
	return &logosEFState{m: s.m, may: s.may, mayErr: out, mayAlt: mayAlt, mayBroke: mayBroke, brokeHere: s.brokeHere, cleanups: s.cleanups}
}

// logosEFParentVisitor records the direct parent of every node it walks.
// Walk calls Visit(nil) after each node's children, so the stack stays
// balanced without a post-order hook.
type logosEFParentVisitor struct {
	stack   []syntax.Node
	parents map[syntax.Node]syntax.Node
}

func (v *logosEFParentVisitor) Visit(n syntax.Node) syntax.Visitor {
	if n == nil {
		v.stack = v.stack[:len(v.stack)-1]
		return v
	}
	if len(v.stack) > 0 {
		if _, ok := v.parents[n]; !ok {
			v.parents[n] = v.stack[len(v.stack)-1]
		}
	}
	v.stack = append(v.stack, n)
	return v
}

// litParent returns the direct parent of n in the analyzed function body,
// skipping parentheses. It builds the map once per pass.
func (p *logosEFPass) litParent(n syntax.Node) syntax.Node {
	if p.litParents == nil {
		v := &logosEFParentVisitor{parents: make(map[syntax.Node]syntax.Node)}
		syntax.Walk(p.body, v)
		p.litParents = v.parents
	}
	par := p.litParents[n]
	for {
		un, ok := par.(*syntax.ParenExpr)
		if !ok {
			return par
		}
		par = p.litParents[un]
	}
}

// litValueEscapes reports whether an expression lambda is stored as a value
// instead of running where it stands: an assignment, declaration, or return
// carries it past the cleanup that registers it, so its body runs later in
// ordinary mode. A call argument or an immediately invoked lambda runs
// synchronously and keeps the cleanup mode.
func (p *logosEFPass) litValueEscapes(lam *syntax.LambdaExpr) bool {
	switch p.litParent(lam).(type) {
	case *syntax.AssignStmt, *syntax.VarDecl, *syntax.ReturnStmt:
		return true
	}
	return false
}

// cleanupCallsBoundVar reports whether a synchronous call in the cleanup
// holding lam can invoke lam's value: the binding must reach the call
// with no unconditional replacement between them. A call before the
// binding, or after the variable is rebound, reaches another value. A
// conditional reassignment keeps the conservative answer. A local the
// cleanup invokes with lam's value runs in cleanup mode; a binding saved
// without such a call runs later in ordinary mode.
func (p *logosEFPass) cleanupCallsBoundVar(lam *syntax.LambdaExpr) bool {
	var bound *Var
	var bind syntax.Node
	switch par := p.litParent(lam).(type) {
	case *syntax.AssignStmt:
		for _, l := range syntax.UnpackListExpr(par.Lhs) {
			if v := p.varOf(l); v != nil {
				bound = v
				break
			}
		}
		bind = par
	case *syntax.VarDecl:
		for _, id := range par.NameList {
			if v, _ := p.check.Defs[id].(*Var); v != nil {
				bound = v
				break
			}
		}
		bind = par
	default:
		return false
	}
	if bound == nil {
		return false
	}
	var outer *syntax.FuncLit
	for n := p.litParent(lam); n != nil; {
		if fl, ok := n.(*syntax.FuncLit); ok {
			outer = fl
			break
		}
		n = p.litParent(n)
	}
	if outer == nil || outer.Body == nil {
		return false
	}
	w := &logosEFBoundScan{p: p, bound: bound, bind: bind}
	found, _, _ := w.scanList(outer.Body.List, false, false)
	return found
}

// logosEFBoundScan attributes synchronous calls of one variable to the
// lambda value bound to it, threading the binding state through the
// cleanup body in order.
type logosEFBoundScan struct {
	p     *logosEFPass
	bound *Var
	bind  syntax.Node
}

// scanList threads the binding state through list in order: live reports
// the bound variable holds the lambda value, maybe that a conditional
// assignment may hold it. It reports whether a synchronous call can
// invoke the lambda value.
func (w *logosEFBoundScan) scanList(list []syntax.Stmt, live, maybe bool) (found, liveOut, maybeOut bool) {
	liveOut, maybeOut = live, maybe
	for _, s := range list {
		var f bool
		f, liveOut, maybeOut = w.scanStmt(s, liveOut, maybeOut)
		if f {
			return true, liveOut, maybeOut
		}
	}
	return false, liveOut, maybeOut
}

func (w *logosEFBoundScan) scanStmt(s syntax.Stmt, live, maybe bool) (found, liveOut, maybeOut bool) {
	if s == nil {
		return false, live, maybe
	}
	if w.stmtBinds(s) {
		// The binding completes before the rest of this statement, so
		// calls in it see the old value and the lambda value holds
		// after it.
		if w.scanCalls(s, live, maybe) {
			return true, true, false
		}
		return false, true, false
	}
	switch s := s.(type) {
	case *syntax.BlockStmt:
		if s == nil {
			return false, live, maybe
		}
		return w.scanList(s.List, live, maybe)
	case *syntax.LabeledStmt:
		return w.scanStmt(s.Stmt, live, maybe)
	case *syntax.IfStmt:
		var f bool
		// An initializer runs before the condition and the branches,
		// so a binding it establishes reaches calls inside them.
		f, live, maybe = w.scanStmt(s.Init, live, maybe)
		if f {
			return true, live, maybe
		}
		if w.scanCalls(s.Cond, live, maybe) {
			return true, live, maybe
		}
		ft, lt, mt := w.scanBranch(s.Then, live, maybe)
		fe, le, me := w.scanBranch(s.Else, live, maybe)
		// The lambda value survives only where every arm keeps it; a
		// split keeps the conservative answer.
		return ft || fe, lt && le, mt || me || lt != le
	case *syntax.ReturnStmt:
		return w.scanCalls(s, live, maybe), live, maybe
	case *syntax.BranchStmt:
		return false, live, maybe
	default:
		if w.scanCalls(s, live, maybe) {
			return true, live, maybe
		}
		if w.directAssignsBound(s) {
			// An unconditional replacement drops the lambda value.
			return false, false, false
		}
		if !w.assignsBound(s) {
			return false, live, maybe
		}
		// An assignment inside may establish the value partway through,
		// so attribute calls conservatively while keeping prior state.
		if w.scanCalls(s, false, true) {
			return true, live, true
		}
		return false, live, true
	}
}

func (w *logosEFBoundScan) scanBranch(e syntax.Stmt, live, maybe bool) (found, liveOut, maybeOut bool) {
	if e == nil {
		return false, live, maybe
	}
	if b, ok := e.(*syntax.BlockStmt); ok {
		if b == nil {
			return false, live, maybe
		}
		return w.scanList(b.List, live, maybe)
	}
	return w.scanStmt(e, live, maybe)
}

// scanCalls reports whether n holds a synchronous call of the bound
// variable that the lambda value can reach. Bodies of nested literals
// and deferred or spawned calls do not run synchronously, so the scan
// skips them exactly as the former whole-body scan did.
func (w *logosEFBoundScan) scanCalls(n syntax.Node, live, maybe bool) bool {
	if n == nil || (!live && !maybe) {
		return false
	}
	hit := false
	syntax.Inspect(n, func(x syntax.Node) bool {
		if hit {
			return false
		}
		switch x := x.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.CallStmt:
			if x.Tok == syntax.Defer || x.Tok == syntax.Go {
				return false
			}
			return true
		case *syntax.CallExpr:
			if id, ok := syntax.Unparen(x.Fun).(*syntax.Name); ok {
				if v, _ := w.p.check.Uses[id].(*Var); v == w.bound {
					hit = true
					return false
				}
			}
			return true
		}
		return true
	})
	return hit
}

// stmtBinds reports whether s is the statement that binds the lambda: the
// binding itself, or a declaration statement wrapping it. A bare `var`
// declaration is a DeclStmt holding the VarDecl, never the VarDecl alone.
func (w *logosEFBoundScan) stmtBinds(s syntax.Stmt) bool {
	if s == w.bind {
		return true
	}
	if d, ok := s.(*syntax.DeclStmt); ok {
		for _, decl := range d.DeclList {
			if decl == w.bind {
				return true
			}
		}
	}
	return false
}

// directAssignsBound reports whether s itself unconditionally assigns the
// bound variable to another value.
func (w *logosEFBoundScan) directAssignsBound(s syntax.Stmt) bool {
	if w.stmtBinds(s) {
		return false
	}
	switch s := s.(type) {
	case *syntax.AssignStmt:
		for _, l := range syntax.UnpackListExpr(s.Lhs) {
			if v := w.p.varOf(l); v == w.bound {
				return true
			}
		}
	case *syntax.DeclStmt:
		for _, decl := range s.DeclList {
			if vd, ok := decl.(*syntax.VarDecl); ok {
				for _, id := range vd.NameList {
					if v, _ := w.p.check.Defs[id].(*Var); v == w.bound {
						return true
					}
				}
			}
		}
	}
	return false
}

// assignsBound reports whether s holds a nested assignment of the bound
// variable. The binding statement itself never counts.
func (w *logosEFBoundScan) assignsBound(s syntax.Stmt) bool {
	if w.stmtBinds(s) {
		return false
	}
	hit := false
	syntax.Inspect(s, func(n syntax.Node) bool {
		if hit {
			return false
		}
		switch n := n.(type) {
		case *syntax.FuncLit, *syntax.LambdaExpr:
			return false
		case *syntax.AssignStmt:
			for _, l := range syntax.UnpackListExpr(n.Lhs) {
				if v := w.p.varOf(l); v == w.bound {
					hit = true
					return false
				}
			}
		case *syntax.VarDecl:
			// A `var` binding nested in a loop or clause body
			// establishes the value for later calls the same way an
			// assignment does.
			for _, id := range n.NameList {
				if v, _ := w.p.check.Defs[id].(*Var); v == w.bound {
					hit = true
					return false
				}
			}
		}
		return !hit
	})
	return hit
}
func (p *logosEFPass) lambda(lam *syntax.LambdaExpr, st *logosEFState) *logosEFState {
	body, isBlock := lam.Body.(*syntax.BlockStmt)
	if p.check.logosInPlace[lam] {
		return p.inPlace(lam, st)
	}
	if isBlock {
		return p.later(lam, body, st)
	}
	if p.inCleanup > 0 && p.litValueEscapes(lam) && !p.cleanupCallsBoundVar(lam) {
		// An escaping expression body runs after the cleanup that
		// registers it, not under it: analyze it in ordinary mode so
		// its own locals stay silent, while capture checks remain
		// through lateCaptures. A local the cleanup calls before it
		// returns runs in cleanup mode and keeps the check.
		saved := p.inCleanup
		p.inCleanup = 0
		p.expr(lam.Body, p.lateCaptures(p.capture(st), lam, p.defsIn(lam)))
		p.inCleanup = saved
		return st
	}
	p.expr(lam.Body, p.lateCaptures(p.capture(st), lam, p.defsIn(lam)))
	return st
}

func (p *logosEFPass) inPlace(lam *syntax.LambdaExpr, st *logosEFState) *logosEFState {
	in := st
	for {
		var end *logosEFState
		if body, ok := lam.Body.(*syntax.BlockStmt); ok {
			end = p.run(body, in)
		} else {
			end = p.expr(lam.Body, in)
		}
		next := logosEFJoin(st, end)
		if logosEFSame(next, in) {
			return in
		}
		in = next
	}
}
