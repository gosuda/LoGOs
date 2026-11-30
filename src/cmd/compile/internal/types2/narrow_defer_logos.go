// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"maps"
	"slices"
)

// Deferred calls belong to the path which registered them. Exact nodes
// execute in stack order. A choice summarizes divergent or repeated
// registrations: any subset may run, in any order, before the shared
// earlier stack. Widening only that prefix keeps the analysis finite
// without letting an optional cleanup prove a replacement occurred.
type logosEFDeferredCall struct {
	lit   *syntax.FuncLit
	scope syntax.Node // nil means function exit; otherwise block or clause
	// args holds function literals passed as arguments to the deferred
	// call. A callback runs when the deferred body invokes it at exit,
	// not at registration, so runCleanup analyzes them with the exit
	// state instead of the registration state.
	args    []syntax.Node
	onError bool
}
type logosEFCleanup struct {
	call   logosEFDeferredCall
	choice map[*syntax.FuncLit]logosEFDeferredCall
	next   *logosEFCleanup
}

func logosEFCallsSame(a, b logosEFDeferredCall) bool {
	if a.lit != b.lit || a.scope != b.scope || a.onError != b.onError || len(a.args) != len(b.args) {
		return false
	}
	for i := range a.args {
		if a.args[i] != b.args[i] {
			return false
		}
	}
	return true
}

func logosEFCleanupSame(a, b *logosEFCleanup) bool {
	for a != b {
		if a == nil || b == nil || !logosEFCallsSame(a.call, b.call) || len(a.choice) != len(b.choice) {
			return false
		}
		for lit, ca := range a.choice {
			cb, ok := b.choice[lit]
			if !ok || !logosEFCallsSame(ca, cb) {
				return false
			}
		}
		a, b = a.next, b.next
	}
	return true
}

func logosEFCollectCleanups(dst map[*syntax.FuncLit]logosEFDeferredCall, from, until *logosEFCleanup) {
	for node := from; node != until; node = node.next {
		if node.call.lit != nil {
			dst[node.call.lit] = node.call
		} else {
			maps.Copy(dst, node.choice)
		}
	}
}

func logosEFCleanupJoin(a, b *logosEFCleanup) *logosEFCleanup {
	if logosEFCleanupSame(a, b) {
		return a
	}
	// Find the shared earlier stack. It remains definite even when
	// later registrations differ, such as a cleanup inside an if arm.
	var commonA, commonB *logosEFCleanup
find:
	for x := a; x != nil; x = x.next {
		for y := b; y != nil; y = y.next {
			if logosEFCleanupSame(x, y) {
				commonA, commonB = x, y
				break find
			}
		}
	}
	choice := make(map[*syntax.FuncLit]logosEFDeferredCall)
	logosEFCollectCleanups(choice, a, commonA)
	logosEFCollectCleanups(choice, b, commonB)
	return &logosEFCleanup{choice: choice, next: commonA}
}

func (s *logosEFState) withCleanups(cleanups *logosEFCleanup) *logosEFState {
	if s == nil || s.cleanups == cleanups {
		return s
	}
	out := *s
	out.cleanups = cleanups
	return &out
}

func (s *logosEFState) deferCall(call logosEFDeferredCall) *logosEFState {
	for node := s.cleanups; node != nil; node = node.next {
		_, repeated := node.choice[call.lit]
		if node.call.lit != call.lit && !repeated {
			continue
		}
		// A loop or backward edge can register the same source call
		// repeatedly. Widen the repeated prefix instead of growing an
		// unbounded stack at each data-flow iteration.
		choice := make(map[*syntax.FuncLit]logosEFDeferredCall)
		logosEFCollectCleanups(choice, s.cleanups, node.next)
		choice[call.lit] = call
		return s.withCleanups(&logosEFCleanup{choice: choice, next: node.next})
	}
	return s.withCleanups(&logosEFCleanup{call: call, next: s.cleanups})
}

