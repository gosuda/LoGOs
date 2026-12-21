// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build logostestprogress

package conc

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestTaggedWatchRunsPostScheduleChecksOnEveryCollection proves the
// tagged constructor drops the minute spacing while the progress file
// is named, so a fixture delayed past the six timed checks still gets
// a post-schedule check on the next collection instead of waiting a
// minute. Without a named file the minute spacing stays.
func TestTaggedWatchRunsPostScheduleChecksOnEveryCollection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress")
	t.Setenv(TestProgressEnv, path)
	t.Setenv(TestRunEnv, "run")
	w := newLeakWatch()
	if w.spacing != 0 {
		t.Fatalf("spacing = %v, want 0", w.spacing)
	}
	if want := (progressFile{path: path, run: "run"}); w.progress != want {
		t.Fatalf("progress = %+v, want %+v", w.progress, want)
	}
	t.Setenv(TestProgressEnv, "")
	if w := newLeakWatch(); w.spacing != leakCheckSpacing || w.progress.path != "" {
		t.Fatalf("without the variable: spacing = %v progress path = %q, want %v and empty", w.spacing, w.progress.path, leakCheckSpacing)
	}
}

// TestTaggedWatchRefusesARunTokenThatIsNotOneWord proves that a named
// progress file with a token that would not stay one field of the line
// stops the watch of init with a message that names the variable.
func TestTaggedWatchRefusesARunTokenThatIsNotOneWord(t *testing.T) {
	t.Setenv(TestProgressEnv, filepath.Join(t.TempDir(), "progress"))
	for _, run := range []string{"", "two words", "run\n", "\trun"} {
		t.Setenv(TestRunEnv, run)
		func() {
			defer func() {
				want := "logos conc progress: " + TestProgressEnv + " is set, so " + TestRunEnv + " must be one word"
				if msg := fmt.Sprint(recover()); !strings.HasPrefix(msg, want) {
					t.Errorf("run %q: panic = %s, want %s", run, msg, want)
				}
			}()
			newLeakWatch()
		}()
	}
}

// testClock stands still except when the watch sleeps on it or the
// test moves it. It counts the reads of its time, so a test can wait
// until the watch has read a time that the test set.
type testClock struct {
	mu    sync.Mutex
	now   time.Time
	reads int
	slept func(until time.Time)
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	return c.now
}

func (c *testClock) readCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads
}

func (c *testClock) SleepUntil(t time.Time) {
	c.slept(t)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// TestWatchChecksOnTheDocumentedSchedule drives the watch with a clock
// of its own and takes its progress file as the record of the checks.
// The schedule is the one that the doc of the watch states: one check
// after each sleep until 0.1, 0.3, 0.7, 1.5, 3.1 and 6.3 s after the
// start. After them a collection that ends less than leakCheckSpacing
// after the last check re-arms the watch with no check, the first
// collection at leakCheckSpacing or more gives exactly one check, and
// that check arms the next one leakCheckSpacing after itself.
func TestWatchChecksOnTheDocumentedSchedule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress")
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	var slept []time.Duration
	// done holds the count of finished checks before each sleep after
	// the first, and then after the last timed check.
	var done []uint64
	clock := &testClock{now: start}
	clock.slept = func(until time.Time) {
		slept = append(slept, until.Sub(start))
		_, n, exists := checkCounts(t, path)
		if exists != (len(slept) > 1) {
			t.Fatalf("before sleep %d: progress file exists = %v", len(slept), exists)
		}
		if exists {
			done = append(done, n)
		}
	}
	w := leakWatch{
		written:  func(string) bool { return false },
		spacing:  leakCheckSpacing,
		progress: progressFile{path: path, run: "schedule"},
		clock:    clock,
	}
	w.run()
	_, last, _ := checkCounts(t, path)
	done = append(done, last)

	want := []time.Duration{
		100 * time.Millisecond,
		300 * time.Millisecond,
		700 * time.Millisecond,
		1500 * time.Millisecond,
		3100 * time.Millisecond,
		6300 * time.Millisecond,
	}
	if !slices.Equal(slept, want) {
		t.Fatalf("the watch slept until %v after the start, want %v", slept, want)
	}
	for i := 1; i < len(done); i++ {
		if done[i] != done[i-1]+1 {
			t.Fatalf("checks done before the sleeps after the first and at the end: %v, want one more after each sleep", done)
		}
	}

	// Only the cleanups of the watch read the clock now, and each one
	// reads it before it decides. Two reads after a move therefore
	// prove that a cleanup saw the moved clock and that the watch then
	// went on: the second read comes from a cleanup that the first
	// re-armed, or after the check that the first started.
	awaitReads := func() {
		t.Helper()
		from := clock.readCount()
		awaitCollections(t, "two reads of the clock", func() bool { return clock.readCount() >= from+2 })
	}
	expectChecks := func(want uint64) {
		t.Helper()
		if started, done, _ := checkCounts(t, path); started != want || done != want {
			t.Fatalf("%d checks started and %d done, want %d of each", started, done, want)
		}
	}
	awaitChecks := func(want uint64) {
		t.Helper()
		awaitCollections(t, "check", func() bool {
			_, done, _ := checkCounts(t, path)
			return done >= want
		})
		expectChecks(want)
	}

	clock.advance(leakCheckSpacing - time.Nanosecond)
	awaitReads()
	expectChecks(last)
	clock.advance(time.Nanosecond)
	awaitChecks(last + 1)
	awaitReads()
	expectChecks(last + 1)
	clock.advance(leakCheckSpacing)
	awaitChecks(last + 2)
}

// awaitCollections runs collections until cond holds. Its deadline of
// real time only fails the test; it never decides a pass.
func awaitCollections(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s after 30s of collections", what)
		}
		runtime.GC()
	}
}

// TestRunningCheckReadsAsStartedNotDone reads the progress file in the
// middle of a check, from the callback that the check calls for each
// frame of a leaked stack. The line that a check publishes when it
// starts must count it as started and not as done: a barrier that took
// a running check for a finished one could accept a check whose findings
// are not written yet.
func TestRunningCheckReadsAsStartedNotDone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress")
	unreachable := make(chan int)
	go func() {
		<-unreachable
	}()
	var lines []string
	w := leakWatch{
		written: func(string) bool {
			if data, err := os.ReadFile(path); err == nil {
				lines = append(lines, string(data))
			}
			return false
		},
		progress: progressFile{path: path, run: "running"},
		clock:    systemClock{},
	}
	for deadline := time.Now().Add(30 * time.Second); len(lines) == 0; runtime.Gosched() {
		if time.Now().After(deadline) {
			t.Fatal("no check saw a leaked stack in 30s")
		}
		w.report()
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) != 4 {
			t.Fatalf("progress %q during a check, want 4 fields", line)
		}
		started, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		done, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if done >= started {
			t.Fatalf("progress %q during a check counts it as done", line)
		}
	}
}

// checkCounts reads the counts of started and finished checks from the
// progress file and reports whether the file exists.
func checkCounts(t *testing.T, path string) (started, done uint64, exists bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 4 {
		t.Fatalf("progress %q, want 4 fields", data)
	}
	started, err = strconv.ParseUint(fields[2], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	done, err = strconv.ParseUint(fields[3], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return started, done, true
}
