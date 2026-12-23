// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"context"
	"errors"
	"iter"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestGroupStageWindowBoundsOutstandingResultsOnEveryEntry(t *testing.T) {
	eachEntry[int, LeaveResultOpen[int]](t, func(t *testing.T, run entryFunc[int]) {
		const limit, total = 3, 40
		var outstanding, high atomic.Int32
		seq := run(t.Context(), limit, total, func(_ context.Context, i int) (int, bool, error) {
			raise(&high, outstanding.Add(1))
			return i, true, nil
		})
		d := finished(t, startStage(seq, func(int) bool {
			time.Sleep(time.Millisecond)
			outstanding.Add(-1)
			return true
		}))
		if d.err != nil || len(d.rs) != total {
			t.Fatalf("len(rs) = %d, err = %v, want %d, nil", len(d.rs), d.err, total)
		}
		if high.Load() > limit {
			t.Fatalf("children in flight plus finished results not yet consumed reached %d, want at most %d", high.Load(), limit)
		}
	})
}

func TestGroupStageReturnsTheParentErrorWhenAnInFlightChildIgnoresTheCancel(t *testing.T) {
	eachEntry[int, LeaveResultOpen[int]](t, func(t *testing.T, run entryFunc[int]) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		gate := make(chan struct{})
		seq := run(ctx, 1, 1, func(_ context.Context, i int) (int, bool, error) {
			<-gate
			return i, true, nil
		})
		c := startStage(seq, nil)
		synctest.Wait()
		cancel()
		synctest.Wait()
		close(gate)
		if d := finished(t, c); !errors.Is(d.err, context.Canceled) {
			t.Fatalf("rs = %v, err = %v, want context.Canceled", d.rs, d.err)
		}
	})
}

func TestGroupChanEndsWhenTheParentIsCancelledWhileTheChannelIsQuiet(t *testing.T) {
	for name, entry := range map[string]func(context.Context, <-chan int, func(context.Context, int) (int, bool, error)) iter.Seq2[int, error]{
		"chan": func(ctx context.Context, src <-chan int, f func(context.Context, int) (int, bool, error)) iter.Seq2[int, error] {
			return GroupChan[int, int, LeaveResultOpen[int]](ctx, 2, src, f)
		},
		"chan-unordered": func(ctx context.Context, src <-chan int, f func(context.Context, int) (int, bool, error)) iter.Seq2[int, error] {
			return GroupChanUnordered[int, int, LeaveResultOpen[int]](ctx, 2, src, f)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ch := make(chan int)
				seq := entry(ctx, ch, func(_ context.Context, v int) (int, bool, error) { return v, true, nil })
				c := startStage(seq, nil)
				synctest.Wait()
				select {
				case d := <-c:
					t.Fatalf("the range ended before the cancel: rs = %v, err = %v", d.rs, d.err)
				default:
				}
				cancel()
				d := finished(t, c)
				if !errors.Is(d.err, context.Canceled) || len(d.rs) != 0 {
					t.Fatalf("rs = %v, err = %v, want none, context.Canceled", d.rs, d.err)
				}
			})
		})
	}
}

func TestGroupSeqBlockedSourceDelaysDeliveryAndCancellationUntilItYields(t *testing.T) {
	for name, entry := range map[string]func(context.Context, iter.Seq[int], func(context.Context, int) (int, bool, error)) iter.Seq2[int, error]{
		"seq": func(ctx context.Context, src iter.Seq[int], f func(context.Context, int) (int, bool, error)) iter.Seq2[int, error] {
			return GroupSeq[int, int, LeaveResultOpen[int]](ctx, 2, src, f)
		},
		"seq-unordered": func(ctx context.Context, src iter.Seq[int], f func(context.Context, int) (int, bool, error)) iter.Seq2[int, error] {
			return GroupSeqUnordered[int, int, LeaveResultOpen[int]](ctx, 2, src, f)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				release := make(chan struct{})
				src := func(yield func(int) bool) {
					if yield(1) {
						<-release
					}
				}
				var delivered atomic.Int32
				seq := entry(ctx, src, func(_ context.Context, v int) (int, bool, error) { return v, true, nil })
				c := startStage(seq, func(int) bool {
					delivered.Add(1)
					return true
				})
				synctest.Wait()
				cancel()
				synctest.Wait()
				select {
				case d := <-c:
					t.Fatalf("the range ended while the source was blocked: rs = %v, err = %v", d.rs, d.err)
				default:
				}
				if delivered.Load() != 0 {
					t.Fatalf("delivered %d results while the source was blocked, want none", delivered.Load())
				}
				close(release)
				d := finished(t, c)
				if !errors.Is(d.err, context.Canceled) || !slices.Equal(d.rs, nil) {
					t.Fatalf("rs = %v, err = %v, want none, context.Canceled", d.rs, d.err)
				}
			})
		})
	}
}

