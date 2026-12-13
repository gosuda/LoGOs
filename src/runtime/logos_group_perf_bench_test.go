// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && !logosejected

package runtime_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"logos/rt"
	"runtime"
)

func BenchmarkLogosGroupCancelJoin(b *testing.B) {
	for _, readers := range []int{0, 1024} {
		b.Run(fmt.Sprintf("readers=%d", readers), func(b *testing.B) {
			if readers != 0 {
				parkGroupReaders(b, readers)
			}
			parent := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				g, _ := rt.NewGroup(parent, 0)
				g.Go(func(context.Context) error { return errLogosSibling })
				if err := g.Wait(); err != errLogosSibling {
					b.Fatalf("Wait = %v, want %v", err, errLogosSibling)
				}
			}
		})
	}
}

func parkGroupReaders(b *testing.B, readers int) {
	b.Helper()
	g, _ := rt.NewGroup(context.Background(), 0)
	writers := make([]*os.File, 0, readers)
	var registered atomic.Int32
	ready := make(chan struct{})
	runtime.SetLogosWaitAfterRegisterHookForTest(func() {
		if registered.Add(1) == int32(readers) {
			close(ready)
		}
	})
	b.Cleanup(func() {
		for _, w := range writers {
			w.Close()
		}
		if err := g.Wait(); err != nil {
			b.Error(err)
		}
		runtime.SetLogosWaitAfterRegisterHookForTest(nil)
	})
	for range readers {
		r, w, err := os.Pipe()
		if err != nil {
			b.Fatal(err)
		}
		writers = append(writers, w)
		g.Go(func(context.Context) error {
			defer r.Close()
			var data [1]byte
			if n, err := r.Read(data[:]); n != 0 || err != io.EOF {
				return fmt.Errorf("unrelated reader got %d bytes, %v; want EOF", n, err)
			}
			return nil
		})
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		b.Fatalf("registered %d of %d readers", registered.Load(), readers)
	}
}
