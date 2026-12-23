// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
)

func TestGroupStageGoexit(t *testing.T) {
	for n, name := range []string{"single", "pending"} {
		t.Run(name, func(t *testing.T) {
			eachEntry[int, LeaveResultOpen[int]](t, func(t *testing.T, run entryFunc[int]) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				calls := 0
				seq := run(ctx, 1, n+1, func(context.Context, int) (int, bool, error) {
					calls++
					runtime.Goexit()
					return 0, false, nil
				})
				out := startStage(seq, nil)
				synctest.Wait()
				select {
				case d := <-out:
					if calls != 1 || d.pan != nil || d.err == nil || len(d.rs) != 0 {
						t.Fatalf("calls = %d, result = %+v, want one call and only a terminal error", calls, d)
					}
				default:
					cancel()
					finished(t, out)
					t.Fatal("stage stalled after Goexit until external cancellation")
				}
			})
		})
	}
}

func TestGroupStageGoexitSiblings(t *testing.T) {
	for name, run := range entries[*tracked, CloseResult[*tracked]]() {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var log closeLog
				prefix, completed := &tracked{0, &log}, &tracked{2, &log}
				head, exit, hold := make(chan struct{}), make(chan struct{}), make(chan struct{})
				seq := run(ctx, 4, 4, func(ctx context.Context, i int) (*tracked, bool, error) {
					switch i {
					case 0:
						<-head
						return prefix, true, nil
					case 1:
						<-exit
						runtime.Goexit()
					case 2:
						return completed, true, nil
					}
					<-ctx.Done()
					<-hold
					return &tracked{3, &log}, true, nil
				})
				out := startStage(seq, nil)
				synctest.Wait()
				close(exit)
				synctest.Wait()
				close(head)
				synctest.Wait()
				if len(out) != 0 {
					t.Error("stage returned before the last worker was released")
				}
				close(hold)
				synctest.Wait()
				if len(out) == 0 {
					cancel()
					finished(t, out)
					t.Fatal("stage did not cancel and join siblings after Goexit")
				}
				d := finished(t, out)
				want, discarded := prefix, []int{2, 3}
				if name == "seq-unordered" || name == "chan-unordered" {
					want, discarded = completed, []int{0, 3}
				}
				closed := log.snapshot()
				slices.Sort(closed)
				if d.pan != nil || d.err == nil || !slices.Equal(d.rs, []*tracked{want}) || !slices.Equal(closed, discarded) {
					t.Fatalf("result = %+v, closed = %v, want result %d then error and closed %v", d, closed, want.id, discarded)
				}
			})
		})
	}
}

func TestGroupStageGoexitDeferredPanic(t *testing.T) {
	eachEntry[int, LeaveResultOpen[int]](t, func(t *testing.T, run entryFunc[int]) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		seq := run(ctx, 1, 1, func(context.Context, int) (int, bool, error) {
			defer func() { panic("cleanup failed") }()
			runtime.Goexit()
			return 0, false, nil
		})
		out := startStage(seq, nil)
		synctest.Wait()
		select {
		case d := <-out:
			pe, ok := errors.AsType[*PanicError](d.err)
			if d.pan != nil || len(d.rs) != 0 || !ok || pe.Value != "cleanup failed" {
				t.Fatalf("result = %+v, want no panic, no results, and a *PanicError %q", d, "cleanup failed")
			}
		default:
			cancel()
			finished(t, out)
			t.Fatal("stage stalled after deferred panic during Goexit until external cancellation")
		}
	})
}
