// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package maps_test

import (
	stdmaps "maps"
	"math"
	"slices"
	"testing"

	logosmaps "logos/maps"
)

func keysOf[K comparable, V any](m *logosmaps.Ordered[K, V]) []K {
	var out []K
	for k := range m.Keys() {
		out = append(out, k)
	}
	return out
}

func checkModel[K comparable, V comparable](t *testing.T, step int, m *logosmaps.Ordered[K, V], want map[K]V, order []K) {
	t.Helper()
	if m.Len() != len(want) {
		t.Fatalf("step %d: Len = %d, want %d", step, m.Len(), len(want))
	}
	for k, v := range want {
		if got, ok := m.Get(k); !ok || got != v {
			t.Fatalf("step %d: Get(%v) = (%v, %v), want (%v, true)", step, k, got, ok, v)
		}
		i, ok := m.Index(k)
		if !ok {
			t.Fatalf("step %d: Index(%v) missing", step, k)
		}
		ak, av := m.At(i)
		if ak != k || av != v {
			t.Fatalf("step %d: At(Index(%v)) = (%v, %v), want (%v, %v)", step, k, ak, av, k, v)
		}
	}
	if got := keysOf(m); !slices.Equal(got, order) {
		t.Fatalf("step %d: order = %v, want %v", step, got, order)
	}
	var kv []K
	for k, v := range m.All() {
		if w, ok := want[k]; !ok || w != v {
			t.Fatalf("step %d: All yielded (%v, %v), model has (%v, %v)", step, k, v, w, ok)
		}
		kv = append(kv, k)
	}
	if !slices.Equal(kv, order) {
		t.Fatalf("step %d: All order = %v, want %v", step, kv, order)
	}
	var vals []V
	for v := range m.Values() {
		vals = append(vals, v)
	}
	if len(vals) != len(order) {
		t.Fatalf("step %d: Values yielded %d, want %d", step, len(vals), len(order))
	}
	for i, k := range order {
		if vals[i] != want[k] {
			t.Fatalf("step %d: Values[%d] = %v, want %v", step, i, vals[i], want[k])
		}
	}
}

func TestSetKeepsFirstInsertionPosition(t *testing.T) {
	var m logosmaps.Ordered[string, int]
	if i, inserted := m.Set("b", 2); i != 0 || !inserted {
		t.Fatalf(`Set("b") = (%d, %v), want (0, true)`, i, inserted)
	}
	if i, inserted := m.Set("a", 1); i != 1 || !inserted {
		t.Fatalf(`Set("a") = (%d, %v), want (1, true)`, i, inserted)
	}
	if i, inserted := m.Set("b", 20); i != 0 || inserted {
		t.Fatalf(`Set("b") again = (%d, %v), want (0, false)`, i, inserted)
	}
	if got := keysOf(&m); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("order = %q, want [b a]", got)
	}
	if v, ok := m.Get("b"); !ok || v != 20 {
		t.Fatalf(`Get("b") = (%d, %v), want (20, true)`, v, ok)
	}
}

func TestZeroValueUsable(t *testing.T) {
	var m logosmaps.Ordered[int, string]
	if m.Len() != 0 {
		t.Fatalf("Len = %d, want 0", m.Len())
	}
	if _, ok := m.Get(1); ok {
		t.Fatal("Get on empty map reported ok")
	}
	if _, ok := m.Index(1); ok {
		t.Fatal("Index on empty map reported ok")
	}
	if n := len(keysOf(&m)); n != 0 {
		t.Fatalf("Keys on empty map yielded %d entries, want 0", n)
	}
	m.Clear()
	if _, inserted := m.Set(7, "seven"); !inserted {
		t.Fatal("Set on zero value did not insert")
	}
	if v, ok := m.Get(7); !ok || v != "seven" {
		t.Fatalf("Get(7) = (%q, %v), want (seven, true)", v, ok)
	}
}

