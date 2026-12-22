// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package testdeps

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestTestLogDedup(t *testing.T) {
	var b strings.Builder
	var l testLog
	l.Stat("a")
	l.w = bufio.NewWriter(&b)
	for range 3 {
		for range 2 {
			l.Stat("a")
			l.Open("a")
			l.Getenv("HOME")
			l.Stat("b")
		}
		l.Open("")
		l.Chdir("/x")
	}
	if err := l.w.Flush(); err != nil {
		t.Fatal(err)
	}
	const inputs = "stat a\nopen a\ngetenv HOME\nstat b\n"
	want := strings.Repeat(inputs+"chdir /x\n", 3)
	if got := b.String(); got != want {
		t.Errorf("log:\n%s\nwant:\n%s", got, want)
	}
}

func TestTestLogNewline(t *testing.T) {
	for _, op := range []string{"open", "stat", "chdir", "getenv"} {
		var b strings.Builder
		l := &testLog{w: bufio.NewWriter(&b)}
		l.add(op, "input\nstat forged")
		if err := l.w.Flush(); err != nil {
			t.Fatal(err)
		}
		got := b.String()
		if got == "" {
			t.Errorf("%s: empty output (silently lost dependency)", op)
		}
		if strings.Contains(got, "\nstat forged\n") {
			t.Errorf("%s: output contains forged event %q", op, got)
		}
	}
}

func TestTestLogBounded(t *testing.T) {
	var b strings.Builder
	l := &testLog{w: bufio.NewWriter(&b)}
	for i := range 2 * maxTestLogEntries {
		name := strconv.Itoa(i)
		l.Stat(name)
		l.Stat(name)
		if n := len(l.seen); n > maxTestLogEntries {
			t.Fatalf("seen grew to %d entries after %d names", n, i+1)
		}
	}
	l.Stat("0")
	l.Stat("0")
	if err := l.w.Flush(); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for i := range 2 * maxTestLogEntries {
		line, rest, ok := strings.Cut(got, "\n")
		if !ok || line != "stat "+strconv.Itoa(i) {
			t.Fatalf("record %d = %q, want stat %d", i, line, i)
		}
		got = rest
	}
	if got != "stat 0\n" {
		t.Errorf("after eviction got %q, want one stat 0", got)
	}
}

func TestTestLogSessionReset(t *testing.T) {
	log.mu.Lock()
	savedW, savedSeen := log.w, log.seen
	var want string
	if !log.set {
		want = "# test log\n"
	}
	log.w, log.seen = nil, nil
	log.mu.Unlock()
	defer func() {
		log.mu.Lock()
		log.w, log.seen = savedW, savedSeen
		log.mu.Unlock()
	}()

	deps := TestDeps{}
	var b strings.Builder
	for i := range 2 {
		deps.StartTestLog(&b)
		os.Getenv("DEDUP_SESSION_KEY")
		os.Getenv("DEDUP_SESSION_KEY")
		if err := deps.StopTestLog(); err != nil {
			t.Fatal(err)
		}
		want += "getenv DEDUP_SESSION_KEY\n"
		if got := b.String(); got != want {
			t.Errorf("session %d: got %q, want %q", i, got, want)
		}
	}
}

func TestTestLogConcurrent(t *testing.T) {
	var b strings.Builder
	l := &testLog{w: bufio.NewWriter(&b)}
	const n = 64
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			uniq := "uniq" + strconv.Itoa(i)
			for range 20 {
				l.Stat("same")
				l.Open("same")
				l.Getenv("SAME")
				l.Stat(uniq)
			}
		})
	}
	wg.Wait()
	if err := l.w.Flush(); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{"stat same\n", "open same\n", "getenv SAME\n"} {
		if c := strings.Count(got, want); c != 1 {
			t.Errorf("log has %d %q lines, want 1", c, want)
		}
	}
	for i := range n {
		want := "stat uniq" + strconv.Itoa(i) + "\n"
		if c := strings.Count(got, want); c != 1 {
			t.Errorf("log has %d %q lines, want 1", c, want)
		}
	}
	if lines := strings.Count(got, "\n"); lines != 3+n {
		t.Errorf("log has %d lines, want %d", lines, 3+n)
	}
}

type testLogSize int64

func (s *testLogSize) Write(p []byte) (int, error) {
	*s += testLogSize(len(p))
	return len(p), nil
}

func BenchmarkTestLog(b *testing.B) {
	for _, workload := range []string{"Repeated", "Distinct"} {
		b.Run(workload, func(b *testing.B) {
			var size testLogSize
			b.ReportAllocs()
			for b.Loop() {
				l := &testLog{w: bufio.NewWriter(&size)}
				for i := range 100000 {
					name := "input"
					if workload == "Distinct" {
						name = strconv.Itoa(i)
					}
					l.Stat(name)
				}
				if err := l.w.Flush(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(size)/float64(b.N), "log-B/op")
		})
	}
}
