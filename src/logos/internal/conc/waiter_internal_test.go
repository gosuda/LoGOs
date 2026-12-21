// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package conc

import (
	"slices"
	"testing"
)

func TestHoldQueueRetainsOnlyLiveWaitersAfterOvertakes(t *testing.T) {
	m := &monitor{
		held:      map[uint64][]heldLock{},
		holding:   map[uintptr]lockHold{},
		pending:   map[uintptr][]uint64{},
		waiting:   map[uint64]pendingWaiter{},
		order:     map[uintptr]lockOrders{},
		alive:     map[uintptr]func() bool{},
		longHolds: map[statementKey]struct{}{},
	}
	waitingOn := func(key uintptr) int {
		n := 0
		for _, w := range m.waiting {
			if w.key == key {
				n++
			}
		}
		return n
	}
	const (
		keyA         = uintptr(0xA001)
		keyB         = uintptr(0xB002)
		headWaiterA  = uint64(900001)
		shieldWaiter = uint64(900002)
		olderWaiterA = uint64(900003)
		otherWaiterB = uint64(900004)
		holderB      = uint64(900005)
		overtakeBase = uint64(910000)
		overtakes    = 1024
		rejoinID     = overtakeBase + overtakes - 1
	)
	const (
		pcHeadFirst    = uintptr(0xC001)
		pcHeadWait     = uintptr(0xC002)
		pcShieldWait   = uintptr(0xC003)
		pcWaiterB      = uintptr(0xC004)
		pcOvertakeWait = uintptr(0xC005)
		pcOvertakeHold = uintptr(0xC006)
		pcOlderWait    = uintptr(0xC007)
		pcHeadHold     = uintptr(0xC008)
		pcRejoinWait   = uintptr(0xC009)
		pcShieldHold   = uintptr(0xC00A)
		pcOlderHold    = uintptr(0xC00B)
		pcRejoinHold   = uintptr(0xC00C)
		pcHoldB        = uintptr(0xC00D)
		pcWaiterBHold  = uintptr(0xC00E)
	)
	holdWitness := func(key uintptr, want uintptr, stage string) {
		t.Helper()
		if got := m.holding[key].waiter; got != want {
			t.Errorf("%s: witness = %#x; want %#x", stage, got, want)
		}
	}
	heldHold := func(g uint64, key uintptr, pc uintptr, stage string) {
		t.Helper()
		m.holdStarted(g, key, pc)
		if _, held := m.holding[key]; !held {
			t.Fatalf("%s: goroutine %d is not recorded as holding %#x", stage, g, key)
		}
	}

	m.waiterArrived(headWaiterA, keyA, pcHeadFirst)
	m.waiterArrived(headWaiterA, keyA, pcHeadWait)
	if got := m.waiting[headWaiterA]; got.key != keyA || got.pc != pcHeadWait {
		t.Errorf("head waiter record = %+v; want key %#x at its second arrival PC %#x", got, keyA, pcHeadWait)
	}
	m.waiterArrived(shieldWaiter, keyA, pcShieldWait)
	m.waiterArrived(otherWaiterB, keyB, pcWaiterB)
	if n := waitingOn(keyA); n != 2 {
		t.Errorf("before the overtakes: %d waiters on A; want 2", n)
	}
	if n := waitingOn(keyB); n != 1 {
		t.Errorf("before the overtakes: %d waiters on B; want 1", n)
	}

	witnessOK := true
	for i := range overtakes {
		g := overtakeBase + uint64(i)
		m.waiterArrived(g, keyA, pcOvertakeWait)
		m.holdStarted(g, keyA, pcOvertakeHold)
		witnessOK = witnessOK && m.holding[keyA].waiter == pcHeadWait
		m.holdEnded(keyA)
		if n := len(m.pending[keyA]); n != 2 {
			t.Errorf("after overtake cycle %d: pending queue on A = %v (%d slots); want exactly 2 slots (head and shield)", i, m.pending[keyA], n)
		}
	}
	if !witnessOK {
		t.Errorf("an overtaker's hold did not name the head waiter at PC %#x as its witness", pcHeadWait)
	}
	if got := m.waiting[headWaiterA]; got.key != keyA || got.pc != pcHeadWait {
		t.Errorf("head waiter record after the overtakes = %+v; want key %#x at PC %#x", got, keyA, pcHeadWait)
	}
	if got := m.waiting[otherWaiterB]; got.key != keyB || got.pc != pcWaiterB {
		t.Errorf("lock B waiter record after the overtakes = %+v; want key %#x at PC %#x", got, keyB, pcWaiterB)
	}

	m.waiterArrived(olderWaiterA, keyA, pcOlderWait)
	heldHold(headWaiterA, keyA, pcHeadHold, "head hold")
	holdWitness(keyA, pcShieldWait, "head hold")
	m.holdEnded(keyA)

	m.waiterArrived(rejoinID, keyA, pcRejoinWait)
	heldHold(shieldWaiter, keyA, pcShieldHold, "shield hold")
	holdWitness(keyA, pcOlderWait, "shield hold (want the older waiter, not the rejoined overtaker)")
	m.holdEnded(keyA)

	heldHold(olderWaiterA, keyA, pcOlderHold, "older hold")
	holdWitness(keyA, pcRejoinWait, "older hold")
	m.holdEnded(keyA)

	heldHold(rejoinID, keyA, pcRejoinHold, "rejoined overtaker hold")
	holdWitness(keyA, 0, "rejoined overtaker hold")
	m.holdEnded(keyA)

	if n := waitingOn(keyA); n != 0 {
		t.Errorf("after every A waiter held: %d still waiting; want 0", n)
	}
	if _, present := m.pending[keyA]; present {
		t.Errorf("pending slots for A remain after every waiter held: %v", m.pending[keyA])
	}

	heldHold(holderB, keyB, pcHoldB, "B holder hold")
	holdWitness(keyB, pcWaiterB, "B holder hold")
	m.holdEnded(keyB)
	heldHold(otherWaiterB, keyB, pcWaiterBHold, "B waiter hold")
	holdWitness(keyB, 0, "B waiter hold")
	m.holdEnded(keyB)

	m.forget(keyA)
	m.forget(keyB)
	if len(m.holding) != 0 || len(m.pending) != 0 || len(m.waiting) != 0 {
		t.Errorf("after cleanup: holding %v, pending %v, waiting %v; want all empty", m.holding, m.pending, m.waiting)
	}
}