func TestModelAgainstBuiltinMap(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	want := map[int]int{}
	var order []int
	present := map[int]bool{}
	for step := range 2000 {
		switch step % 7 {
		case 0, 1, 2, 6:
			k := (step*2654435761 + 1013904223) % 61
			v := step
			wasNew := !present[k]
			if wasNew {
				present[k] = true
				order = append(order, k)
			}
			want[k] = v
			i, inserted := m.Set(k, v)
			if inserted != wasNew {
				t.Fatalf("step %d: Set(%d) inserted = %v, want %v", step, k, inserted, wasNew)
			}
			if i != slices.Index(order, k) {
				t.Fatalf("step %d: Set(%d) index = %d, want %d", step, k, i, slices.Index(order, k))
			}
		case 3:
			k := (step * 40503) % 61
			had := present[k]
			delete(want, k)
			if had {
				present[k] = false
				at := slices.Index(order, k)
				order = slices.Delete(order, at, at+1)
			}
			if got := m.Delete(k); got != had {
				t.Fatalf("step %d: Delete(%d) = %v, want %v", step, k, got, had)
			}
		case 4:
			k := (step * 99991) % 61
			got, ok := m.Get(k)
			w, wok := want[k]
			if ok != wok || got != w {
				t.Fatalf("step %d: Get(%d) = (%d, %v), want (%d, %v)", step, k, got, ok, w, wok)
			}
		case 5:
			k := (step * 77) % 61
			i, ok := m.Index(k)
			if _, wok := want[k]; wok != ok || (ok && order[i] != k) {
				t.Fatalf("step %d: Index(%d) = (%d, %v)", step, k, i, ok)
			}
		}
		checkModel(t, step, &m, want, order)
	}
}

func TestDeleteKeepsOrder(t *testing.T) {
	var m logosmaps.Ordered[string, int]
	for i, k := range []string{"a", "b", "c", "d"} {
		m.Set(k, i)
	}
	if !m.Delete("b") {
		t.Fatal("Delete(b) = false, want true")
	}
	if m.Delete("missing") {
		t.Fatal("Delete(missing) = true, want false")
	}
	if got := keysOf(&m); !slices.Equal(got, []string{"a", "c", "d"}) {
		t.Fatalf("order after Delete = %q, want [a c d]", got)
	}
	for want, k := range []string{"a", "c", "d"} {
		i, ok := m.Index(k)
		if !ok || i != want {
			t.Fatalf("Index(%q) = (%d, %v), want (%d, true)", k, i, ok, want)
		}
	}
}

func TestRangeDeleteCurrentVisitsEveryEntryOnce(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	for k := range 10 {
		m.Set(k, k*100)
	}
	visited := map[int]int{}
	for k, v := range m.All() {
		if _, dup := visited[k]; dup {
			t.Fatalf("visited %d twice", k)
		}
		visited[k] = v
		if !m.Delete(k) {
			t.Fatalf("Delete(%d) during range failed", k)
		}
	}
	if len(visited) != 10 {
		t.Fatalf("visited %d entries, want 10", len(visited))
	}
	for k, v := range visited {
		if v != k*100 {
			t.Fatalf("visited[%d] = %d, want %d", k, v, k*100)
		}
	}
	if m.Len() != 0 {
		t.Fatalf("Len after deleting all during range = %d, want 0", m.Len())
	}
}

func TestRangeDeleteOtherKeysStaysDefined(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	for k := range 6 {
		m.Set(k, k)
	}
	var seen []int
	for k := range m.Keys() {
		seen = append(seen, k)
		if k == 1 {
			m.Delete(4)
			m.Delete(5)
		}
	}
	if !slices.Equal(seen, []int{0, 1, 2, 3}) {
		t.Fatalf("seen = %v, want [0 1 2 3]", seen)
	}
	var m2 logosmaps.Ordered[int, int]
	for k := range 6 {
		m2.Set(k, k)
	}
	var seenLate []int
	for k := range m2.Keys() {
		seenLate = append(seenLate, k)
		if k == 4 {
			m2.Delete(0)
			m2.Delete(1)
		}
	}
	if !slices.Equal(seenLate, []int{0, 1, 2, 3, 4, 5}) {
		t.Fatalf("seenLate = %v, want [0 1 2 3 4 5]", seenLate)
	}
}

func TestRangeReinsertCurrentVisitsSuccessorThenTail(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	for k := range 4 {
		m.Set(k, k)
	}
	var seen []int
	for k, v := range m.All() {
		seen = append(seen, k)
		if k == 1 && v == 1 {
			m.Delete(1)
			m.Set(1, 100+1)
		}
	}
	if !slices.Equal(seen, []int{0, 1, 2, 3, 1}) {
		t.Fatalf("seen = %v, want [0 1 2 3 1]", seen)
	}
}

