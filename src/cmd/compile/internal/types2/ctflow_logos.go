// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"go/constant"
	"go/token"
	"maps"
)

type logosCtFlow struct {
	info      *Info
	checks    *logosCtAssertionChecks
	reads     map[logosCtRead]Type
	locals    map[*Var]bool
	capture   *logosCtStep
	labels    map[string]*logosCtFlowLabel
	loopExits []*logosCtBlock
	returns   *logosCtBlock
}

type logosCtFact struct {
	typ    Type
	fields map[string]Type
}

type logosCtValues map[*Var]logosCtFact

type logosCtBlock struct {
	in      logosCtValues
	steps   []logosCtStep
	next    []logosCtFlowEdge
	settled bool
	queued  bool
}

type logosCtFlowEdge struct {
	to        *logosCtBlock
	checkOnly bool
	loopTail  bool
	guard     *Var
	field     string
	absent    bool
}

type logosCtStep struct {
	exposed       map[*Var]bool
	mutatedHolder *Var
	reads         []logosCtRead
	writes        []logosCtWrite
	forget        bool
}

type logosCtWrite struct {
	logosCtFact
	dst       *Var
	src       logosCtSlot
	field     string
	refine    bool
	decl      bool
	temporary bool
	wrap      bool
	asserted  *Interface
	prepared  logosCtFields
}

type logosCtJumps struct {
	exit, post, fall *logosCtBlock
}

type logosCtFlowLabel struct {
	entry logosCtBlock
	logosCtJumps
}

func (b *logosCtBlock) link(next *logosCtBlock) {
	b.next = append(b.next, logosCtFlowEdge{to: next})
}

func (b *logosCtBlock) checkOnly(next *logosCtBlock) {
	b.next = append(b.next, logosCtFlowEdge{to: next, checkOnly: true})
}

func (f *logosCtFlow) terminate(b *logosCtBlock) *logosCtBlock {
	for _, exit := range f.loopExits {
		b.next = append(b.next, logosCtFlowEdge{to: exit, loopTail: true})
	}
	return b.tail()
}

func (b *logosCtBlock) tail() *logosCtBlock {
	next := new(logosCtBlock)
	b.checkOnly(next)
	return next
}

func (fact logosCtFact) commonFields(incoming logosCtFact) map[string]Type {
	var kept map[string]Type
	for field, typ := range fact.fields {
		if incoming.fields[field] != typ {
			if kept == nil {
				kept = maps.Clone(fact.fields)
			}
			delete(kept, field)
		}
	}
	if kept == nil {
		return fact.fields
	}
	return kept
}

func (b *logosCtBlock) meet(from logosCtValues) bool {
	if b.in == nil {
		b.in = maps.Clone(from)
		return true
	}
	changed := false
	for v, fact := range b.in {
		if fact.typ == nil {
			continue
		}
		incoming := from[v]
		if incoming.typ == nil || fact.typ != incoming.typ && !Identical(fact.typ, incoming.typ) {
			delete(b.in, v)
			changed = true
		} else if kept := fact.commonFields(incoming); len(kept) != len(fact.fields) {
			fact.fields = kept
			b.in[v] = fact
			changed = true
		}
	}
	for v, fact := range from {
		if _, seen := b.in[v]; fact.typ == nil && !seen {
			b.in[v] = logosCtFact{}
			changed = true
		}
	}
	return changed
}

func (f *logosCtFlow) run(body syntax.Node) {
	f.locals = make(map[*Var]bool)
	entry := &logosCtBlock{in: make(logosCtValues)}
	if s, ok := body.(syntax.Stmt); ok {
		f.stmt(entry, s, logosCtJumps{})
	} else {
		f.eval(entry, body)
	}
	pending := f.solve([]*logosCtBlock{entry}, nil)
	f.capture = nil
	for len(pending) != 0 {
		i := len(pending) - 1
		var work []*logosCtBlock
		for _, seed := range pending[i] {
			work = seed.enqueue(work)
		}
		pending[i] = nil
		pending = f.solve(work, pending[:i])
	}
}

type logosCtSeed struct {
	to     *logosCtBlock
	values logosCtValues
}