func (p *logosEFPass) runCleanup(call logosEFDeferredCall, st *logosEFState) *logosEFState {
	// A cleanup runs against the state at its entry, before the
	// enclosing invocation projects its exit. Materialize the live
	// unchecked pairings so the cleanup reads need the same check a
	// flow read would; a cleanup that checks the guard first proves
	// its own read. Reads of values the cleanup body itself stores
	// fail on their may-reach marks while the body runs; ordinary
	// reads elsewhere stay silent.
	seeded := p.seedCleanupReads(call.lit, st)
	p.inCleanup++
	// A callback runs when the cleanup body invokes its parameter, so
	// its stores join the flow at that call point. Joining a
	// precomputed exit at body entry or exit cannot sequence a reset
	// around the invocation: an exit join after the body resurrects a
	// mark a later unconditional reset removed, while an entry join
	// lets that reset hide a store a later invocation re-establishes.
	// Running the stashed callback inline at each parameter call keeps
	// both orders: a reset after the call dominates, a call after the
	// reset re-establishes, and sequential invocations thread
	// writer-to-reader stores through the body in invocation order.
	// A binding is valid only while its parameter is never assigned
	// and never used other than as a direct synchronous callee. An
	// escaped parameter (forwarded to another call, stored in an alias,
	// ranged over, or captured) or a reassigned one drops its binding:
	// the callback may run at that point or later, so each stashed
	// callback runs with the flow state at each point that may run it
	// and its exit joins as may-run. Joining instead of sequencing never
	// propagates a callback panic, so a reassigned parameter never
	// inherits nonreturning from the registration-time callback. With
	// no bindings active the fallback never chains into another stashed
	// callback.
	savedCb := p.activeCb
	savedInvalid := p.invalidCb
	savedSeen := p.invalidSeen
	p.activeCb = nil
	p.invalidCb = nil
	p.invalidSeen = nil
	m := make(map[*Var][]syntax.Node, len(call.args))
	invalidM := make(map[*Var][]syntax.Node, len(call.args))
	if len(call.args) > 0 && call.lit != nil && call.lit.Type != nil {
		// call.args aligns with the call argument list: nil marks a
		// non-callback position, so each callback maps to the parameter
		// at the same index even when plain values sit between callbacks.
		// A variadic final parameter collects every trailing argument:
		// ranging over it may run each one, so each must be analyzed.
		params := call.lit.Type.ParamList
		variadic := false
		if len(params) > 0 {
			if last := params[len(params)-1]; last != nil {
				if _, ok := syntax.Unparen(last.Type).(*syntax.DotsType); ok {
					variadic = true
				}
			}
		}
		for i, fld := range params {
			if fld == nil || fld.Name == nil {
				continue
			}
			v, ok := p.check.Defs[fld.Name].(*Var)
			if !ok {
				continue
			}
			var cbs []syntax.Node
			if variadic && i == len(params)-1 {
				for j := i; j < len(call.args); j++ {
					if call.args[j] != nil {
						cbs = append(cbs, call.args[j])
					}
				}
				if len(cbs) == 0 {
					continue
				}
			} else {
				if i >= len(call.args) || call.args[i] == nil {
					continue
				}
				cbs = []syntax.Node{call.args[i]}
			}
			if valid, mayRun := p.callbackBinding(call.lit, v); valid {
				m[v] = append(m[v], cbs...)
			} else if mayRun {
				invalidM[v] = append(invalidM[v], cbs...)
			}
		}
	}
	if len(m) > 0 {
		p.activeCb = m
	}
	if len(invalidM) > 0 {
		p.invalidCb = invalidM
		p.invalidSeen = make(map[*Var]bool, len(invalidM))
	}
	out := p.inlineFuncLit(call.lit, seeded)
	p.activeCb = nil
	p.invalidCb = nil
	seen := p.invalidSeen
	p.invalidSeen = nil
	// A body that never returns has no normal continuation: joining a
	// normally returning exit here would resurrect a continuation the
	// cleanup does not have. With no normal exit there is nothing for a
	// may-run callback to join into.
	if out != nil {
		// Escaped callbacks already joined at each escape point with the
		// flow state there, which threads body writes before the escape
		// into the callback's reads and carries the callback's stores to
		// the exit. Rejoining them here would resurrect marks a later
		// reset removed, so the exit only covers parameters the flow
		// never visited (for example a direct go invocation of the
		// parameter, whose callee the flow does not read): analyze those
		// once from the entry for their own diagnostics. A callback the
		// flow never visited cannot have observed a body write, so the
		// entry state is its correct input. Reads dedupe per position,
		// so re-analysis never double-reports.
		for v, cbs := range invalidM {
			if seen != nil && seen[v] {
				continue
			}
			for _, cb := range cbs {
				out = logosEFJoin(out, p.runStashed(cb, seeded))
			}
		}
	}
	p.activeCb = savedCb
	p.invalidCb = savedInvalid
	p.invalidSeen = savedSeen
	p.inCleanup--
	out = p.dropCleanupSeeds(st, seeded, out)
	if call.onError {
		// The error return is not generally known at this join. Keep
		// the success path, on which errdefer does not execute.
		out = logosEFJoin(st, out)
	}
	return out
}

