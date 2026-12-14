// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"bytes"
	"context"
	"fmt"
	"go/build"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// helperEnv selects a child mode. A child never runs tests, so each test
// starts a fixed number of processes whatever the package does.
const helperEnv = "LOGOS_LINUX_WAIT_CHILD"

func TestMain(m *testing.M) {
	mode := os.Getenv(helperEnv)
	switch mode {
	case "":
		os.Exit(m.Run())
	case "scheduler":
		if err := blockInWait(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "pipe":
		var b [1]byte
		if _, err := os.Stdin.Read(b[:]); err != io.EOF {
			os.Exit(1)
		}
		fmt.Println("finished")
	case "exec":
		execDescriptors()
	default:
		if name, ok := strings.CutPrefix(mode, traceMode); ok {
			runTraceCase(name)
			return
		}
		if spec, ok := strings.CutPrefix(mode, checkMode); ok {
			checkDescriptors(spec)
			return
		}
		code, err := strconv.ParseUint(mode, 10, 8)
		if err != nil {
			os.Exit(1)
		}
		os.Exit(int(code))
	}
}

func childCommand(ctx context.Context, mode string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = []string{helperEnv + "=" + mode}
	return cmd
}

// A child is a helper process that the "pipe" mode holds until stdin closes.
// The test calls Cmd.Wait at most once: a second call never returns.
type child struct {
	*exec.Cmd
	stdin  io.WriteCloser
	output bytes.Buffer
	waited bool
}

func startChild(t *testing.T, mode string) *child {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	c := &child{Cmd: childCommand(ctx, mode)}
	c.Stdout = &c.output
	c.Stderr = &c.output
	var err error
	if c.stdin, err = c.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !c.waited {
			cancel()
			c.Wait()
		}
	})
	return c
}

func (c *child) finish() error {
	c.waited = true
	return c.Wait()
}

func (c *child) status(t *testing.T) syscall.WaitStatus {
	t.Helper()
	err := c.finish()
	if c.ProcessState == nil {
		t.Fatalf("Cmd.Wait: %v", err)
	}
	return c.ProcessState.Sys().(syscall.WaitStatus)
}

type observation struct {
	pid       int
	exited    bool
	code      int
	signal    syscall.Signal
	core      bool
	stop      syscall.Signal
	continued bool
}

func checkEvent(t *testing.T, e Event, want observation) {
	t.Helper()
	code, exited := e.Exited()
	sig, core, signaled := e.Signaled()
	stop, stopped := e.Stopped()
	got := observation{e.Pid(), exited, code, sig, core, stop, e.Continued()}
	if got != want || signaled != (want.signal != 0) || stopped != (want.stop != 0) || e.None() != (want.pid == 0) {
		t.Fatalf("event %+v (none %t, signaled %t, stopped %t), want %+v", got, e.None(), signaled, stopped, want)
	}
	if want.pid == 0 && e != (Event{}) {
		t.Fatalf("no event retained data: %+v", e)
	}
}

func waitFor(t *testing.T, pid int, opts WaitOptions, want observation) {
	t.Helper()
	e, err := Waitid(pid, opts)
	if err != nil {
		t.Fatalf("Waitid(%d, %#x): %v", pid, opts, err)
	}
	checkEvent(t, e, want)
}

const allEvents = WaitExited | WaitStopped | WaitContinued

// TestLive also follows the os/exec pattern of the package documentation:
// poll without consuming, then let Cmd.Wait reap the child and finish I/O.
func TestLive(t *testing.T) {
	c := startChild(t, "pipe")
	pid := c.Process.Pid
	for _, opts := range []WaitOptions{WaitExited, allEvents | WaitNoWait} {
		waitFor(t, pid, opts|WaitNoHang, observation{})
	}
	if err := c.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		e, err := Waitid(pid, WaitExited|WaitNoHang|WaitNoWait)
		if err != nil {
			t.Fatal(err)
		}
		if !e.None() {
			checkEvent(t, e, observation{pid: pid, exited: true})
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not exit")
		}
		time.Sleep(time.Millisecond)
	}
	if err := c.finish(); err != nil || c.output.String() != "finished\n" {
		t.Fatalf("Cmd.Wait: %v, output %q", err, c.output.String())
	}
}