func TestAllVisitsNaNOnceAndTerminates(t *testing.T) {
	var m logosmaps.Ordered[float64, int]
	m.Set(1, 10)
	m.Set(math.NaN(), 20)
	m.Set(2, 30)
	m.Set(3, 40)
	if m.Len() != 4 {
		t.Fatalf("Len = %d, want 4", m.Len())
	}
	var seenKeys []float64
	var seenVals []int
	nanCount := 0
	for k, v := range m.All() {
		if len(seenKeys) >= 10 {
			t.Fatalf("All did not terminate: yielded more than 10 entries, keys so far = %v", seenKeys)
		}
		seenKeys = append(seenKeys, k)
		seenVals = append(seenVals, v)
		if math.IsNaN(k) {
			nanCount++
		}
	}
	if nanCount != 1 {
		t.Fatalf("All visited NaN %d times, want 1 (keys = %v)", nanCount, seenKeys)
	}
	if len(seenKeys) != 4 {
		t.Fatalf("All visited %d entries, want 4 (keys = %v)", len(seenKeys), seenKeys)
	}
	if seenKeys[0] != 1 || !math.IsNaN(seenKeys[1]) || seenKeys[2] != 2 || seenKeys[3] != 3 {
		t.Fatalf("All keys = %v, want [1 NaN 2 3]", seenKeys)
	}
	if !slices.Equal(seenVals, []int{10, 20, 30, 40}) {
		t.Fatalf("All values = %v, want [10 20 30 40]", seenVals)
	}
}