// callbackBinding classifies the stashed callback for parameter v. It
// reports valid when v is never assigned and every use of v calls v
// directly and synchronously: the callback may be inlined at each call.
// Otherwise the binding drops. It reports mayRun when the callback may
// still run: v has a direct call, or v escapes (forwarded to another
// call, stored in an alias, invoked asynchronously). When the body only
// overwrites v without ever calling or escaping it, the callback can
// never run, so mayRun is false and it joins nothing. A go or defer
// invocation of v also drops the binding: the call does not run
// synchronously at that point.
func (p *logosEFPass) callbackBinding(lit *syntax.FuncLit, v *Var) (valid, mayRun bool) {
	if lit == nil || lit.Body == nil || v == nil {
		return false, false
	}
	async := make(map[syntax.Node]bool)
	syntax.Inspect(lit.Body, func(n syntax.Node) bool {
		if s, ok := n.(*syntax.CallStmt); ok && (s.Tok == syntax.Go || s.Tok == syntax.Defer) {
			if c, ok := syntax.Unparen(s.Call).(*syntax.CallExpr); ok {
				async[c] = true
			}
		}
		return true
	})
	allowed := make(map[*syntax.Name]bool)
	syntax.Inspect(lit.Body, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok {
			if async[c] {
				return true
			}
			if name, ok := syntax.Unparen(c.Fun).(*syntax.Name); ok {
				if obj, ok := p.check.Uses[name]; ok && obj == v {
					allowed[name] = true
				}
			}
		}
		return true
	})
	// overwritten holds plain assignment targets of v: overwriting the
	// parameter without calling or escaping it can never run the
	// callback. Any other non-call use is an escape.
	overwritten := make(map[*syntax.Name]bool)
	syntax.Inspect(lit.Body, func(n syntax.Node) bool {
		if s, ok := n.(*syntax.AssignStmt); ok && (s.Op == 0 || s.Op == syntax.Def) {
			for _, l := range syntax.UnpackListExpr(s.Lhs) {
				if id, ok := syntax.Unparen(l).(*syntax.Name); ok {
					if obj, ok := p.check.Uses[id]; ok && obj == v {
						overwritten[id] = true
					}
				}
			}
		}
		return true
	})
	uses := make(map[*syntax.Name]bool)
	syntax.Inspect(lit.Body, func(n syntax.Node) bool {
		if name, ok := n.(*syntax.Name); ok {
			if obj, ok := p.check.Uses[name]; ok && obj == v {
				uses[name] = true
			}
		}
		return true
	})
	for use := range uses {
		if !allowed[use] && !overwritten[use] {
			return false, true
		}
	}
	if len(uses) == len(allowed) {
		return true, false
	}
	if len(allowed) > 0 {
		return false, true
	}
	return false, false
}

// joinInvalidCb runs each stashed callback of a dropped parameter with the
// flow state at its escape and joins the exit as may-run: any read of the
// parameter may run the callback there, so a body write before the escape
// is visible to the callback's reads and the callback's stores reach the
// state after the escape. Joining instead of sequencing never propagates
// a callback panic, and joining nil (a dead path or a nonreturning
// callback) changes nothing.
func (p *logosEFPass) joinInvalidCb(id *syntax.Name, st *logosEFState) *logosEFState {
	if st == nil || p.invalidCb == nil {
		return st
	}
	v, ok := p.check.Uses[id].(*Var)
	if !ok {
		return st
	}
	cbs, ok := p.invalidCb[v]
	if !ok {
		return st
	}
	if p.invalidSeen != nil {
		p.invalidSeen[v] = true
	}
	for _, cb := range cbs {
		if exit := p.runStashed(cb, st); exit != nil {
			st = logosEFJoin(st, exit)
		}
		if st == nil {
			return nil
		}
	}
	return st
}

