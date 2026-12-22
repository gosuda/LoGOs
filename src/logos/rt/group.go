// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"context"
	"sync"
)

// Group is a bound set of goroutines. Build it with NewGroup, spawn
// children with Go, and join them with Wait or WaitContext.
// Callers must use the pointer returned by NewGroup and must not copy
// the initialized Group.
type Group struct {
	monitor    monitorState
	ctx        context.Context
	cancel     context.CancelFunc
	sem        chan struct{}
	mu         sync.Mutex
	cond       sync.Cond
	live       int
	slot       uint32
	waited     bool
	joined     bool
	abandoned  *WaitAbandonedError
	first      error
	parentStop func() bool
	parentDone chan struct{}
}

// WaitAbandonedError wraps the wait context's error when WaitContext
// stops waiting with children still live.
type WaitAbandonedError struct {
	cause error
}

func (e *WaitAbandonedError) Error() string {
	const msg = "logos: Group.WaitContext abandoned"
	if e.cause != nil {
		if text := e.cause.Error(); text != "" {
			return msg + ": " + text
		}
	}
	return msg
}

func (e *WaitAbandonedError) Unwrap() error { return e.cause }

// WaitAbandoned reports whether err is the exact error returned by
// this group's most recent abandoned wait. The join owner must check
// it before starting another Wait or WaitContext.
func (g *Group) WaitAbandoned(err error) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, _ := err.(*WaitAbandonedError)
	return e != nil && e == g.abandoned
}

// PanicError is the error of a group child that panicked: Value is the
// recovered value and Stack is the stack of the panicking goroutine as
// runtime/debug.Stack reports it.
type PanicError struct {
	Value any
	Stack []byte
}

// Error formats the panic as `logos: group child panicked: <value>`,
// spelling the value the way fmt's %v does for nil, errors, Stringers,
// booleans, integers, floats, and strings, and as `(T) 0xADDR` for any
// other kind (see panicvalue.go).
func (e *PanicError) Error() string {
	return "logos: group child panicked: " + panicValueText(e.Value)
}

// NewGroup builds a group whose children share a context cancelled on
// the first child error or panic, and always at join. limit bounds how
// many children run at once; limit <= 0 leaves concurrency unbounded.
// The group holds a runtime slot, the tag of its children for netpoll
// wake, until Wait has joined them all.
func NewGroup(ctx context.Context, limit int) (*Group, context.Context) {
	c, cancel := context.WithCancel(ctx)
	g := &Group{ctx: c, cancel: cancel, slot: logosGroupAcquire()}
	monitorCreated(g, limit)
	if ctx != context.Background() && ctx != context.TODO() {
		g.parentDone = make(chan struct{})
		g.parentStop = context.AfterFunc(ctx, func() {
			logosCancelGroup(g.slot)
			monitorCancelled(g)
			close(g.parentDone)
		})
	}
	g.cond.L = &g.mu
	if limit > 0 {
		g.sem = make(chan struct{}, limit)
	}
	g.live = 1
	return g, c
}

// Go spawns f as a child. f runs with the group context; a non-nil
// return or a panic fails the group with the first outcome winning and
// cancels the siblings. A panic becomes *PanicError. The live count is
// taken before the semaphore: a spawn blocked on the semaphore still
// holds it, so Wait cannot return before that child runs. Go
// after Wait has returned panics with "logos: Group.Go called after
// Wait".
func (g *Group) Go(f func(context.Context) error) {
	g.register()
	g.acquire()
	go g.run(monitored(g, f))
}

// GoNested spawns f as a child from a goroutine that is itself a child
// of g. It never blocks the caller: f takes its concurrency slot in
// its own goroutine, so a child that spawns while the limit is reached
// does not wait for the slot it holds.
func (g *Group) GoNested(f func(context.Context) error) {
	g.register()
	f = monitored(g, f)
	go func() {
		g.acquire()
		g.run(f)
	}()
}

