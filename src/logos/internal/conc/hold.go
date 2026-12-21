// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package conc

import (
	"os"
	"slices"
	"sync"
	"time"
)

// HoldEnv names the Go duration for which a goroutine may hold a lock
// that another goroutine waits for before the monitor reports it. The
// `logos conc` command sets it from its -hold flag. When it is empty or
// not a positive duration, the duration is DefaultHold.
const (
	HoldEnv     = "LOGOSCONC_HOLD"
	DefaultHold = 100 * time.Millisecond
)

var holdLimit = sync.OnceValue(func() time.Duration {
	return durationSetting(HoldEnv, DefaultHold)
})

func durationSetting(env string, fallback time.Duration) time.Duration {
	d, err := time.ParseDuration(os.Getenv(env))
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}

// lockHold is one hold of a lock, from Hold to Release.
type lockHold struct {
	site  uintptr
	since time.Time
	// waiter is the latest Acquire call of another goroutine during this
	// hold, or 0.
	waiter uintptr
}

// pendingWaiter is one goroutine that has called Acquire for a lock and
// has not held it since. The monitor keeps waiters outside the current
// hold, so a waiter that stays queued across a change of holder still
// counts as waiting on the new hold. A goroutine blocks on at most one
// lock, so waiting is keyed by goroutine and pending keeps only the
// order of arrival.
type pendingWaiter struct {
	key uintptr
	pc  uintptr
}

// The monitor has no timer for a hold. It looks at the age of a hold
// when another goroutine comes for the lock and when the hold ends, so
// it reports a long hold at the first of these two events after the
// limit.

// waiterArrived records that goroutine g comes for the lock at pc. The
// holder is another goroutine: a second WithLock call of the holder on
// one value never returns, and the linter rejects it. The caller holds
// m.mu.
func (m *monitor) waiterArrived(g uint64, key uintptr, pc uintptr) {
	// A goroutine waits on one lock at a time, so the membership check
	// is a map lookup, not a scan of the queue.
	if w, ok := m.waiting[g]; ok && w.key == key {
		w.pc = pc
		m.waiting[g] = w
	} else {
		if ok {
			m.removePending(g, w.key)
		}
		m.pending[key] = append(m.pending[key], g)
		m.waiting[g] = pendingWaiter{key: key, pc: pc}
	}
	hold, held := m.holding[key]
	if !held {
		return
	}
	hold.waiter = pc
	m.holding[key] = hold
	m.reportIfLong(hold)
}

// removePending keeps only live waiters in arrival order. The head and
// tail (a new arrival overtaking the queue) leave in constant time.
// The caller found g in waiting for key, so the queue contains g exactly once.
func (m *monitor) removePending(g uint64, key uintptr) {
	ws := m.pending[key]
	if ws[0] == g {
		ws = ws[1:]
	} else {
		i := len(ws) - 1
		for ws[i] != g {
			i--
		}
		ws = slices.Delete(ws, i, i+1)
	}
	if len(ws) == 0 {
		delete(m.pending, key)
		return
	}
	m.pending[key] = ws
}

// holdStarted opens a hold on the lock for goroutine g. Its wait is
// over; every other outstanding waiter still queues behind it, so the
// earliest is the waiter of the new hold. The caller holds m.mu. Its
// own queue entry leaves with the wait, so a reused goroutine id
// cannot resurrect it.
func (m *monitor) holdStarted(g uint64, key uintptr, pc uintptr) {
	hold := lockHold{site: pc, since: time.Now()}
	if w, ok := m.waiting[g]; ok {
		m.removePending(g, w.key)
		delete(m.waiting, g)
	}
	if ws := m.pending[key]; len(ws) != 0 {
		hold.waiter = m.waiting[ws[0]].pc
	}
	m.holding[key] = hold
}

// holdEnded forgets the hold of the lock. Outstanding waiters stay
// recorded: they queue behind the next hold as well. The caller holds
// m.mu.
func (m *monitor) holdEnded(key uintptr) {
	hold, held := m.holding[key]
	if !held {
		return
	}
	delete(m.holding, key)
	m.reportIfLong(hold)
}

func (m *monitor) reportIfLong(hold lockHold) {
	age := time.Since(hold.since)
	if hold.waiter == 0 || age < holdLimit() {
		return
	}
	key := keyOf(hold.site)
	if _, done := m.longHolds[key]; done {
		return
	}
	m.longHolds[key] = struct{}{}
	write(finding{
		rule:    "conc::lock_held_long",
		message: "a goroutine held a Locked value for " + age.Round(time.Millisecond).String() + " while another goroutine waited for it; the limit is " + holdLimit().String(),
		positions: []position{
			at(hold.site, "this WithLock call holds the value"),
			at(hold.waiter, "another goroutine waits for the value here"),
		},
		hint: "move the slow call out of the WithLock callback: copy what the call needs, leave the callback, then call; or keep the value in logos/sync.Hot when readers must not wait",
	})
}