func TestExit(t *testing.T) {
	for _, code := range []int{0, 7, 255} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			c := startChild(t, strconv.Itoa(code))
			pid := c.Process.Pid
			waitFor(t, pid, allEvents|WaitNoWait, observation{pid: pid, exited: true, code: code})
			if got := c.status(t).ExitStatus(); got != code {
				t.Fatalf("Cmd.Wait exit code %d, want %d", got, code)
			}
		})
	}
}

func TestObserveAndConsume(t *testing.T) {
	p, err := os.StartProcess(os.Args[0], []string{os.Args[0], "-test.run=^$"}, &os.ProcAttr{
		Env: []string{helperEnv + "=23"},
	})
	if err != nil {
		t.Fatal(err)
	}
	watchdog := time.AfterFunc(20*time.Second, func() { p.Kill() })
	pid := p.Pid
	reaped := false
	defer func() {
		watchdog.Stop()
		if !reaped {
			p.Kill()
			p.Wait()
		}
	}()
	want := observation{pid: pid, exited: true, code: 23}
	waitFor(t, pid, WaitExited|WaitNoWait, want)
	waitFor(t, pid, WaitExited|WaitNoWait, want)
	if e, err := Waitid(pid, WaitStopped|WaitContinued|WaitNoHang); err != syscall.ECHILD || e != (Event{}) {
		t.Fatalf("exited child without WaitExited: %+v, %v; want no event, ECHILD", e, err)
	}
	watchdog.Stop()
	e, err := Waitid(pid, WaitExited)
	if err != nil {
		t.Fatal(err)
	}
	reaped = true
	if err := p.Release(); err != nil {
		t.Fatal(err)
	}
	checkEvent(t, e, want)
	if e, err := Waitid(pid, WaitExited); err != syscall.ECHILD || e != (Event{}) {
		t.Fatalf("after reap: %+v, %v; want no event, ECHILD", e, err)
	}
}

func TestSignals(t *testing.T) {
	c := startChild(t, "pipe")
	p := c.Process
	if err := p.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	waitFor(t, p.Pid, WaitStopped|WaitNoWait, observation{pid: p.Pid, stop: syscall.SIGSTOP})
	if err := p.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	waitFor(t, p.Pid, WaitContinued|WaitNoWait, observation{pid: p.Pid, continued: true})
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, p.Pid, WaitExited|WaitNoWait, observation{pid: p.Pid, signal: syscall.SIGKILL})
	if sig := c.status(t).Signal(); sig != syscall.SIGKILL {
		t.Fatalf("Cmd.Wait signal %v, want SIGKILL", sig)
	}
}

func TestWaitErrors(t *testing.T) {
	c := startChild(t, "pipe")
	pid := c.Process.Pid
	for _, tc := range []struct {
		pid   int
		opts  WaitOptions
		errno syscall.Errno
	}{
		{os.Getpid(), WaitExited, syscall.ECHILD},
		{pid, WaitNoHang, syscall.EINVAL},
		{pid, WaitNoHang | WaitExited | 1<<20, syscall.EINVAL},
		{0, WaitExited, syscall.EINVAL},
		{-1 << 31, WaitExited, syscall.EINVAL},
		{1<<31 - 1, WaitExited, syscall.ECHILD},
	} {
		e, err := Waitid(tc.pid, tc.opts)
		if e != (Event{}) || err != tc.errno {
			t.Errorf("Waitid(%d, %#x) = %+v, %v; want no event, %v", tc.pid, tc.opts, e, err, tc.errno)
		}
	}
	for _, bad := range []int{1 << 31, -1<<31 - 1, 1<<32 + pid} {
		e, err := Waitid(bad, WaitExited|WaitNoHang)
		arg, ok := err.(*ArgError)
		if !ok || *arg != (ArgError{Op: "Waitid", Arg: "pid"}) || e != (Event{}) {
			t.Errorf("Waitid(%d) = %+v, %v; want no event, pid argument error", bad, e, err)
		}
	}
}

func TestDecode(t *testing.T) {
	const exitTrap = syscall.PTRACE_EVENT_EXIT<<8 | syscall.SIGTRAP
	for _, tc := range []struct {
		code, status int32
		want         observation
	}{
		{1, 23, observation{pid: 42, exited: true, code: 23}},
		{2, 9, observation{pid: 42, signal: syscall.SIGKILL}},
		{3, 6, observation{pid: 42, signal: syscall.SIGABRT, core: true}},
		{4, int32(exitTrap), observation{pid: 42, stop: exitTrap}},
		{5, 19, observation{pid: 42, stop: syscall.SIGSTOP}},
		{6, 18, observation{pid: 42, continued: true}},
	} {
		info := siginfo{pid: 42, code: tc.code, status: tc.status}
		checkEvent(t, info.event(42), tc.want)
	}
	info := siginfo{code: 1, status: 23}
	checkEvent(t, info.event(42), observation{})
}