func (s logosCtSeed) enqueue(work []*logosCtBlock) []*logosCtBlock {
	b := s.to
	if b.settled || !b.meet(s.values) || b.queued {
		return work
	}
	b.queued = true
	return append(work, b)
}

func (f *logosCtFlow) solve(work []*logosCtBlock, pending [][]logosCtSeed) [][]logosCtSeed {
	var tails, checks []logosCtSeed
	for i := 0; i < len(work); i++ {
		b := work[i]
		b.queued = false
		out := f.transfer(b)
		for _, edge := range b.next {
			next := edge.to
			if next.settled || len(next.steps) == 0 && len(next.next) == 0 {
				continue
			}
			seed := logosCtSeed{next, out}
			switch {
			case edge.loopTail:
				tails = append(tails, seed)
			case edge.checkOnly || !edge.enabled(out):
				checks = append(checks, seed)
			default:
				work = seed.enqueue(work)
			}
		}
	}
	for _, b := range work {
		b.settled = true
	}
	if len(checks) != 0 {
		pending = append(pending, checks)
	}
	if len(tails) != 0 {
		pending = append(pending, tails)
	}
	return pending
}

func (f *logosCtFlow) transfer(b *logosCtBlock) logosCtValues {
	if len(b.steps) == 0 {
		return b.in
	}
	values := maps.Clone(b.in)
	for _, step := range b.steps {
		if step.forget {
			maps.DeleteFunc(values, func(_ *Var, fact logosCtFact) bool { return fact.typ != nil })
		}
		for v := range step.exposed {
			values[v] = logosCtFact{}
			if !f.locals[v] && f.capture != nil {
				f.capture.expose(v)
			}
		}
		if v := step.mutatedHolder; v != nil {
			fact := values[v]
			if fact.fields != nil {
				fact.fields = nil
				values[v] = fact
			}
		}
		for _, use := range step.reads {
			v, _ := use.info.Uses[use.name].(*Var)
			f.reads[use] = values[v].typ
		}
		step.assign(values)
	}
	return values
}

func (step logosCtStep) assign(values logosCtValues) {
	for i, w := range step.writes {
		if w.prepared != nil {
			step.writes[i].fields = w.prepared.snapshot(values)
		}
		if w.src.v != nil {
			step.writes[i].logosCtFact = w.src.load(values)
			if w.wrap {
				step.writes[i].typ = Typ[Bool]
			}
			if w.temporary {
				delete(values, w.src.v)
			}
		}
	}
	for _, w := range step.writes {
		if old, present := values[w.dst]; !w.decl && present && (old.typ == nil || w.refine && old.typ == w.typ) {
			continue
		}
		if w.field != "" {
			values.storeField(w)
			continue
		}
		if w.typ == nil || w.asserted != nil && !Implements(w.typ, w.asserted) {
			delete(values, w.dst)
		} else {
			values[w.dst] = w.logosCtFact
		}
	}
}

func (values logosCtValues) storeField(w logosCtWrite) {
	holder := values[w.dst]
	if holder.fields[w.field] == w.typ {
		return
	}
	holder.typ = Typ[Bool]
	if holder.fields == nil {
		holder.fields = make(map[string]Type)
	} else {
		holder.fields = maps.Clone(holder.fields)
	}
	if w.typ == nil {
		delete(holder.fields, w.field)
	} else {
		holder.fields[w.field] = w.typ
	}
	values[w.dst] = holder
}

func (step *logosCtStep) expose(v *Var) {
	if step.exposed == nil {
		step.exposed = make(map[*Var]bool)
	}
	step.exposed[v] = true
}

func logosCtTrackedVar(obj Object) *Var {
	v, _ := obj.(*Var)
	if v == nil {
		return nil
	}
	if logosAsOption(v.Type()) != nil && (v.Kind() == LocalVar || v.Kind() == ParamVar || v.Kind() == ResultVar) {
		return v
	}
	if v.Kind() == LocalVar && (IsInterface(v.Type()) || logosCtPointer(v.Type()) || logosCtCallbackStruct(v.Type()) != nil) {
		return v
	}
	return nil
}

func logosCtAssignedValue(values []syntax.Expr, i, count int) syntax.Expr {
	if len(values) != count {
		return nil
	}
	return values[i]
}

