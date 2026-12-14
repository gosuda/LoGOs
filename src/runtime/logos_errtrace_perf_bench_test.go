// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime_test

import "testing"

func BenchmarkErrTraceGoroutineExit(b *testing.B) {
	done := make(chan struct{})
	exit := func() { done <- struct{}{} }
	b.ReportAllocs()
	for b.Loop() {
		go exit()
		<-done
	}
}