func TestGroupSeqFailureBeforeParentCancel(t *testing.T) {
	child := errors.New("child failure")
	for name, entry := range map[string]func(context.Context, int, iter.Seq[int], func(context.Context, int) (int, bool, error)) iter.Seq2[int, error]{
		"ordered":   GroupSeq[int, int, LeaveResultOpen[int]],
		"unordered": GroupSeqUnordered[int, int, LeaveResultOpen[int]],
	} {
		run := func(t *testing.T, callback func(context.Context, int) (int, bool, error)) error {
			t.Helper()
			var result stageResult[int]
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				releaseSource := make(chan struct{})
				src := func(yield func(int) bool) {
					if yield(1) {
						<-releaseSource
					}
				}
				c := startStage(entry(ctx, 2, src, callback), nil)
				synctest.Wait()
				cancel()
				close(releaseSource)
				result = finished(t, c)
			})
			if len(result.rs) != 0 || result.pan != nil {
				t.Fatalf("results = %v, panic = %v, want neither", result.rs, result.pan)
			}
			return result.err
		}
		t.Run(name+"/error", func(t *testing.T) {
			err := run(t, func(context.Context, int) (int, bool, error) { return 0, false, child })
			if !errors.Is(err, child) {
				t.Fatalf("err = %v, want child failure", err)
			}
		})
		t.Run(name+"/panic", func(t *testing.T) {
			err := run(t, func(context.Context, int) (int, bool, error) { panic(child) })
			if p, ok := errors.AsType[*PanicError](err); !ok || p.Value != child {
				t.Fatalf("err = %v, want PanicError containing the child failure", err)
			}
		})
	}
}

func TestGroupSeqBufferedFailuresKeepInputOrderOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := errors.New("lower index")
		later := errors.New("higher index")
		low, high := make(chan struct{}), make(chan struct{})
		releaseSource := make(chan struct{})
		src := func(yield func(int) bool) {
			if yield(0) && yield(1) && yield(2) {
				<-releaseSource
			}
		}
		seq := GroupSeq[int, int, LeaveResultOpen[int]](ctx, 4, src, func(_ context.Context, i int) (int, bool, error) {
			switch i {
			case 0:
				<-low
				return 42, true, nil
			case 1:
				<-low
				return 0, false, first
			default:
				<-high
				return 0, false, later
			}
		})
		c := startStage(seq, nil)
		synctest.Wait()
		close(high)
		synctest.Wait()
		close(low)
		synctest.Wait()
		cancel()
		close(releaseSource)
		d := finished(t, c)
		if len(d.rs) != 0 || d.pan != nil || !errors.Is(d.err, first) {
			t.Fatalf("results = %v, panic = %v, err = %v, want no values, no panic and lower-index failure", d.rs, d.pan, d.err)
		}
	})
}

func TestGroupSeqConsumerStopDiscardsALaterFailure(t *testing.T) {
	for name, entry := range map[string]func(context.Context, int, iter.Seq[int], func(context.Context, int) (int, bool, error)) iter.Seq2[int, error]{
		"ordered":   GroupSeq[int, int, LeaveResultOpen[int]],
		"unordered": GroupSeqUnordered[int, int, LeaveResultOpen[int]],
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				later := errors.New("later failure")
				started := make(chan struct{})
				var failed atomic.Bool
				src := func(yield func(int) bool) {
					if yield(0) {
						yield(1)
					}
				}
				seq := entry(t.Context(), 2, src, func(ctx context.Context, i int) (int, bool, error) {
					if i == 0 {
						<-started
						return 42, true, nil
					}
					close(started)
					<-ctx.Done()
					failed.Store(true)
					return 0, false, later
				})
				d := finished(t, startStage(seq, func(int) bool { return false }))
				if !failed.Load() {
					t.Fatal("the range ended before the later worker failed")
				}
				if !slices.Equal(d.rs, []int{42}) || d.err != nil || d.pan != nil {
					t.Fatalf("results = %v, err = %v, panic = %v, want [42] and the later failure discarded", d.rs, d.err, d.pan)
				}
			})
		})
	}
}

