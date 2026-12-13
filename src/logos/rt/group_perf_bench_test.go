// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"context"
	"fmt"
	"testing"
)

func BenchmarkNewGroupWait(b *testing.B) {
	for _, parent := range []context.Context{context.Background(), context.TODO()} {
		for _, children := range []int{0, 1} {
			b.Run(fmt.Sprintf("%v/children=%d", parent, children), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					g, ctx := NewGroup(parent, 0)
					for range children {
						g.Go(func(ctx context.Context) error { return ctx.Err() })
					}
					if err := g.Wait(); err != nil {
						b.Fatal(err)
					}
					if ctx.Err() != context.Canceled {
						b.Fatal("group context not canceled at join")
					}
				}
			})
		}
	}
}

func BenchmarkGroupSeqFlush(b *testing.B) {
	work := cpuWork(b)
	f := func(_ context.Context, i int) (int, bool, error) { return work(i), true, nil }
	want := 0
	for i := range benchElements {
		want += work(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		got := 0
		for v, err := range GroupSeq[int, int, LeaveResultOpen[int]](context.Background(), 1, intSeq(benchElements), f) {
			if err != nil {
				b.Fatal(err)
			}
			got += v
		}
		if got != want {
			b.Fatalf("sum = %d, want %d", got, want)
		}
	}
}