// dropCleanupSeeds forgets the ordinary entries seedCleanupReads added
// that the cleanup body never replaced: they scoped the cleanup's own
// reads and must not leak into caller flow. Entries the body proved
// or rewrote, and all may-mark and pairing changes, survive. A seed the
// cleanup left untouched while breaking its guard survives as an entry
// no check can discharge instead: the cleanup erased the only error that
// could validate the value, so the later ordinary read must fail.
func (p *logosEFPass) dropCleanupSeeds(before, seeded, out *logosEFState) *logosEFState {
	if out == nil || seeded == nil || len(seeded.m) == 0 {
		return out
	}
	var bm map[logosEFKey]logosEFEntry
	if before != nil {
		bm = before.m
	}
	var mout map[logosEFKey]logosEFEntry
	for k, e := range seeded.m {
		if _, ok := bm[k]; ok {
			continue
		}
		oe, ok := out.m[k]
		if !ok || oe != e {
			continue
		}
		if mout == nil {
			mout = maps.Clone(out.m)
		}
		if e.errKey != (logosEFKey{}) {
			if _, live := out.mayErr[k]; !live {
				mout[k] = logosEFEntry{name: e.name, pos: e.pos}
				continue
			}
		}
		delete(mout, k)
	}
	if mout == nil {
		return out
	}
	return &logosEFState{m: mout, may: out.may, mayErr: out.mayErr, mayAlt: out.mayAlt, mayBroke: out.mayBroke, brokeHere: out.brokeHere, cleanups: out.cleanups}
}

// finishCleanups consumes only calls whose boundary is being crossed.
// Retained registrations keep their original order and ownership. The
// transfer operates on the actual exit state, so nested cleanup and
// later-registered calls cannot leave stale error pairings behind. A
// cleanup that panics does not stop earlier cleanups: they run during
// unwinding, so they are still checked against the pre-panic state. An
// ordinary cleanup return preserves an active panic; only a callback
// that can recover ends unwinding. The invocation itself has no normal
// exit on the unrecovered path.
func (p *logosEFPass) finishCleanups(st *logosEFState, crosses func(logosEFDeferredCall) bool) *logosEFState {
	if st == nil || st.cleanups == nil {
		return st
	}
	stack := st.cleanups
	st = st.withCleanups(nil)
	var keep []logosEFCleanup
	panicked := false
	for node := stack; node != nil; node = node.next {
		if node.call.lit != nil {
			if crosses(node.call) {
				if next := p.runCleanup(node.call, st); next == nil {
					panicked = true
				} else if p.litCanRecover(node.call.lit) {
					st = next
					panicked = false
				} else {
					st = next
					if node.call.lit.Body != nil && cleanupRecoversOnAllPaths(p, node.call.lit.Body) {
						// A callback that recovers on every normal path and
						// completes ends unwinding: an earlier panic no
						// longer discards the return path.
						panicked = false
					}
				}
			} else {
				keep = append(keep, logosEFCleanup{call: node.call})
			}
			continue
		}
		var calls []logosEFDeferredCall
		retained := make(map[*syntax.FuncLit]logosEFDeferredCall)
		for lit, call := range node.choice {
			if crosses(call) {
				calls = append(calls, call)
			} else {
				retained[lit] = call
			}
		}
		if len(retained) != 0 {
			keep = append(keep, logosEFCleanup{choice: retained})
		}
		slices.SortFunc(calls, func(a, b logosEFDeferredCall) int { return a.lit.Pos().Cmp(b.lit.Pos()) })
		for {
			next := st
			for _, call := range calls {
				next = logosEFJoin(next, p.runCleanup(call, st))
			}
			if logosEFSame(st, next) {
				st = next
				break
			}
			st = next
		}
	}
	var remaining *logosEFCleanup
	for i := len(keep) - 1; i >= 0; i-- {
		node := keep[i]
		node.next = remaining
		remaining = &node
	}
	if panicked {
		return nil
	}
	return st.withCleanups(remaining)
}

func (p *logosEFPass) scopeStmts(owner syntax.Node, list []syntax.Stmt, st *logosEFState, top bool) *logosEFState {
	p.ctx.scopes = append(p.ctx.scopes, owner)
	st = p.stmts(list, st, top)
	st = p.finishCleanups(st, func(call logosEFDeferredCall) bool { return call.scope == owner })
	p.ctx.scopes = p.ctx.scopes[:len(p.ctx.scopes)-1]
	return st
}

func (p *logosEFPass) leaveScopes(st *logosEFState, depth int) *logosEFState {
	leaving := p.ctx.scopes[depth:]
	return p.finishCleanups(st, func(call logosEFDeferredCall) bool {
		return call.scope != nil && slices.Contains(leaving, call.scope)
	})
}