func TestGroupSeqDeliversFinishedResultsWhenTheSourceYields(t *testing.T) {
	for name, entry := range map[string]func(context.Context, iter.Seq[int], func(context.Context, int) (int, bool, error)) iter.Seq2[int, error]{
		"seq": func(ctx context.Context, src iter.Seq[int], f func(context.Context, int) (int, bool, error)) iter.Seq2[int, error] {
			return GroupSeq[int, int, LeaveResultOpen[int]](ctx, 2, src, f)
		},
		"seq-unordered": func(ctx context.Context, src iter.Seq[int], f func(context.Context, int) (int, bool, error)) iter.Seq2[int, error] {
			return GroupSeqUnordered[int, int, LeaveResultOpen[int]](ctx, 2, src, f)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var delivered atomic.Int32
				var atSecondYield int32
				src := func(yield func(int) bool) {
					if !yield(0) {
						return
					}
					synctest.Wait()
					if !yield(1) {
						return
					}
					atSecondYield = delivered.Load()
				}
				seq := entry(t.Context(), src, func(_ context.Context, v int) (int, bool, error) { return v, true, nil })
				d := finished(t, startStage(seq, func(int) bool {
					delivered.Add(1)
					return true
				}))
				if d.err != nil || len(d.rs) != 2 {
					t.Fatalf("rs = %v, err = %v, want two results, nil", d.rs, d.err)
				}
				if atSecondYield != 1 {
					t.Fatalf("delivered %d results by the end of the second yield, want 1", atSecondYield)
				}
			})
		})
	}
}

type delayedAfterFunc struct {
	id int
	f  func()
}

type delayedParentContext struct {
	context.Context
	done      chan struct{}
	err       error
	afters    []delayedAfterFunc
	nextAfter int
}

func (p *delayedParentContext) Done() <-chan struct{} {
	return p.done
}

func (p *delayedParentContext) Err() error {
	select {
	case <-p.done:
		if p.err != nil {
			return p.err
		}
		return context.Canceled
	default:
		return nil
	}
}

func (p *delayedParentContext) AfterFunc(f func()) (stop func() bool) {
	id := p.nextAfter
	p.nextAfter++
	p.afters = append(p.afters, delayedAfterFunc{id: id, f: f})
	return func() bool {
		for i, a := range p.afters {
			if a.id == id {
				p.afters = slices.Delete(p.afters, i, i+1)
				return true
			}
		}
		return false
	}
}

func (p *delayedParentContext) closeDone() {
	close(p.done)
}

func (p *delayedParentContext) propagate() {
	afters := p.afters
	p.afters = nil
	for _, a := range afters {
		a.f()
	}
}

func TestGroupSeqEarlierFailureSurvivesParentCancelBeforeGroupCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent := &delayedParentContext{Context: context.Background(), done: make(chan struct{})}
		readErr := errors.New("read failure")
		releaseSource := make(chan struct{})
		src := func(yield func(int) bool) {
			if yield(0) && yield(1) {
				<-releaseSource
			}
		}
		seq := GroupSeq[int, int, LeaveResultOpen[int]](parent, 2, src, func(_ context.Context, i int) (int, bool, error) {
			if i == 0 {
				<-parent.Done()
				return 0, false, parent.Err()
			}
			return 0, false, readErr
		})
		c := startStage(seq, nil)
		synctest.Wait()
		parent.closeDone()
		synctest.Wait()
		parent.propagate()
		close(releaseSource)
		d := finished(t, c)
		if len(d.rs) != 0 || d.pan != nil || !errors.Is(d.err, readErr) {
			t.Fatalf("results = %v, panic = %v, err = %v, want no values, no panic and read failure", d.rs, d.pan, d.err)
		}
	})
}

func TestGroupSeqUnorderedDeadlineSurvivesTeardownBeforePropagation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent := &delayedParentContext{Context: context.Background(), done: make(chan struct{}), err: context.DeadlineExceeded}
		releaseSource := make(chan struct{})
		src := func(yield func(int) bool) {
			if yield(0) {
				<-releaseSource
			}
		}
		seq := GroupSeqUnordered[int, int, LeaveResultOpen[int]](parent, 2, src, func(ctx context.Context, _ int) (int, bool, error) {
			<-ctx.Done()
			return 0, false, ctx.Err()
		})
		c := startStage(seq, nil)
		synctest.Wait()
		parent.closeDone()
		close(releaseSource)
		synctest.Wait()
		parent.propagate()
		d := finished(t, c)
		if len(d.rs) != 0 || d.pan != nil || !errors.Is(d.err, context.DeadlineExceeded) {
			t.Fatalf("results = %v, panic = %v, err = %v, want no values, no panic and context.DeadlineExceeded", d.rs, d.pan, d.err)
		}
	})
}