func (f *logosCtFlow) write(step *logosCtStep, name *syntax.Name, rhs syntax.Expr) *logosCtWrite {
	v := logosCtTrackedVar(f.info.ObjectOf(name))
	if v == nil {
		return nil
	}
	decl := f.info.Defs[name] == v
	if decl {
		f.locals[v] = true
	} else if !f.locals[v] && (v.Kind() != ParamVar && v.Kind() != ResultVar || f.capture != nil) {
		step.expose(v)
		return nil
	}
	w := logosCtWrite{dst: v, decl: decl}
	var source *syntax.Name
	if opt := logosAsOption(v.Type()); opt != nil {
		w.typ, w.src = f.optionSource(opt, rhs)
	} else if logosCtPointer(v.Type()) {
		w.typ, w.src = f.pointerSource(rhs)
	} else if logosCtCallbackStruct(v.Type()) != nil {
		w.typ = Typ[Bool]
		source, _ = syntax.Unparen(rhs).(*syntax.Name)
	} else {
		w.typ, source = logosCtSource(f.info, rhs)
	}
	if source != nil {
		w.src.v, _ = f.info.Uses[source].(*Var)
	}
	w.wrap = w.src.v != nil && w.typ == Typ[Bool]
	step.writes = append(step.writes, w)
	return &step.writes[len(step.writes)-1]
}

func (f *logosCtFlow) store(b *logosCtBlock, lhs, rhs syntax.Expr) {
	var step logosCtStep
	names, values := syntax.UnpackListExpr(lhs), syntax.UnpackListExpr(rhs)
	for i, e := range names {
		if name, ok := syntax.Unparen(e).(*syntax.Name); ok {
			f.write(&step, name, logosCtAssignedValue(values, i, len(names)))
		} else if sel, ok := syntax.Unparen(e).(*syntax.SelectorExpr); ok {
			f.writeField(&step, sel, logosCtAssignedValue(values, i, len(names)))
		}
	}
	b.add(step)
}

func (f *logosCtFlow) skippedWrite(w *logosCtWrite, left syntax.Expr, results Type, i int) logosCtWrite {
	dst := w.dst.Type()
	if w.field != "" {
		dst = f.info.TypeOf(left)
	}
	if tuple, ok := results.(*Tuple); ok && i < tuple.Len() {
		results = tuple.At(i).Type()
	}
	if dst == nil {
		return *w
	}
	opt := logosAsOption(dst)
	if opt == nil {
		return *w
	}
	if results != nil && Identical(results, opt.Elem) {
		w.typ = Typ[Bool]
		return *w
	}
	skip := *w
	skip.typ = Typ[UntypedNil]
	return skip
}

func logosCtAssignList[L syntax.Expr](f *logosCtFlow, b *logosCtBlock, lhs []L, rhs syntax.Expr) *logosCtBlock {
	values := syntax.UnpackListExpr(rhs)
	try, _ := syntax.Unparen(rhs).(*syntax.TryExpr)
	var skipped *logosCtBlock
	var results Type
	if try != nil {
		b, skipped = f.evalTry(b, try.X)
		if skipped != nil {
			results = f.info.TypeOf(try)
		}
	} else if len(lhs) != len(values) {
		b = f.eval(b, rhs)
	}
	var step, skip logosCtStep
	for i, left := range lhs {
		value := logosCtAssignedValue(values, i, len(lhs))
		var fields logosCtFields
		if try == nil {
			b, fields = f.evalAssigned(b, left, value)
		}
		var asserted *Interface
		if i == 0 && len(lhs) == 2 && len(values) == 1 {
			if a, ok := syntax.Unparen(values[0]).(*syntax.AssertExpr); ok && a.Type != nil {
				if t := f.info.TypeOf(a.Type); t != nil && isNonTypeParamInterface(t) {
					asserted = t.Underlying().(*Interface)
					value = a.X
				}
			}
		}
		var w *logosCtWrite
		switch dst := syntax.Unparen(left).(type) {
		case *syntax.SelectorExpr:
			w = f.writeField(&step, dst, value)
		case *syntax.Name:
			w = f.write(&step, dst, value)
		}
		if w == nil {
			continue
		}
		w.asserted = asserted
		w.prepared = fields
		if skipped != nil {
			skip.writes = append(skip.writes, f.skippedWrite(w, left, results, i))
		}
		if rhs == nil && w.decl && logosAsOption(w.dst.Type()) != nil {
			w.typ = Typ[UntypedNil]
		}
		if w.src.v != nil && i+1 < len(values) {
			w.src = logosCtSlot{v: b.save(w.src)}
			w.temporary = true
		}
	}
	b.add(step)
	if skipped != nil {
		skip.exposed = step.exposed
		skipped.add(skip)
	}
	if try != nil && (f.returns != nil || skipped != nil) {
		return f.propagate(b, skipped)
	}
	return b
}