func (g *Group) checkOwner() {
	if g == nil || g.cond.L == nil {
		panic("logos: Group used without NewGroup")
	}
	if g.cond.L != &g.mu {
		panic("logos: Group copied after NewGroup")
	}
}

func (g *Group) register() {
	g.checkOwner()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.joined {
		panic("logos: Group.Go called after Wait")
	}
	g.live++
}

func (g *Group) acquire() {
	if g.sem != nil {
		g.sem <- struct{}{}
	}
}

func (g *Group) run(f func(context.Context) error) {
	if g.sem != nil {
		defer func() { <-g.sem }()
	}
	defer g.childDone()
	logosTagGroup(g.slot)
	defer logosTagGroup(0)
	if err := childError(g.ctx, f, g.fail); err != nil {
		g.fail(err)
	}
}

// A recovered panic(nil) returns to run, but Goexit only runs the defers.
func childError(ctx context.Context, f func(context.Context) error, fail func(error)) (err error) {
	returned := false
	defer func() {
		if !returned {
			if p := recover(); p != nil {
				fail(&PanicError{Value: p, Stack: stackTrace()})
			} else {
				err = &PanicError{Value: p, Stack: stackTrace()}
			}
		}
	}()
	err = f(ctx)
	returned = true
	return err
}

func (g *Group) fail(err error) {
	g.mu.Lock()
	if g.first != nil {
		g.mu.Unlock()
		return
	}
	g.first = err
	g.mu.Unlock()

	// The failing child stays live until cancellation returns.
	g.cancel()
	logosCancelGroup(g.slot)
	monitorCancelled(g)
}

func (g *Group) childDone() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.live--
	if g.live == 0 {
		g.cond.Broadcast()
	}
}

// finishJoin releases the runtime slot, cancels the child context, and
// reports the first child error or panic. The caller holds no lock and
// has already marked the join complete.
func (g *Group) finishJoin() error {
	if g.parentStop != nil && !g.parentStop() {
		<-g.parentDone
	}
	monitorJoined(g)
	g.cancel()
	logosGroupRelease(g.slot)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.first
}

// Wait joins every child, cancels the child context, and reports the
// first child error or panic, or nil when all children returned nil.
// Every child has cleared its tag when the join completes, so the slot
// goes back to the runtime only then. A second Wait panics with
// "logos: Group.Wait called twice".
func (g *Group) Wait() error {
	return g.waitJoin(nil)
}

// WaitContext joins every child and reports what Wait would report.
// If ctx ends while children remain live, it returns a *WaitAbandonedError
// wrapping ctx.Err(). The children keep their context and runtime slot,
// and a later Wait or WaitContext can complete the join. Use WaitAbandoned
// to distinguish this result from a child's error. After a completed join,
// either wait method panics with "logos: Group.Wait called twice".
func (g *Group) WaitContext(ctx context.Context) error {
	return g.waitJoin(ctx)
}

func (g *Group) waitJoin(ctx context.Context) error {
	g.checkOwner()
	g.mu.Lock()
	if g.waited {
		g.mu.Unlock()
		panic("logos: Group.Wait called twice")
	}
	g.abandoned = nil
	g.waited = true
	g.live--
	var cause error
	if ctx != nil {
		g.mu.Unlock()
		var cancellation error
		stop := context.AfterFunc(ctx, func() {
			err := ctx.Err()
			g.mu.Lock()
			cancellation = err
			g.cond.Broadcast()
			g.mu.Unlock()
		})
		defer stop()
		cause = ctx.Err()
		g.mu.Lock()
		for g.live > 0 && cause == nil && cancellation == nil {
			g.cond.Wait()
		}
		if cause == nil {
			cause = cancellation
		}
	} else {
		for g.live > 0 {
			g.cond.Wait()
		}
	}
	if g.live > 0 {
		g.live++
		g.waited = false
		err := &WaitAbandonedError{cause: cause}
		g.abandoned = err
		g.mu.Unlock()
		return err
	}
	g.joined = true
	g.mu.Unlock()
	return g.finishJoin()
}
