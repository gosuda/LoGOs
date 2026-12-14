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
type Group struct {
	monitor    monitorState
	ctx        context.Context
	cancel     context.CancelFunc
	sem        chan struct{}
	mu         sync.Mutex
	cond       sync.Cond
	live       int
	waited     bool
	joined     bool
	first      error
	slot       uint32
	parentStop func() bool
	parentDone chan struct{}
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

func (g *Group) register() {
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
	defer func() {
		if r := recover(); r != nil {
			g.fail(&PanicError{Value: r, Stack: stackTrace()})
		}
	}()
	if err := f(g.ctx); err != nil {
		g.fail(err)
	}
}

func (g *Group) fail(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.first == nil {
		g.first = err
		g.cancel()
		logosCancelGroup(g.slot)
		monitorCancelled(g)
	}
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
	if (g.parentStop != nil || g.ctx == nil) && !g.parentStop() {
		<-g.parentDone
	}
	monitorJoined(g)
	logosGroupRelease(g.slot)
	g.cancel()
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
	g.mu.Lock()
	if g.waited {
		g.mu.Unlock()
		panic("logos: Group.Wait called twice")
	}
	g.waited = true
	g.live--
	for g.live > 0 {
		g.cond.Wait()
	}
	g.joined = true
	g.mu.Unlock()
	return g.finishJoin()
}

// WaitContext joins every child and reports what Wait would report. If
// ctx ends first, it stops waiting and returns ctx.Err(): the children
// keep running under the group context, the slot stays with the group,
// and a later Wait completes the join. A WaitContext that runs to
// completion joins like Wait, and any Wait or WaitContext after a
// completed join panics with "logos: Group.Wait called twice".
func (g *Group) WaitContext(ctx context.Context) error {
	g.mu.Lock()
	if g.waited {
		g.mu.Unlock()
		panic("logos: Group.Wait called twice")
	}
	g.waited = true
	g.live--
	stop := context.AfterFunc(ctx, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.cond.Broadcast()
	})
	for g.live > 0 {
		if ctx.Err() != nil {
			g.live++
			g.waited = false
			g.mu.Unlock()
			stop()
			return ctx.Err()
		}
		g.cond.Wait()
	}
	g.joined = true
	g.mu.Unlock()
	stop()
	return g.finishJoin()
}