func (f *logosCtFlow) declare(b *logosCtBlock, decls []syntax.Decl) *logosCtBlock {
	for _, d := range decls {
		v, ok := d.(*syntax.VarDecl)
		if !ok {
			b = f.observe(b, d)
			continue
		}
		b = f.observe(b, v.Type)
		b = logosCtAssignList(f, b, v.NameList, v.Values)
	}
	return b
}

func (b *logosCtBlock) add(step logosCtStep) {
	if step.mutatedHolder != nil || step.forget || len(step.exposed)+len(step.reads)+len(step.writes) != 0 {
		b.steps = append(b.steps, step)
	}
}

func (f *logosCtFlow) read(step *logosCtStep, n *syntax.Name) {
	use := logosCtRead{f.info, n}
	if _, needed := f.reads[use]; needed {
		step.reads = append(step.reads, use)
	}
}

func (f *logosCtFlow) observe(b *logosCtBlock, n syntax.Node) *logosCtBlock {
	if n == nil {
		return b
	}
	var step logosCtStep
	syntax.Inspect(n, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Name:
			f.read(&step, n)
		case *syntax.SwitchExpr, *syntax.FuncLit, *syntax.LambdaExpr:
			b.add(step)
			step = logosCtStep{}
			f.eval(b.tail(), n)
			next := new(logosCtBlock)
			b.link(next)
			b = next
			return false
		}
		return true
	})
	b.add(step)
	return b
}

func (f *logosCtFlow) expose(step *logosCtStep, expr syntax.Expr) {
	if sel, ok := syntax.Unparen(expr).(*syntax.SelectorExpr); ok {
		f.expose(step, sel.X)
		return
	}
	id, ok := syntax.Unparen(expr).(*syntax.Name)
	if !ok {
		return
	}
	if v := logosCtTrackedVar(f.info.Uses[id]); v != nil {
		step.expose(v)
	}
}

func (f *logosCtFlow) evalTry(b *logosCtBlock, x syntax.Expr) (*logosCtBlock, *logosCtBlock) {
	if call, ok := syntax.Unparen(x).(*syntax.CallExpr); ok {
		if sel, ok := syntax.Unparen(call.Fun).(*syntax.OptSelectExpr); ok {
			return f.optionalCall(b, call, sel, nil)
		}
	}
	return f.eval(b, x), nil
}

func (f *logosCtFlow) propagate(called, skipped *logosCtBlock) *logosCtBlock {
	if f.returns != nil {
		called.link(f.returns)
	}
	success := new(logosCtBlock)
	called.link(success)
	if skipped != nil {
		skipped.link(success)
	}
	return success
}