func TestInvalidEvent(t *testing.T) {
	for _, tc := range []struct {
		name string
		info siginfo
		want string
	}{
		{"unknown", siginfo{pid: 42, code: 99}, "linux: waitid returned unknown si_code 0x00000063"},
		{"negative", siginfo{pid: 42, code: -1}, "linux: waitid returned unknown si_code 0xffffffff"},
		{"zero", siginfo{pid: 42, code: 0}, "linux: waitid returned unknown si_code 0x00000000"},
		{"seven", siginfo{pid: 42, code: 7}, "linux: waitid returned unknown si_code 0x00000007"},
		{"mismatch", siginfo{pid: 43, code: 1}, "linux: waitid returned a different pid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if got := recover(); got != tc.want {
					t.Fatalf("panic %v, want %q", got, tc.want)
				}
			}()
			tc.info.event(42)
		})
	}
}

// TestBuildConstraint checks that every Go file of the package, its test
// data included, and every run case build on linux/amd64 and linux/arm64
// and on no other target, and a file named for one of the two only there.
func TestBuildConstraint(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "test", "logos", "run", "linux_*.lgo"))
	if err != nil || len(files) == 0 {
		t.Fatalf("run cases %v, %v", files, err)
	}
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		goos, goarch string
		want         bool
	}{
		{"linux", "amd64", true},
		{"linux", "arm64", true},
		{"android", "arm64", false},
		{"android", "amd64", false},
		{"linux", "arm", false},
		{"linux", "386", false},
		{"linux", "riscv64", false},
		{"linux", "loong64", false},
		{"linux", "ppc64le", false},
		{"linux", "s390x", false},
		{"darwin", "arm64", false},
		{"freebsd", "amd64", false},
	} {
		ctxt := build.Context{GOOS: target.goos, GOARCH: target.goarch, ToolTags: []string{"logos"}}
		for _, file := range files {
			stem := strings.TrimSuffix(filepath.Base(file), ".go")
			own := !strings.HasSuffix(stem, "_amd64") && !strings.HasSuffix(stem, "_arm64") || strings.HasSuffix(stem, "_"+target.goarch)
			want := target.want && own
			match, err := ctxt.MatchFile(filepath.Dir(file), filepath.Base(file))
			if err != nil || match != want {
				t.Errorf("%s/%s %s: match %t, %v; want %t", target.goos, target.goarch, file, match, err, want)
			}
		}
	}
}

// TestBlockedWait runs a child whose only processor's thread blocks in
// Waitid; the waited grandchild exits only after another goroutine runs.
// The test's deadline kills a child that makes no progress.
func TestBlockedWait(t *testing.T) {
	c := startChild(t, "scheduler")
	if err := c.finish(); err != nil {
		t.Fatalf("blocked wait: %v\n%s", err, c.output.String())
	}
}

func blockInWait() error {
	runtime.GOMAXPROCS(1)
	cmd := childCommand(context.Background(), "pipe")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	runtime.LockOSThread()
	go releaseAfterProgress(fmt.Sprintf("/proc/self/task/%d/syscall", syscall.Gettid()), in)
	e, err := Waitid(cmd.Process.Pid, WaitExited|WaitNoWait)
	if err != nil || e.None() {
		return fmt.Errorf("Waitid: %+v, %v", e, err)
	}
	return cmd.Wait()
}

// releaseAfterProgress waits until the thread at path is in waitid, makes
// 1000 goroutine handoffs, and then lets the grandchild exit.
func releaseAfterProgress(path string, in io.Closer) {
	prefix := strconv.Itoa(syscall.SYS_WAITID) + " "
	for {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if strings.HasPrefix(string(data), prefix) {
			break
		}
		runtime.Gosched()
	}
	handoff := make(chan struct{})
	go func() {
		for range 1000 {
			handoff <- struct{}{}
		}
	}()
	for range 1000 {
		<-handoff
	}
	in.Close()
}