func TestAllDeleteEarlierAndCurrentVisitsSurvivors(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	for k := range 8 {
		m.Set(k, k*10)
	}
	var seen []int
	for k, v := range m.All() {
		seen = append(seen, k)
		if v != k*10 {
			t.Fatalf("All yielded (%d, %d), want (%d, %d)", k, v, k, k*10)
		}
		if k == 1 {
			if !m.Delete(0) {
				t.Fatal("Delete(0) during All = false, want true")
			}
		}
		if k == 3 {
			if !m.Delete(2) {
				t.Fatal("Delete(2) during All = false, want true")
			}
			if !m.Delete(3) {
				t.Fatal("Delete(3) during All = false, want true")
			}
		}
		if k == 5 {
			if !m.Delete(1) {
				t.Fatal("Delete(1) during All = false, want true")
			}
			if !m.Delete(4) {
				t.Fatal("Delete(4) during All = false, want true")
			}
			if !m.Delete(5) {
				t.Fatal("Delete(5) during All = false, want true")
			}
		}
	}
	if !slices.Equal(seen, []int{0, 1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("seen = %v, want [0 1 2 3 4 5 6 7]", seen)
	}
	if got := keysOf(&m); !slices.Equal(got, []int{6, 7}) {
		t.Fatalf("keys after All = %v, want [6 7]", got)
	}
}

func TestAllDeleteCurrentAndEarlierSkipsNothing(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	for k := range 10 {
		m.Set(k, k)
	}
	var seen []int
	for k, v := range m.All() {
		seen = append(seen, k)
		if v != k {
			t.Fatalf("All yielded (%d, %d), want (%d, %d)", k, v, k, k)
		}
		if k%2 == 1 {
			if !m.Delete(k - 1) {
				t.Fatalf("Delete(%d) during All = false, want true", k-1)
			}
			if !m.Delete(k) {
				t.Fatalf("Delete(%d) during All = false, want true", k)
			}
		}
	}
	if !slices.Equal(seen, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Fatalf("seen = %v, want [0 1 2 3 4 5 6 7 8 9]", seen)
	}
	if m.Len() != 0 {
		t.Fatalf("Len after All = %d, want 0", m.Len())
	}
}

func TestAllClearStopsEvenWhenRepopulated(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	for k := range 6 {
		m.Set(k, k*100)
	}
	var seen []int
	for k, v := range m.All() {
		seen = append(seen, k)
		if v != k*100 {
			t.Fatalf("All yielded (%d, %d), want (%d, %d)", k, v, k, k*100)
		}
		if k == 1 {
			m.Clear()
			m.Set(2, 999)
			m.Set(100, 1000)
			m.Set(101, 1010)
		}
	}
	if !slices.Equal(seen, []int{0, 1}) {
		t.Fatalf("seen = %v, want [0 1]", seen)
	}
	if got := keysOf(&m); !slices.Equal(got, []int{2, 100, 101}) {
		t.Fatalf("keys after All = %v, want [2 100 101]", got)
	}
	if v, ok := m.Get(2); !ok || v != 999 {
		t.Fatalf("Get(2) = (%d, %v), want (999, true)", v, ok)
	}
	if v, ok := m.Get(100); !ok || v != 1000 {
		t.Fatalf("Get(100) = (%d, %v), want (1000, true)", v, ok)
	}
	if v, ok := m.Get(101); !ok || v != 1010 {
		t.Fatalf("Get(101) = (%d, %v), want (1010, true)", v, ok)
	}
}

func TestAllClearDuringIterationProperty(t *testing.T) {
	for _, size := range []int{1, 2, 5, 10} {
		for clearAt := range size {
			for _, repopulate := range []bool{false, true} {
				var m logosmaps.Ordered[int, int]
				for k := range size {
					m.Set(k, k)
				}
				var seen []int
				for k := range m.All() {
					seen = append(seen, k)
					if len(seen) > size+4 {
						t.Fatalf("size=%d clearAt=%d repopulate=%v: All did not stop after Clear, seen = %v", size, clearAt, repopulate, seen)
					}
					if k == clearAt {
						m.Clear()
						if repopulate {
							m.Set(100, 100)
							m.Set(101, 101)
						}
					}
				}
				want := make([]int, clearAt+1)
				for i := range want {
					want[i] = i
				}
				if !slices.Equal(seen, want) {
					t.Fatalf("size=%d clearAt=%d repopulate=%v: seen = %v, want %v", size, clearAt, repopulate, seen, want)
				}
				if repopulate {
					if got := keysOf(&m); !slices.Equal(got, []int{100, 101}) {
						t.Fatalf("size=%d clearAt=%d repopulate=true: keys after iteration = %v, want [100 101]", size, clearAt, got)
					}
				} else if m.Len() != 0 {
					t.Fatalf("size=%d clearAt=%d repopulate=false: Len after Clear = %d, want 0", size, clearAt, m.Len())
				}
			}
		}
	}
}

func TestModelAgainstBuiltinMapWithClear(t *testing.T) {
	var m logosmaps.Ordered[int, int]
	want := map[int]int{}
	var order []int

	// Clear on a zero-value, empty map must be a no-op.
	m.Clear()
	checkModel(t, -1, &m, want, order)

	// Deterministic pseudo-random operation sequence (xorshift64).
	x := uint64(0x9E3779B97F4A7C15)
	next := func(n uint64) uint64 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return x % n
	}
	for step := range 2000 {
		op := next(10)
		if step%101 == 100 {
			op = 8 // Guarantee periodic clears regardless of the random draw.
		}
		k := int(next(61))
		switch op {
		case 0, 1, 2, 9:
			v := step
			_, present := want[k]
			if !present {
				order = append(order, k)
			}
			want[k] = v
			i, inserted := m.Set(k, v)
			if inserted == present {
				t.Fatalf("step %d: Set(%d) inserted = %v, want %v", step, k, inserted, !present)
			}
			if i != slices.Index(order, k) {
				t.Fatalf("step %d: Set(%d) index = %d, want %d", step, k, i, slices.Index(order, k))
			}
		case 3, 4:
			_, had := want[k]
			delete(want, k)
			if had {
				at := slices.Index(order, k)
				order = slices.Delete(order, at, at+1)
			}
			if got := m.Delete(k); got != had {
				t.Fatalf("step %d: Delete(%d) = %v, want %v", step, k, got, had)
			}
		case 5:
			got, ok := m.Get(k)
			w, wok := want[k]
			if ok != wok || got != w {
				t.Fatalf("step %d: Get(%d) = (%d, %v), want (%d, %v)", step, k, got, ok, w, wok)
			}
		case 6:
			i, ok := m.Index(k)
			if _, wok := want[k]; wok != ok || (ok && order[i] != k) {
				t.Fatalf("step %d: Index(%d) = (%d, %v)", step, k, i, ok)
			}
		case 7:
			if len(order) > 0 {
				i := int(next(uint64(len(order))))
				ak, av := m.At(i)
				if ak != order[i] || av != want[ak] {
					t.Fatalf("step %d: At(%d) = (%d, %d), want (%d, %d)", step, i, ak, av, order[i], want[order[i]])
				}
			}
		case 8:
			m.Clear()
			clear(want)
			order = nil
		}
		checkModel(t, step, &m, want, order)
	}
	m.Clear()
	clear(want)
	order = nil
	checkModel(t, 2000, &m, want, order)

	// A key inserted after Clear must be treated as newly inserted at index 0,
	// even if it (or other stale state) was present before the Clear.
	want[42] = 4200
	order = append(order, 42)
	if i, inserted := m.Set(42, 4200); i != 0 || !inserted {
		t.Fatalf("Set(42) after Clear = (%d, %v), want (0, true)", i, inserted)
	}
	checkModel(t, 2001, &m, want, order)
}