func (f *logosCtFlow) eval(b *logosCtBlock, node syntax.Node) *logosCtBlock {
	if node == nil {
		return b
	}
	var step logosCtStep
	flush := func() {
		b.add(step)
		step = logosCtStep{}
	}
	closure := func(body syntax.Node) {
		flush()
		child := logosCtFlow{info: f.info, checks: f.checks, reads: f.reads, capture: &step}
		child.run(body)
	}
	var delayed syntax.Expr
	switch s := node.(type) {
	case *syntax.CallStmt:
		delayed = s.Call
	case *syntax.ErrdeferStmt:
		delayed = s.Call
	case *syntax.ScopeDeferStmt:
		delayed = s.Call
	}
	if delayed != nil {
		delayed = syntax.Unparen(delayed)
		if t, ok := delayed.(*syntax.TryExpr); ok {
			delayed = syntax.Unparen(t.X)
		}
	}
	syntax.Inspect(node, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Name:
			f.read(&step, n)
		case *syntax.SelectorExpr:
			if f.callbackPointerMethod(n) {
				f.expose(&step, n.X)
			}
		case *syntax.Operation:
			if n.Op == syntax.And && n.Y == nil {
				flush()
				f.expose(&step, n.X)
			}
			if n.Op == syntax.AndAnd || n.Op == syntax.OrOr {
				flush()
				join := new(logosCtBlock)
				f.condition(b, n, join, join)
				b = join
				return false
			}
		case *syntax.TryExpr:
			if f.returns != nil && delayed == nil {
				flush()
				b = f.propagate(f.evalTry(b, n.X))
				return false
			}
		case *syntax.CoalesceExpr:
			flush()
			b = f.eval(b, n.X)
			right, join := new(logosCtBlock), new(logosCtBlock)
			f.optionPaths(b, n.X, join, right, nil)
			f.eval(right, n.Y).link(join)
			b = join
			return false
		case *syntax.CallExpr:
			if lit, ok := syntax.Unparen(n.Fun).(*syntax.FuncLit); ok && n != delayed {
				flush()
				for _, arg := range n.ArgList {
					b = f.eval(b, arg)
				}
				join := new(logosCtBlock)
				child := logosCtFlow{info: f.info, checks: f.checks, reads: f.reads, locals: f.locals, capture: f.capture, returns: join}
				child.stmt(b, lit.Body, logosCtJumps{}).link(join)
				b = join
				return false
			}
			if sel, ok := syntax.Unparen(n.Fun).(*syntax.OptSelectExpr); ok {
				flush()
				called, join := f.optionalCall(b, n, sel, delayed)
				called.link(join)
				b = join
				return false
			}
			if f.unevaluatedCall(n) {
				flush()
				for _, arg := range n.ArgList {
					f.eval(b.tail(), arg)
				}
				next := new(logosCtBlock)
				b.link(next)
				b = next
				return false
			}
		case *syntax.SwitchExpr:
			flush()
			b = f.switchExpr(b, n)
			return false
		case *syntax.FuncLit:
			closure(n.Body)
			return false
		case *syntax.LambdaExpr:
			closure(n.Body)
			return false
		case *syntax.GroupChild:
			closure(n.Body)
			return false
		}
		return true
	})
	b.add(step)
	return b
}

func (f *logosCtFlow) condition(b *logosCtBlock, cond syntax.Expr, yes, no *logosCtBlock) {
	if op, ok := syntax.Unparen(cond).(*syntax.Operation); ok {
		switch op.Op {
		case syntax.Eql, syntax.Neq:
			if v := f.optionGuard(op); v != nil {
				if op.Op == syntax.Eql {
					yes, no = no, yes
				}
				f.optionBranches(f.eval(b, cond), v, yes, no)
				return
			}
		case syntax.Not:
			f.condition(b, op.X, no, yes)
			return
		case syntax.AndAnd, syntax.OrOr:
			right := new(logosCtBlock)
			if op.Op == syntax.AndAnd {
				f.condition(b, op.X, right, no)
			} else {
				f.condition(b, op.X, yes, right)
			}
			f.condition(right, op.Y, yes, no)
			return
		}
	}
	b = f.eval(b, cond)
	b.choose(f.constant(cond), yes, no)
}

func (f *logosCtFlow) constant(e syntax.Expr) constant.Value {
	if f.info.Types == nil && f.info.StoreTypesInSyntax {
		return e.GetTypeInfo().Value
	}
	return f.info.Types[e].Value
}

func (b *logosCtBlock) choose(val constant.Value, yes, no *logosCtBlock) {
	if yes == no {
		b.link(yes)
	} else if val == nil || val.Kind() != constant.Bool {
		b.link(yes)
		b.link(no)
	} else if constant.BoolVal(val) {
		b.link(yes)
		b.checkOnly(no)
	} else {
		b.link(no)
		b.checkOnly(yes)
	}
}

func (f *logosCtFlow) bindLabels(list []syntax.Stmt) []string {
	var bound []string
	for _, s := range list {
		for l, ok := s.(*syntax.LabeledStmt); ok; l, ok = l.Stmt.(*syntax.LabeledStmt) {
			name := l.Label.Value
			if name == "_" {
				continue
			}
			if f.labels == nil {
				f.labels = make(map[string]*logosCtFlowLabel)
			}
			f.labels[name] = new(logosCtFlowLabel)
			bound = append(bound, name)
		}
	}
	return bound
}

