// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix

package work

import (
	"context"
	"internal/testenv"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildContextCancelsCompilerProbes(t *testing.T) {
	testenv.MustHaveExec(t)
	for _, tc := range []struct {
		name   string
		answer string
		probe  func(b *Builder, cc string)
	}{
		{
			name:  "tool ID",
			probe: func(b *Builder, cc string) { b.gccToolID(cc, "c") },
		},
		{
			name:   "supported flag",
			answer: `case " $* " in *" -### "*) echo 'probe version 1.0' >&2; exit 0 ;; esac`,
			probe:  func(b *Builder, cc string) { b.gccSupportsFlag([]string{cc}, "-fprobe") },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc := filepath.Join(t.TempDir(), "cc")
			script := "#!/bin/sh\n" + tc.answer + "\n: >\"$0.started\"\nsleep 60\n:\n"
			if err := os.WriteFile(cc, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			b := NewBuilder(t.TempDir(), nil)
			defer b.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b.backgroundSh.buildCtx = ctx

			done := make(chan struct{})
			go func() {
				defer close(done)
				tc.probe(b, cc)
			}()
			deadline := time.Now().Add(30 * time.Second)
			for {
				if _, err := os.Stat(cc + ".started"); err == nil {
					break
				}
				select {
				case <-done:
					t.Fatal("probe returned before it blocked")
				case <-time.After(10 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					t.Fatal("probe never started")
				}
			}
			cancel()
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("probe outlived the canceled build context")
			}
		})
	}
}