func TestHoldStartedRemovesHeadAfterOvertake(t *testing.T) {
	m := newWaiterMonitor()
	const key = 1
	for g := uint64(1); g <= 4; g++ {
		m.waiterArrived(g, key, uintptr(g))
	}
	m.holdStarted(3, key, 30)
	if !slices.Equal(m.pending[key], []uint64{1, 2, 4}) {
		t.Fatalf("queue after overtake = %v", m.pending[key])
	}
	m.holdEnded(key)
	m.holdStarted(1, key, 10)
	if !slices.Equal(m.pending[key], []uint64{2, 4}) || m.holding[key].waiter != 2 {
		t.Errorf("queue after head acquired = %v, witness = %d", m.pending[key], m.holding[key].waiter)
	}
}

func newWaiterMonitor() *monitor {
	return &monitor{
		held:      map[uint64][]heldLock{},
		holding:   map[uintptr]lockHold{},
		pending:   map[uintptr][]uint64{},
		waiting:   map[uint64]pendingWaiter{},
		order:     map[uintptr]lockOrders{},
		alive:     map[uintptr]func() bool{},
		longHolds: map[statementKey]struct{}{},
	}
}

func TestHoldQueueSwitchKey(t *testing.T) {
	m := newWaiterMonitor()

	m.waiterArrived(1, 10, 11)
	m.waiterArrived(2, 10, 12)
	m.waiterArrived(3, 10, 13)

	m.waiterArrived(2, 20, 21)
	if !slices.Equal(m.pending[10], []uint64{1, 3}) {
		t.Errorf("after switching goroutine 2 to key 20: pending on key 10 = %v; want [1 3]", m.pending[10])
	}
	if !slices.Equal(m.pending[20], []uint64{2}) {
		t.Errorf("after switching goroutine 2 to key 20: pending on key 20 = %v; want [2]", m.pending[20])
	}

	m.waiterArrived(2, 10, 42)
	if _, present := m.pending[20]; present {
		t.Errorf("after switching goroutine 2 back to key 10: pending on key 20 = %v; want key 20 absent", m.pending[20])
	}
	if !slices.Equal(m.pending[10], []uint64{1, 3, 2}) {
		t.Errorf("after switching goroutine 2 back to key 10: pending on key 10 = %v; want [1 3 2]", m.pending[10])
	}

	m.holdStarted(1, 10, 101)
	m.holdEnded(10)
	m.holdStarted(3, 10, 103)
	if got := m.holding[10].waiter; got != 42 {
		t.Errorf("hold by goroutine 3: witness = %d; want 42", got)
	}
	m.holdEnded(10)

	m.forget(10)
	if _, waiting := m.waiting[2]; waiting {
		t.Errorf("after forget(10): waiter 2 is still recorded as waiting: %+v", m.waiting[2])
	}
	m.waiterArrived(2, 10, 42)
	if !slices.Equal(m.pending[10], []uint64{2}) {
		t.Errorf("after waiter 2 re-arrived on key 10: pending on key 10 = %v; want [2]", m.pending[10])
	}
}