func (f *logosCtFlow) list(b *logosCtBlock, list []syntax.Stmt, jumps logosCtJumps) *logosCtBlock {
	bound := f.bindLabels(list)
	for _, s := range list {
		if f.checks.deferredTail[logosCtStmtScope{f.info, s}] {
			break
		}
		b = f.stmt(b, s, jumps)
	}
	for _, name := range bound {
		delete(f.labels, name)
	}
	return b
}

func (f *logosCtFlow) stmt(b *logosCtBlock, s syntax.Stmt, jumps logosCtJumps) *logosCtBlock {
	if s == nil || f.info.LogosConstIfDead[s] {
		return b
	}
	switch s := s.(type) {
	case *syntax.BlockStmt:
		return f.list(b, s.List, jumps)
	case *syntax.BranchStmt:
		return f.branch(b, s, jumps)
	case *syntax.IfStmt:
		b = f.stmt(b, s.Init, jumps)
		yes, no, join := new(logosCtBlock), new(logosCtBlock), new(logosCtBlock)
		f.condition(b, s.Cond, yes, no)
		f.stmt(yes, s.Then, jumps).link(join)
		f.stmt(no, s.Else, jumps).link(join)
		return join
	case *syntax.LabeledStmt, *syntax.ForStmt, *syntax.SwitchStmt, *syntax.SelectStmt:
		return f.target(b, s, jumps)
	case *syntax.ConstIfStmt, *syntax.ConstSwitchStmt, *syntax.ConstForStmt:
		return f.comptime(b, s, jumps)
	case *syntax.GroupStmt:
		b = f.eval(b, s.Ctx)
		b = f.eval(b, s.Limit)
		return f.stmt(b, s.Body, jumps)
	default:
		return f.simple(b, s)
	}
}

func (f *logosCtFlow) simple(b *logosCtBlock, s syntax.Stmt) *logosCtBlock {
	switch s := s.(type) {
	case *syntax.DeclStmt:
		return f.declare(b, s.DeclList)
	case *syntax.AssignStmt:
		b = f.eval(b, s.Lhs)
		return logosCtAssignList(f, b, syntax.UnpackListExpr(s.Lhs), s.Rhs)
	case *syntax.ReturnStmt:
		b = f.eval(b, s.Results)
		if f.returns != nil {
			b.link(f.returns)
		}
		return f.terminate(b)
	case *syntax.ExprStmt:
		b = f.eval(b, s.X)
		if call, ok := syntax.Unparen(s.X).(*syntax.CallExpr); ok && f.info.LogosPanicCalls[call] {
			return f.terminate(b)
		}
	default:
		return f.eval(b, s)
	}
	return b
}

func (f *logosCtFlow) branch(b *logosCtBlock, s *syntax.BranchStmt, jumps logosCtJumps) *logosCtBlock {
	var dst *logosCtBlock
	if s.Label != nil {
		l := f.labels[s.Label.Value]
		if l == nil {
			return b.tail()
		}
		jumps, dst = l.logosCtJumps, &l.entry
	}
	switch s.Tok {
	case syntax.Break:
		dst = jumps.exit
	case syntax.Continue:
		dst = jumps.post
	case syntax.Fallthrough:
		dst = jumps.fall
	}
	if dst != nil {
		b.link(dst)
	}
	return b.tail()
}

func (f *logosCtFlow) target(b *logosCtBlock, s syntax.Stmt, jumps logosCtJumps) *logosCtBlock {
	var label *logosCtFlowLabel
	if l, ok := s.(*syntax.LabeledStmt); ok {
		label = f.labels[l.Label.Value]
		if label != nil {
			b.link(&label.entry)
			b = &label.entry
		}
		s = l.Stmt
		if !logosBreakableStmt(s) {
			return f.stmt(b, s, jumps)
		}
	}
	jumps.exit = new(logosCtBlock)
	if _, loop := s.(*syntax.ForStmt); loop {
		jumps.post = new(logosCtBlock)
	}
	if label != nil {
		label.logosCtJumps = jumps
	}
	switch s := s.(type) {
	case *syntax.ForStmt:
		f.loop(b, s, jumps)
	case *syntax.SwitchStmt:
		f.switchStmt(b, s, jumps)
	case *syntax.SelectStmt:
		f.selectStmt(b, s, jumps)
	}
	return jumps.exit
}

