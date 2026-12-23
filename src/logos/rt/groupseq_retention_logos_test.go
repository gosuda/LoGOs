// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"context"
	"iter"
	"runtime"
	"testing"
	"weak"
)

type stagePayload [1024]byte

type retentionResult struct {
	payload *stagePayload
	closed  *weak.Pointer[stagePayload]
}

func (r *retentionResult) Close() error {
	*r.closed = weak.Make(r.payload)
	return nil
}

type stageWork = func(context.Context, *stagePayload) (*retentionResult, bool, error)

type stageKind struct {
	name     string
	fromSeq  func(context.Context, int, iter.Seq[*stagePayload], stageWork) iter.Seq2[*retentionResult, error]
	fromChan func(context.Context, int, <-chan *stagePayload, stageWork) iter.Seq2[*retentionResult, error]
}

func completedStage(t *testing.T, kind stageKind, exit string) (iter.Seq2[*retentionResult, error], map[string]weak.Pointer[stagePayload]) {
	t.Helper()
	source, callback, consumer, parent := new(stagePayload), new(stagePayload), new(stagePayload), new(stagePayload)
	refs := map[string]weak.Pointer[stagePayload]{
		"source":   weak.Make(source),
		"callback": weak.Make(callback),
		"consumer": weak.Make(consumer),
		"context":  weak.Make(parent),
	}
	type key struct{}
	ctx := context.WithValue(t.Context(), key{}, parent)
	started := make(chan struct{})
	var discarded weak.Pointer[stagePayload]
	work := func(ctx context.Context, input *stagePayload) (*retentionResult, bool, error) {
		runtime.KeepAlive(callback)
		if input != nil {
			close(started)
			<-ctx.Done()
			return &retentionResult{new(stagePayload), &discarded}, true, nil
		}
		if exit != "complete" {
			<-started
		}
		return &retentionResult{}, true, nil
	}
	var seq iter.Seq2[*retentionResult, error]
	if exit == "complete" {
		seq = kind.fromSeq(ctx, 2, func(yield func(*stagePayload) bool) {
			yield(nil)
			runtime.KeepAlive(source)
		}, work)
	} else {
		ch := make(chan *stagePayload, 3)
		ch <- nil
		ch <- new(stagePayload)
		ch <- source
		close(ch)
		seq = kind.fromChan(ctx, 2, ch, work)
	}
	consumeStage(t, seq, consumer, exit)
	if exit != "complete" {
		if discarded == (weak.Pointer[stagePayload]{}) {
			t.Fatal("undelivered result was not closed before return")
		}
		refs["discarded"] = discarded
	}
	return seq, refs
}

func consumeStage(t *testing.T, seq iter.Seq2[*retentionResult, error], consumer *stagePayload, exit string) {
	t.Helper()
	var yielded int
	got := panicOf(func() {
		seq(func(r *retentionResult, err error) bool {
			runtime.KeepAlive(consumer)
			yielded++
			if err != nil || r == nil || yielded != 1 {
				t.Fatalf("yield %d: result = %v, err = %v", yielded, r, err)
			}
			loser := make(chan any, 1)
			go func() {
				loser <- panicOf(func() { seq(func(*retentionResult, error) bool { return false }) })
			}()
			if p := <-loser; p != rangedTwice {
				t.Fatalf("concurrent range panic = %v, want %q", p, rangedTwice)
			}
			if exit == "panic" {
				panic("consumer panic")
			}
			return exit == "complete"
		})
	})
	var want any
	if exit == "panic" {
		want = "consumer panic"
	}
	if got != want || yielded != 1 {
		t.Fatalf("panic = %v, yields = %d, want %v and 1", got, yielded, want)
	}
}

func liveStagePayloads[K comparable](refs map[K]weak.Pointer[stagePayload]) []K {
	var live []K
	for k, ref := range refs {
		if ref.Value() != nil {
			live = append(live, k)
		}
	}
	return live
}

func assertOnlyControlsLive(t *testing.T, seq iter.Seq2[*retentionResult, error], refs map[string]weak.Pointer[stagePayload]) {
	t.Helper()
	controls := make([]*stagePayload, len(refs))
	held := make(map[int]weak.Pointer[stagePayload])
	for i := range controls {
		controls[i] = new(stagePayload)
		held[i] = weak.Make(controls[i])
	}
	for range 3 {
		runtime.GC()
	}
	live := len(liveStagePayloads(held))
	retained := liveStagePayloads(refs)
	runtime.KeepAlive(controls)
	runtime.KeepAlive(seq)
	t.Logf("live payloads: iterator %d/%d, control %d/%d", len(retained), len(refs), live, len(held))
	if live != len(held) || len(retained) != 0 {
		t.Errorf("retained %v; want only the controls live", retained)
	}
}

func TestGroupStageReleasesFinishedIterator(t *testing.T) {
	for _, kind := range []stageKind{
		{
			"ordered",
			GroupSeq[*stagePayload, *retentionResult, CloseResult[*retentionResult]],
			GroupChan[*stagePayload, *retentionResult, CloseResult[*retentionResult]],
		},
		{
			"unordered",
			GroupSeqUnordered[*stagePayload, *retentionResult, CloseResult[*retentionResult]],
			GroupChanUnordered[*stagePayload, *retentionResult, CloseResult[*retentionResult]],
		},
	} {
		for _, exit := range []string{"complete", "stop", "panic"} {
			t.Run(kind.name+"/"+exit, func(t *testing.T) {
				seq, refs := completedStage(t, kind, exit)
				assertOnlyControlsLive(t, seq, refs)
			})
		}
	}
}