func TestHoldStartedKeepsWaiterFIFOOrder(t *testing.T) {
	m := newWaiterMonitor()
	const (
		key          = uintptr(0xD001)
		holder       = uint64(930000)
		firstWaiter  = uint64(930001)
		secondWaiter = uint64(930002)
		thirdWaiter  = uint64(930003)
	)
	const (
		pcFirstWait  = uintptr(0xD101)
		pcSecondWait = uintptr(0xD102)
		pcThirdWait  = uintptr(0xD103)
		pcHolder     = uintptr(0xD104)
		pcFirstHold  = uintptr(0xD105)
		pcSecondHold = uintptr(0xD106)
		pcThirdHold  = uintptr(0xD107)
	)
	livePending := func() []uint64 {
		live := []uint64{}
		for _, g := range m.pending[key] {
			if _, waiting := m.waiting[g]; waiting {
				live = append(live, g)
			}
		}
		return live
	}
	wantPending := func(stage string, want []uint64) {
		t.Helper()
		if live := livePending(); !slices.Equal(live, want) {
			t.Errorf("%s: live pending waiters = %v, want FIFO order %v", stage, live, want)
		}
	}
	wantWitness := func(stage string, want uintptr) {
		t.Helper()
		if got := m.holding[key].waiter; got != want {
			t.Errorf("%s: witness = %#x, want %#x", stage, got, want)
		}
	}

	m.waiterArrived(firstWaiter, key, pcFirstWait)
	m.waiterArrived(secondWaiter, key, pcSecondWait)
	m.waiterArrived(thirdWaiter, key, pcThirdWait)
	wantPending("after the waiters arrived", []uint64{firstWaiter, secondWaiter, thirdWaiter})
	if !slices.Equal(m.pending[key], []uint64{firstWaiter, secondWaiter, thirdWaiter}) {
		t.Errorf("after the waiters arrived: pending = %v, want %v", m.pending[key], []uint64{firstWaiter, secondWaiter, thirdWaiter})
	}

	m.holdStarted(holder, key, pcHolder)
	wantWitness("holder hold", pcFirstWait)
	m.holdEnded(key)
	wantPending("holder hold", []uint64{firstWaiter, secondWaiter, thirdWaiter})

	m.holdStarted(firstWaiter, key, pcFirstHold)
	wantWitness("first waiter hold", pcSecondWait)
	m.holdEnded(key)
	wantPending("first waiter hold", []uint64{secondWaiter, thirdWaiter})

	m.holdStarted(secondWaiter, key, pcSecondHold)
	wantWitness("second waiter hold", pcThirdWait)
	m.holdEnded(key)
	wantPending("second waiter hold", []uint64{thirdWaiter})

	m.holdStarted(thirdWaiter, key, pcThirdHold)
	wantWitness("third waiter hold", 0)
	m.holdEnded(key)
	wantPending("third waiter hold", []uint64{})
}

func TestWaiterArrivedKeepsOneQueueEntry(t *testing.T) {
	m := newWaiterMonitor()
	const (
		key         = uintptr(0xE001)
		waiter      = uint64(940001)
		otherWaiter = uint64(940002)
	)
	const (
		pcFirstArrival  = uintptr(0xE101)
		pcSecondArrival = uintptr(0xE102)
		pcThirdArrival  = uintptr(0xE103)
		pcFourthArrival = uintptr(0xE104)
		pcOtherWait     = uintptr(0xE105)
	)

	countWaiter := func(id uint64) int {
		n := 0
		for _, queued := range m.pending[key] {
			if queued == id {
				n++
			}
		}
		return n
	}

	m.waiterArrived(waiter, key, pcFirstArrival)
	m.waiterArrived(waiter, key, pcSecondArrival)
	m.waiterArrived(waiter, key, pcThirdArrival)
	if n := countWaiter(waiter); n != 1 {
		t.Errorf("after three arrivals by goroutine %d: %d queue entries on %#x, want 1: pending = %v", waiter, n, key, m.pending[key])
	}
	if got := m.waiting[waiter]; got.key != key || got.pc != pcThirdArrival {
		t.Errorf("waiter record = %+v, want key %#x at its latest arrival PC %#x", got, key, pcThirdArrival)
	}

	m.waiterArrived(otherWaiter, key, pcOtherWait)
	m.waiterArrived(waiter, key, pcFourthArrival)
	if n := countWaiter(waiter); n != 1 {
		t.Errorf("after a further arrival by goroutine %d: %d queue entries on %#x, want 1: pending = %v", waiter, n, key, m.pending[key])
	}
	if n := countWaiter(otherWaiter); n != 1 {
		t.Errorf("after a further arrival by goroutine %d: %d queue entries on %#x, want 1: pending = %v", otherWaiter, n, key, m.pending[key])
	}
	if n := len(m.pending[key]); n != 2 {
		t.Errorf("after arrivals by two goroutines with repeats: %d pending entries on %#x, want 2: pending = %v", n, key, m.pending[key])
	}
	if got := m.waiting[waiter]; got.key != key || got.pc != pcFourthArrival {
		t.Errorf("waiter record = %+v, want key %#x at its latest arrival PC %#x", got, key, pcFourthArrival)
	}
}