func (f *logosCtFlow) loop(b *logosCtBlock, s *syntax.ForStmt, jumps logosCtJumps) {
	header, body := new(logosCtBlock), new(logosCtBlock)
	r, _ := s.Init.(*syntax.RangeClause)
	if r != nil {
		b = f.eval(b, r.X)
	} else {
		b = f.stmt(b, s.Init, jumps)
	}
	b.link(header)
	if s.Cond != nil {
		f.condition(header, s.Cond, body, jumps.exit)
	} else {
		if r != nil && f.emptyRange(r.X) {
			header.checkOnly(body)
		} else {
			header.link(body)
		}
		if r != nil {
			header.link(jumps.exit)
			body = f.eval(body, r.Lhs)
			f.store(body, r.Lhs, nil)
		}
	}
	f.loopExits = append(f.loopExits, jumps.exit)
	end := f.stmt(body, s.Body, jumps)
	f.loopExits = f.loopExits[:len(f.loopExits)-1]
	end.link(jumps.post)
	post := f.stmt(jumps.post, s.Post, jumps)
	post.link(header)
	if r == nil {
		post.next = append(post.next, logosCtFlowEdge{to: jumps.exit, loopTail: true})
	}
}

func (f *logosCtFlow) emptyRange(e syntax.Expr) bool {
	if v := f.constant(e); v != nil {
		switch v.Kind() {
		case constant.Int:
			return constant.Sign(v) <= 0
		case constant.String:
			return constant.StringVal(v) == ""
		}
	}
	t := f.info.TypeOf(e)
	return t != nil && underIs(t, func(u Type) bool {
		if p, ok := u.(*Pointer); ok {
			u = p.Elem().Underlying()
		}
		a, ok := u.(*Array)
		return ok && a.Len() == 0
	})
}

func (f *logosCtFlow) cases(b *logosCtBlock, tag, cases syntax.Expr, arm *logosCtBlock) *logosCtBlock {
	for _, test := range syntax.UnpackListExpr(cases) {
		miss := new(logosCtBlock)
		if tag == nil {
			f.condition(b, test, arm, miss)
		} else {
			b = f.eval(b, test)
			var match constant.Value
			x, y := f.constant(tag), f.constant(test)
			if x != nil && y != nil && x.Kind() != constant.Unknown && x.Kind() == y.Kind() {
				match = constant.MakeBool(constant.Compare(x, token.EQL, y))
			}
			b.choose(match, arm, miss)
		}
		b = miss
	}
	return b
}

func (f *logosCtFlow) switchExpr(b *logosCtBlock, s *syntax.SwitchExpr) *logosCtBlock {
	b = f.stmt(b, s.Init, logosCtJumps{})
	b = f.eval(b, s.Tag)
	join := new(logosCtBlock)
	var fallback syntax.Expr
	for _, c := range s.Arms {
		if c.Cases == nil {
			fallback = c.Body
			continue
		}
		arm := new(logosCtBlock)
		b = f.cases(b, s.Tag, c.Cases, arm)
		f.eval(arm, c.Body).link(join)
	}
	if fallback != nil {
		f.eval(b, fallback).link(join)
	}
	return join
}

func (f *logosCtFlow) switchStmt(b *logosCtBlock, s *syntax.SwitchStmt, jumps logosCtJumps) {
	b = f.stmt(b, s.Init, jumps)
	b = f.eval(b, s.Tag)
	arm := new(logosCtBlock)
	var fallback *logosCtBlock
	for _, c := range s.Body {
		if c.Cases == nil {
			fallback = arm
		}
		b = f.cases(b, s.Tag, c.Cases, arm)
		jumps.fall = new(logosCtBlock)
		f.list(arm, c.Body, jumps).link(jumps.exit)
		arm = jumps.fall
	}
	if fallback != nil {
		b.link(fallback)
	} else if !f.info.logosExhaustiveUnion[s] {
		b.link(jumps.exit)
	}
}