func TestClearAndAt(t *testing.T) {
	var m logosmaps.Ordered[string, int]
	m.Set("x", 1)
	m.Set("y", 2)
	m.Clear()
	if m.Len() != 0 {
		t.Fatalf("Len after Clear = %d, want 0", m.Len())
	}
	if _, ok := m.Get("x"); ok {
		t.Fatal("Get after Clear reported ok")
	}
	m.Set("z", 3)
	if v, ok := m.Get("z"); !ok || v != 3 {
		t.Fatalf(`Get("z") = (%d, %v), want (3, true)`, v, ok)
	}
	k, v := m.At(0)
	if k != "z" || v != 3 {
		t.Fatalf("At(0) = (%q, %d), want (z, 3)", k, v)
	}
	for _, i := range []int{-1, 1, 99} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("At(%d) did not panic", i)
				}
			}()
			m.At(i)
		}()
	}
}

func TestMatchesStdMapsContent(t *testing.T) {
	var m logosmaps.Ordered[string, int]
	plain := map[string]int{}
	keys := []string{"pear", "fig", "date", "apple", "fig", "kiwi", "date"}
	for i, k := range keys {
		m.Set(k, i)
		plain[k] = i
	}
	if got := stdmaps.Collect(m.All()); !stdmaps.Equal(got, plain) {
		t.Fatalf("Collect(All) = %v, want %v", got, plain)
	}
	if got := keysOf(&m); !slices.Equal(got, []string{"pear", "fig", "date", "apple", "kiwi"}) {
		t.Fatalf("order = %q, want first-insertion order", got)
	}
}

func FuzzOrderedAgainstModel(f *testing.F) {
	f.Add(uint64(1), uint64(64), uint64(7))
	f.Fuzz(func(t *testing.T, seed, mod, ops uint64) {
		if mod < 2 {
			mod = 2
		}
		if mod > 64 {
			mod = 64
		}
		if ops > 500 {
			ops = 500
		}
		x := seed | 1
		next := func(n uint64) uint64 {
			x ^= x << 13
			x ^= x >> 7
			x ^= x << 17
			return x % n
		}
		var m logosmaps.Ordered[uint64, uint64]
		want := map[uint64]uint64{}
		var order []uint64
		present := map[uint64]bool{}
		for range ops {
			k := next(mod)
			switch next(4) {
			case 0, 3:
				v := next(1000000)
				if !present[k] {
					present[k] = true
					order = append(order, k)
				}
				want[k] = v
				m.Set(k, v)
			case 1:
				had := present[k]
				delete(want, k)
				if had {
					present[k] = false
					at := slices.Index(order, k)
					order = slices.Delete(order, at, at+1)
				}
				if got := m.Delete(k); got != had {
					t.Fatalf("Delete(%d) = %v, want %v", k, got, had)
				}
			case 2:
				got, ok := m.Get(k)
				wantV, wantOk := want[k]
				if ok != wantOk || got != wantV {
					t.Fatalf("Get(%d) = (%d, %v), want (%d, %v)", k, got, ok, wantV, wantOk)
				}
			}
		}
		if m.Len() != len(want) {
			t.Fatalf("Len = %d, want %d", m.Len(), len(want))
		}
		var got []uint64
		for k := range m.Keys() {
			got = append(got, k)
		}
		if !slices.Equal(got, order) {
			t.Fatalf("order = %v, want %v", got, order)
		}
	})
}