func (f *logosCtFlow) selectStmt(b *logosCtBlock, s *syntax.SelectStmt, jumps logosCtJumps) {
	for _, c := range s.Body {
		if a, ok := c.Comm.(*syntax.AssignStmt); ok {
			b = f.eval(b, a.Rhs)
		} else {
			b = f.eval(b, c.Comm)
		}
	}
	for _, c := range s.Body {
		arm := new(logosCtBlock)
		b.link(arm)
		if a, ok := c.Comm.(*syntax.AssignStmt); ok {
			arm = f.eval(arm, a.Lhs)
			f.store(arm, a.Lhs, a.Rhs)
		}
		f.list(arm, c.Body, jumps).link(jumps.exit)
	}
	if len(b.next) == 0 {
		b.checkOnly(jumps.exit)
	}
}

func (f *logosCtFlow) comptime(b *logosCtBlock, s syntax.Stmt, jumps logosCtJumps) *logosCtBlock {
	switch s := s.(type) {
	case *syntax.ConstIfStmt:
		b = f.observe(b, s.Cond)
		if yes, ok := f.info.LogosConstIf[s]; ok {
			if yes {
				return f.stmt(b, s.Then, jumps)
			}
			return f.stmt(b, s.Else, jumps)
		}
		if f.checks.checkedBranches[logosCtStmtScope{f.info, s}] {
			yes, no, join := new(logosCtBlock), new(logosCtBlock), new(logosCtBlock)
			b.link(yes)
			b.link(no)
			f.stmt(yes, s.Then, jumps).link(join)
			f.stmt(no, s.Else, jumps).link(join)
			return join
		}
	case *syntax.ConstSwitchStmt:
		if _, checked := f.info.LogosConstSwitchScope[s]; checked {
			return f.constSwitch(b, s, jumps)
		}
	case *syntax.ConstForStmt:
		b = f.observe(b, s.Range)
		if loop := f.info.LogosConstFor[s]; loop != nil && !loop.Generic {
			return f.constFor(b, s.Body, loop, jumps)
		}
		if f.checks.checkedBranches[logosCtStmtScope{f.info, s}] {
			header, body, exit := new(logosCtBlock), new(logosCtBlock), new(logosCtBlock)
			b.link(header)
			header.link(body)
			header.link(exit)
			f.stmt(body, s.Body, jumps).link(header)
			return exit
		}
	}
	b.add(logosCtStep{forget: true})
	return b
}

func (f *logosCtFlow) constFor(b *logosCtBlock, body *syntax.BlockStmt, loop *LogosConstFor, jumps logosCtJumps) *logosCtBlock {
	b = f.iterations(b, body, loop.Iterations, jumps)
	if omitted := f.checks.omitted[loop]; len(omitted) != 0 {
		f.iterations(b.tail(), body, omitted, jumps)
		next := new(logosCtBlock)
		b.link(next)
		return next
	}
	return b
}

func (f *logosCtFlow) iterations(b *logosCtBlock, body *syntax.BlockStmt, iterations []*Info, jumps logosCtJumps) *logosCtBlock {
	outer := f.info
	for _, iteration := range iterations {
		if iteration != nil {
			f.info = iteration
			b = f.stmt(b, body, jumps)
		}
	}
	f.info = outer
	return b
}

func (f *logosCtFlow) constSwitch(b *logosCtBlock, s *syntax.ConstSwitchStmt, jumps logosCtJumps) *logosCtBlock {
	b = f.observe(b, s.Targ)
	for _, c := range s.Cases {
		for _, elem := range c.Elems {
			b = f.observe(b, elem.Type)
		}
	}
	selected, elem, static := LogosConstSelectedElem(f.info, s)
	outer, join := f.info, new(logosCtBlock)
	exhaustive := false
	for _, arm := range f.checks.cases[logosCtStmtScope{outer, s}] {
		entry := new(logosCtBlock)
		f.info = arm.facts
		if static && (arm.clause != selected || arm.elem != elem) {
			b.checkOnly(entry)
			f.list(entry, arm.clause.Body, jumps)
			continue
		}
		b.link(entry)
		f.list(entry, arm.clause.Body, jumps).link(join)
		exhaustive = exhaustive || static || arm.clause.Default
	}
	f.info = outer
	if !exhaustive {
		b.link(join)
	}
	return join
}
