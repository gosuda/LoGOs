// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package os_test

import (
	"errors"
	"internal/syscall/unix"
	"internal/testenv"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func requirePidfd(t *testing.T) {
	t.Helper()
	var err error
	for range 3 {
		err = os.CheckPidfdOnce()
		if err == nil {
			return
		}
		if os.IsPidfdUnsupported(err) {
			t.Skipf("skipping: pidfd not available: %v", err)
		}
	}
	t.Fatalf("pidfd probe failed transiently after retries: %v", err)
}

func TestFindProcessViaPidfd(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	t.Parallel()

	requirePidfd(t)

	p, err := os.StartProcess(testenv.GoToolPath(t), []string{"go"}, &os.ProcAttr{})
	if err != nil {
		t.Fatalf("starting test process: %v", err)
	}
	p.Wait()

	// Use pid of a non-existing process.
	proc, err := os.FindProcess(p.Pid)
	// FindProcess should never return errors on Unix.
	if err != nil {
		t.Fatalf("FindProcess: got error %v, want <nil>", err)
	}
	// FindProcess should never return nil Process.
	if proc == nil {
		t.Fatal("FindProcess: got nil, want non-nil")
	}
	if proc.Status() != os.StatusDone {
		t.Fatalf("got process status: %v, want %d", proc.Status(), os.StatusDone)
	}

	// Check that all Process' public methods work as expected with
	// "done" Process.
	if err := proc.Kill(); err != os.ErrProcessDone {
		t.Errorf("Kill: got %v, want %v", err, os.ErrProcessDone)
	}
	if err := proc.Signal(os.Kill); err != os.ErrProcessDone {
		t.Errorf("Signal: got %v, want %v", err, os.ErrProcessDone)
	}
	if _, err := proc.Wait(); !errors.Is(err, syscall.ECHILD) {
		t.Errorf("Wait: got %v, want %v", err, os.ErrProcessDone)
	}
	// Release never returns errors on Unix.
	if err := proc.Release(); err != nil {
		t.Fatalf("Release: got %v, want <nil>", err)
	}
}

func TestStartProcessWithPidfd(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	t.Parallel()

	requirePidfd(t)

	var pidfd int
	p, err := os.StartProcess(testenv.GoToolPath(t), []string{"go"}, &os.ProcAttr{
		Sys: &syscall.SysProcAttr{
			PidFD: &pidfd,
		},
	})
	if err != nil {
		t.Fatalf("starting test process: %v", err)
	}
	defer syscall.Close(pidfd)

	if _, err := p.Wait(); err != nil {
		t.Fatalf("Wait: got %v, want <nil>", err)
	}

	// Check the pidfd is still valid
	err = unix.PidFDSendSignal(uintptr(pidfd), syscall.Signal(0))
	if !errors.Is(err, syscall.ESRCH) {
		t.Errorf("SendSignal: got %v, want %v", err, syscall.ESRCH)
	}
}

// Issue #69284
func TestPidfdLeak(t *testing.T) {
	exe := testenv.Executable(t)

	// Find the next 10 descriptors.
	// We need to get more than one descriptor in practice;
	// the pidfd winds up not being the next descriptor.
	const count = 10
	want := make([]int, count)
	for i := range count {
		var err error
		want[i], err = syscall.Open(exe, syscall.O_RDONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Close the descriptors.
	for _, d := range want {
		syscall.Close(d)
	}

	// Start a process 10 times.
	for range 10 {
		// For testing purposes this has to be an absolute path.
		// Otherwise we will fail finding the executable
		// and won't start a process at all.
		cmd := exec.Command("/noSuchExecutable")
		cmd.Run()
	}

	// Open the next 10 descriptors again.
	got := make([]int, count)
	for i := range count {
		var err error
		got[i], err = syscall.Open(exe, syscall.O_RDONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Close the descriptors
	for _, d := range got {
		syscall.Close(d)
	}

	t.Logf("got %v", got)
	t.Logf("want %v", want)

	// Allow some slack for runtime epoll descriptors and the like.
	if got[count-1] > want[count-1]+5 {
		t.Errorf("got descriptor %d, want %d", got[count-1], want[count-1])
	}
}

func TestProcessWithHandleLinux(t *testing.T) {
	t.Parallel()

	const envVar = "OSTEST_PROCESS_WITH_HANDLE"
	if os.Getenv(envVar) != "" {
		time.Sleep(1 * time.Minute)
		return
	}

	probeErr := os.CheckPidfdOnce()
	pidfdSupported := probeErr == nil
	pidfdUnsupported := probeErr != nil && os.IsPidfdUnsupported(probeErr)

	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.run=^"+t.Name()+"$")
	cmd = testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, envVar+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()

	const sig = syscall.SIGINT
	called := false
	err := cmd.Process.WithHandle(func(pidfd uintptr) {
		called = true
		// Check the provided pidfd is valid, and terminate the child.
		err := unix.PidFDSendSignal(pidfd, sig)
		if err != nil {
			// Fatal here: the deferred Kill and Wait reap the child at once,
			// so a bogus handle fails fast instead of waiting out the
			// child's sleep in cmd.Wait.
			t.Fatalf("PidFDSendSignal: got error %v, want nil", err)
		}
	})
	switch {
	case pidfdUnsupported:
		if err != os.ErrNoHandle {
			t.Fatalf("WithHandle: got %v, want %v", err, os.ErrNoHandle)
		}
		if called {
			t.Fatal("WithHandle: called callback when pidfd is unsupported")
		}
	case pidfdSupported:
		if err == os.ErrNoHandle && !called {
			// The probe succeeded, but the real start fell back to a
			// numeric pid (for example, the real clone hit EMFILE).
			// There is no handle to signal with, so skip the signal
			// assertions below and return normally.
			return
		}
		if err != nil {
			t.Fatalf("WithHandle: got error %v, want nil", err)
		}
		if !called {
			t.Fatal("WithHandle: did not call callback when pidfd is supported")
		}
	default:
		// Initial probe failed transiently: cmd.Start may have recovered a handle
		// or fallen back to a PID process.
		if err != nil && err != os.ErrNoHandle {
			t.Fatalf("WithHandle after transient probe error %v: got %v, want nil or %v", probeErr, err, os.ErrNoHandle)
		}
		if (err == nil) != called {
			t.Fatalf("WithHandle: err=%v, but called=%v", err, called)
		}
	}
	// If pidfd is supported, wait on the child process to check it worked as intended.
	if called {
		err := cmd.Wait()
		if err == nil {
			t.Fatal("Wait: want error, got nil")
		}
		st := cmd.ProcessState.Sys().(syscall.WaitStatus)
		if !st.Signaled() {
			t.Fatal("ProcessState: want Signaled, got", err)
		}
		if gotSig := st.Signal(); sig != gotSig {
			t.Fatalf("ProcessState.Signal: want %v, got %v", sig, gotSig)
		}
		// Finally, check that WithHandle now returns ErrProcessDone.
		called = false
		err = cmd.Process.WithHandle(func(_ uintptr) {
			called = true
		})
		if err != os.ErrProcessDone {
			t.Fatalf("WithHandle: want os.ErrProcessDone, got %v", err)
		}
		if called {
			t.Fatal("called: want false, got true")
		}
	}
}

func TestPidfdTransientEMFILE(t *testing.T) {
	const envVar = "OSTEST_PIDFD_TRANSIENT_EMFILE"
	if os.Getenv(envVar) != "" {
		var orig syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
			t.Fatalf("Getrlimit: %v", err)
		}
		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: 0, Max: orig.Max}); err != nil {
			t.Fatalf("Setrlimit(0): %v", err)
		}
		defer func() {
			if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
				t.Errorf("restore RLIMIT_NOFILE: %v", err)
			}
		}()

		if err := os.CheckPidfdOnce(); !errors.Is(err, syscall.EMFILE) {
			t.Fatalf("CheckPidfdOnce during EMFILE: got %v, want EMFILE", err)
		}
		p1, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatalf("FindProcess during EMFILE: %v", err)
		}
		if err := p1.WithHandle(func(uintptr) {}); err != os.ErrNoHandle {
			t.Fatalf("WithHandle during EMFILE: got %v, want %v", err, os.ErrNoHandle)
		}
		_ = p1.Release()

		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
			t.Fatalf("restore RLIMIT_NOFILE: %v", err)
		}

		p2, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatalf("FindProcess after recovery: %v", err)
		}
		defer p2.Release()

		called := false
		if err := p2.WithHandle(func(pidfd uintptr) {
			called = true
			if sigErr := unix.PidFDSendSignal(pidfd, 0); sigErr != nil {
				t.Errorf("PidFDSendSignal(self, 0) via recovered handle: %v", sigErr)
			}
		}); err != nil {
			t.Fatalf("FindProcess WithHandle after EMFILE recovery: got %v, want nil", err)
		}
		if !called {
			t.Fatal("FindProcess WithHandle did not invoke callback")
		}

		exe := testenv.Executable(t)
		child, err := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{})
		if err != nil {
			t.Fatalf("StartProcess after EMFILE recovery: %v", err)
		}
		childCalled := false
		if err := child.WithHandle(func(pidfd uintptr) {
			childCalled = true
			if sigErr := unix.PidFDSendSignal(pidfd, 0); sigErr != nil && !errors.Is(sigErr, syscall.ESRCH) {
				t.Errorf("PidFDSendSignal(child, 0) via recovered handle: %v", sigErr)
			}
		}); err != nil {
			_, _ = child.Wait()
			t.Fatalf("StartProcess WithHandle after EMFILE recovery: got %v, want nil", err)
		}
		if !childCalled {
			t.Fatal("StartProcess WithHandle did not invoke callback")
		}
		if _, err := child.Wait(); err != nil {
			t.Fatalf("child Wait: %v", err)
		}
		return
	}

	t.Parallel()
	requirePidfd(t)

	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.v", "-test.run=^"+t.Name()+"$")
	cmd = testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, envVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("subprocess did not run %s:\n%s", t.Name(), out)
	}
}

func TestEnsureGetPidfdTransientTransition(t *testing.T) {
	const envVar = "OSTEST_ENSURE_GET_PIDFD_TRANSITION"
	if os.Getenv(envVar) != "" {
		var orig syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
			t.Fatalf("Getrlimit: %v", err)
		}
		callerFD, err := syscall.Open("/dev/null", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if err != nil {
			t.Fatalf("Open(/dev/null): %v", err)
		}
		defer syscall.Close(callerFD)
		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: 0, Max: orig.Max}); err != nil {
			t.Fatalf("Setrlimit(0): %v", err)
		}
		defer func() {
			if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
				t.Errorf("restore RLIMIT_NOFILE: %v", err)
			}
		}()

		sysNil, modeNil := os.EnsurePidfd(nil)
		sysEmpty, modeEmpty := os.EnsurePidfd(&syscall.SysProcAttr{})
		sysCaller, modeCaller := os.EnsurePidfd(&syscall.SysProcAttr{PidFD: &callerFD})

		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
			t.Fatalf("restore RLIMIT_NOFILE: %v", err)
		}

		if err := os.CheckPidfdOnce(); err != nil {
			t.Fatalf("CheckPidfdOnce after recovery: got %v, want nil", err)
		}

		if modeNil != os.PidfdNone {
			t.Fatalf("modeNil: got %v, want %v", modeNil, os.PidfdNone)
		}
		if modeEmpty != os.PidfdNone {
			t.Fatalf("modeEmpty: got %v, want %v", modeEmpty, os.PidfdNone)
		}
		if modeCaller != os.PidfdNone {
			t.Fatalf("modeCaller: got %v, want %v", modeCaller, os.PidfdNone)
		}
		if h, ok := os.GetPidfd(sysNil, modeNil); ok || h != 0 {
			t.Fatalf("GetPidfd(nil, modeNil) after recovery: got (%d, %v), want (0, false)", h, ok)
		}
		if h, ok := os.GetPidfd(sysEmpty, modeEmpty); ok || h != 0 {
			t.Fatalf("GetPidfd(empty, modeEmpty) after recovery: got (%d, %v), want (0, false)", h, ok)
		}
		if h, ok := os.GetPidfd(sysCaller, modeCaller); ok || h != 0 {
			t.Fatalf("GetPidfd(caller, modeCaller) after recovery: got (%d, %v), want (0, false)", h, ok)
		}

		sysCallerAfter, modeCallerAfter := os.EnsurePidfd(&syscall.SysProcAttr{PidFD: &callerFD})
		if modeCallerAfter != os.PidfdDup {
			t.Fatalf("modeCallerAfter: got %v, want %v", modeCallerAfter, os.PidfdDup)
		}
		h, ok := os.GetPidfd(sysCallerAfter, modeCallerAfter)
		if !ok || h == 0 {
			t.Fatalf("GetPidfd(callerAfter, modeCallerAfter) after recovery: got (%d, %v), want (nonzero, true)", h, ok)
		}
		if err := syscall.Close(int(h)); err != nil {
			t.Errorf("Close(dup pidfd): %v", err)
		}

		sysAfter, _ := os.EnsurePidfd(nil)
		if sysAfter == nil || sysAfter.PidFD == nil {
			t.Fatalf("EnsurePidfd(nil) after recovery did not allocate PidFD: %+v", sysAfter)
		}
		return
	}

	t.Parallel()
	requirePidfd(t)

	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.v", "-test.run=^"+t.Name()+"$")
	cmd = testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, envVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("subprocess did not run %s:\n%s", t.Name(), out)
	}
}

func TestPidfdCacheStateMachine(t *testing.T) {
	t.Parallel()

	transientErrors := []error{
		syscall.EMFILE,
		os.NewSyscallError("pidfd_open", syscall.EMFILE),
		syscall.ENFILE,
		os.NewSyscallError("pidfd_open", syscall.ENFILE),
		syscall.ENOMEM,
		os.NewSyscallError("pidfd_open", syscall.ENOMEM),
		syscall.EINTR,
		os.NewSyscallError("pidfd_send_signal", syscall.EINTR),
		syscall.EAGAIN,
		os.NewSyscallError("clone", syscall.EAGAIN),
		syscall.EWOULDBLOCK,
		syscall.ENOSPC,
		syscall.EUSERS,
		syscall.EBUSY,
		syscall.ETIMEDOUT,
		syscall.EIO,
		errors.New("transient probe failure"),
	}

	unsupportedErrors := []error{
		syscall.ENOSYS,
		os.NewSyscallError("pidfd_open", syscall.ENOSYS),
		syscall.EOPNOTSUPP,
		os.NewSyscallError("pidfd_open", syscall.EOPNOTSUPP),
		syscall.ENOTSUP,
		syscall.EINVAL,
		os.NewSyscallError("pidfd_wait", syscall.EINVAL),
		syscall.EPERM,
		os.NewSyscallError("pidfd_open", syscall.EPERM),
		syscall.EACCES,
		os.NewSyscallError("pidfd_send_signal", syscall.EACCES),
		syscall.EBADF,
		os.NewSyscallError("pidfd_wait", syscall.EBADF),
		syscall.ENODEV,
		os.NewSyscallError("pidfd_open", syscall.ENODEV),
		errors.ErrUnsupported,
		os.NewSyscallError("clone", errors.ErrUnsupported),
	}

	t.Run("transient_not_cached", func(t *testing.T) {
		for _, terr := range transientErrors {
			var cache os.PidfdCache
			calls := 0
			got1 := cache.Check(func() error { calls++; return terr })
			got2 := cache.Check(func() error { calls++; return terr })
			got3 := cache.Check(func() error { calls++; return nil })
			got4 := cache.Check(func() error { calls++; return syscall.ENOSYS })
			if got1 != terr || got2 != terr || got3 != nil || got4 != nil || calls != 3 {
				t.Errorf("transient %v: got (%v, %v, %v, %v) calls=%d, want (%v, %v, nil, nil) calls=3",
					terr, got1, got2, got3, got4, calls, terr, terr)
			}
		}
	})

	t.Run("unsupported_cached", func(t *testing.T) {
		for _, uerr := range unsupportedErrors {
			var cache os.PidfdCache
			calls := 0
			got1 := cache.Check(func() error { calls++; return uerr })
			got2 := cache.Check(func() error { calls++; return nil })
			if got1 != uerr || got2 != uerr || calls != 1 {
				t.Errorf("unsupported %v: got (%v, %v) calls=%d, want (%v, %v) calls=1",
					uerr, got1, got2, calls, uerr, uerr)
			}
		}
	})

	t.Run("concurrent_serialization_and_latch", func(t *testing.T) {
		terminals := []error{
			nil,
			os.NewSyscallError("pidfd_open", syscall.ENOSYS),
		}
		for _, terminal := range terminals {
			var cache os.PidfdCache
			var calls atomic.Int32
			var active atomic.Int32
			var maxActive atomic.Int32
			const transientCount = 8

			var wg sync.WaitGroup
			for range 16 {
				wg.Go(func() {
					for range 32 {
						err := cache.Check(func() error {
							nActive := active.Add(1)
							for {
								curMax := maxActive.Load()
								if nActive <= curMax || maxActive.CompareAndSwap(curMax, nActive) {
									break
								}
							}
							runtime.Gosched()
							n := calls.Add(1)
							active.Add(-1)
							if n <= transientCount {
								return transientErrors[int(n-1)%len(transientErrors)]
							}
							return terminal
						})
						if err == nil && terminal != nil {
							t.Errorf("observed nil error for unsupported terminal %v", terminal)
						}
					}
				})
			}
			wg.Wait()

			if got := maxActive.Load(); got != 1 {
				t.Fatalf("max concurrent probes = %d, want 1", got)
			}
			if got := calls.Load(); got != transientCount+1 {
				t.Fatalf("probe calls = %d, want %d", got, transientCount+1)
			}

			gotAfter := cache.Check(func() error {
				t.Fatal("probe called after terminal state")
				return nil
			})
			if gotAfter != terminal {
				t.Fatalf("post-latch Check = %v, want %v", gotAfter, terminal)
			}
		}
	})

	t.Run("terminal_hit_still_drains_pending_reap", func(t *testing.T) {
		terminals := []error{
			nil,
			os.NewSyscallError("pidfd_open", syscall.ENOSYS),
		}
		for _, terminal := range terminals {
			var cache os.PidfdCache
			calls := 0
			drains := 0
			var drainErr error
			var pending atomic.Bool
			probe := func() error {
				calls++
				return terminal
			}
			drain := func() error {
				drains++
				if drainErr != nil {
					return drainErr
				}
				pending.Store(false)
				return nil
			}
			cache.SetPendingReapCallbacks(pending.Load, drain)
			if got := cache.Check(probe); got != terminal || calls != 1 {
				t.Fatalf("terminal %v: initial Check = %v calls=%d, want %v calls=1", terminal, got, calls, terminal)
			}

			pending.Store(true)

			if got := cache.Check(probe); got != terminal || calls != 1 || drains != 1 {
				t.Fatalf("terminal %v: pending-reap Check = %v calls=%d drains=%d, want %v calls=1 drains=1", terminal, got, calls, drains, terminal)
			}
			if pending.Load() {
				t.Fatalf("terminal %v: pending reap was not cleared, calls=%d drains=%d", terminal, calls, drains)
			}
			if got := cache.Check(probe); got != terminal || calls != 1 || drains != 1 {
				t.Fatalf("terminal %v: drained Check = %v calls=%d drains=%d, want %v calls=1 drains=1", terminal, got, calls, drains, terminal)
			}
			// A drain error on a terminal hit must not dislodge the
			// cached result, and must be discarded.
			pending.Store(true)
			drainErr = syscall.EAGAIN
			if got := cache.Check(probe); got != terminal || calls != 1 || drains != 2 {
				t.Fatalf("terminal %v: drain-error Check = %v calls=%d drains=%d, want %v calls=1 drains=2", terminal, got, calls, drains, terminal)
			}
			if !pending.Load() {
				t.Fatalf("terminal %v: pending reap cleared despite drain error, calls=%d drains=%d", terminal, calls, drains)
			}
			if got := cache.Check(probe); got != terminal || calls != 1 || drains != 3 {
				t.Fatalf("terminal %v: drain-retry Check = %v calls=%d drains=%d, want %v calls=1 drains=3", terminal, got, calls, drains, terminal)
			}
			drainErr = nil
			if got := cache.Check(probe); got != terminal || calls != 1 || drains != 4 {
				t.Fatalf("terminal %v: drain-success Check = %v calls=%d drains=%d, want %v calls=1 drains=4", terminal, got, calls, drains, terminal)
			}
			if pending.Load() {
				t.Fatalf("terminal %v: pending reap still set after successful drain, calls=%d drains=%d", terminal, calls, drains)
			}
		}
	})

	t.Run("cold_pending_drains_before_emfile_probe", func(t *testing.T) {
		var cache os.PidfdCache
		var pending atomic.Bool
		pending.Store(true)
		calls := 0
		drains := 0
		var order []string
		var probeErr error = syscall.EMFILE
		drain := func() error {
			drains++
			order = append(order, "drain")
			pending.Store(false)
			return nil
		}
		cache.SetPendingReapCallbacks(pending.Load, drain)
		probe := func() error {
			calls++
			order = append(order, "probe")
			if pending.Load() {
				t.Errorf("probe called while pending reap still set")
			}
			return probeErr
		}
		if got := cache.Check(probe); got != syscall.EMFILE || calls != 1 || drains != 1 {
			t.Fatalf("cold pending Check = %v calls=%d drains=%d, want %v calls=1 drains=1", got, calls, drains, syscall.EMFILE)
		}
		if len(order) != 2 || order[0] != "drain" || order[1] != "probe" {
			t.Fatalf("order = %v, want [drain probe]", order)
		}
		probeErr = nil
		if got := cache.Check(probe); got != nil || calls != 2 || drains != 1 {
			t.Fatalf("retry Check = %v calls=%d drains=%d, want nil calls=2 drains=1", got, calls, drains)
		}
		if got := cache.Check(probe); got != nil || calls != 2 || drains != 1 {
			t.Fatalf("terminal Check = %v calls=%d drains=%d, want nil calls=2 drains=1", got, calls, drains)
		}
	})

	t.Run("cold_pending_drain_error_skips_probe_then_retries", func(t *testing.T) {
		var cache os.PidfdCache
		var pending atomic.Bool
		pending.Store(true)
		calls := 0
		drains := 0
		var drainErr error = syscall.EAGAIN
		drain := func() error {
			drains++
			if drainErr != nil {
				return drainErr
			}
			pending.Store(false)
			return nil
		}
		cache.SetPendingReapCallbacks(pending.Load, drain)
		probe := func() error {
			calls++
			if pending.Load() {
				t.Errorf("probe called while pending reap still set")
			}
			return nil
		}
		if got := cache.Check(probe); !errors.Is(got, drainErr) || !os.IsTransientCloneFailure(got) || calls != 0 || drains != 1 {
			t.Fatalf("first Check = %v calls=%d drains=%d, want transient clone error wrapping %v calls=0 drains=1", got, calls, drains, drainErr)
		}
		if !pending.Load() {
			t.Fatalf("pending reap cleared despite drain error, calls=%d drains=%d", calls, drains)
		}
		drainErr = syscall.EINTR
		if got := cache.Check(probe); !errors.Is(got, drainErr) || !os.IsTransientCloneFailure(got) || calls != 0 || drains != 2 {
			t.Fatalf("second Check = %v calls=%d drains=%d, want transient clone error wrapping %v calls=0 drains=2", got, calls, drains, drainErr)
		}
		drainErr = nil
		if got := cache.Check(probe); got != nil || calls != 1 || drains != 3 {
			t.Fatalf("retry Check = %v calls=%d drains=%d, want nil calls=1 drains=3", got, calls, drains)
		}
		if pending.Load() {
			t.Fatalf("pending reap still set after successful drain, calls=%d drains=%d", calls, drains)
		}
		if got := cache.Check(probe); got != nil || calls != 1 || drains != 3 {
			t.Fatalf("terminal Check = %v calls=%d drains=%d, want nil calls=1 drains=3", got, calls, drains)
		}
	})
}

func TestCheckPidfdBoundedEINTR(t *testing.T) {
	t.Parallel()

	t.Run("persistent_eintr_open", func(t *testing.T) {
		calls := 0
		err := os.CheckPidfdWith(
			func(int, int) (uintptr, error) { calls++; return ^uintptr(0), syscall.EINTR },
			func(int, int, *unix.SiginfoChild, int, *syscall.Rusage) error {
				t.Fatal("unexpected waitid")
				return nil
			},
			func(uintptr, syscall.Signal) error { t.Fatal("unexpected sendSignal"); return nil },
			func(int) error { t.Fatal("unexpected close"); return nil },
			func() error { t.Fatal("unexpected checkClone"); return nil },
		)
		if !errors.Is(err, syscall.EINTR) || calls != os.MaxPidfdEINTRRetries {
			t.Fatalf("open persistent EINTR: err=%v calls=%d, want EINTR calls=%d", err, calls, os.MaxPidfdEINTRRetries)
		}
		if os.IsPidfdUnsupported(err) {
			t.Fatalf("EINTR from pidfd_open classified unsupported: %v", err)
		}
	})

	t.Run("persistent_eintr_waitid", func(t *testing.T) {
		calls := 0
		closed := 0
		err := os.CheckPidfdWith(
			func(int, int) (uintptr, error) { return 42, nil },
			func(int, int, *unix.SiginfoChild, int, *syscall.Rusage) error { calls++; return syscall.EINTR },
			func(uintptr, syscall.Signal) error { t.Fatal("unexpected sendSignal"); return nil },
			func(fd int) error {
				if fd != 42 {
					t.Errorf("closed fd=%d, want 42", fd)
				}
				closed++
				return nil
			},
			func() error { t.Fatal("unexpected checkClone"); return nil },
		)
		if !errors.Is(err, syscall.EINTR) || calls != os.MaxPidfdEINTRRetries || closed != 1 {
			t.Fatalf("waitid persistent EINTR: err=%v calls=%d closed=%d, want EINTR calls=%d closed=1",
				err, calls, closed, os.MaxPidfdEINTRRetries)
		}
		if os.IsPidfdUnsupported(err) {
			t.Fatalf("EINTR from pidfd_wait classified unsupported: %v", err)
		}
	})

	t.Run("persistent_eintr_send_signal", func(t *testing.T) {
		calls := 0
		closed := 0
		err := os.CheckPidfdWith(
			func(int, int) (uintptr, error) { return 43, nil },
			func(int, int, *unix.SiginfoChild, int, *syscall.Rusage) error { return syscall.ECHILD },
			func(uintptr, syscall.Signal) error { calls++; return syscall.EINTR },
			func(fd int) error {
				if fd != 43 {
					t.Errorf("closed fd=%d, want 43", fd)
				}
				closed++
				return nil
			},
			func() error { t.Fatal("unexpected checkClone"); return nil },
		)
		if !errors.Is(err, syscall.EINTR) || calls != os.MaxPidfdEINTRRetries || closed != 1 {
			t.Fatalf("sendSignal persistent EINTR: err=%v calls=%d closed=%d, want EINTR calls=%d closed=1",
				err, calls, closed, os.MaxPidfdEINTRRetries)
		}
		if os.IsPidfdUnsupported(err) {
			t.Fatalf("EINTR from pidfd_send_signal classified unsupported: %v", err)
		}
	})

	t.Run("bounded_transient_eintr_recovers", func(t *testing.T) {
		openCalls, waitCalls, sigCalls, closed, cloneCalls := 0, 0, 0, 0, 0
		err := os.CheckPidfdWith(
			func(int, int) (uintptr, error) {
				openCalls++
				if openCalls < 4 {
					return ^uintptr(0), syscall.EINTR
				}
				return 44, nil
			},
			func(int, int, *unix.SiginfoChild, int, *syscall.Rusage) error {
				waitCalls++
				if waitCalls < 4 {
					return syscall.EINTR
				}
				return syscall.ECHILD
			},
			func(uintptr, syscall.Signal) error {
				sigCalls++
				if sigCalls < 4 {
					return syscall.EINTR
				}
				return nil
			},
			func(int) error { closed++; return nil },
			func() error {
				if closed != 1 {
					t.Errorf("checkClone ran with closed=%d, want 1", closed)
				}
				cloneCalls++
				return nil
			},
		)
		if err != nil || openCalls != 4 || waitCalls != 4 || sigCalls != 4 || closed != 1 || cloneCalls != 1 {
			t.Fatalf("transient EINTR recovery: err=%v calls=(%d,%d,%d) closed=%d clone=%d",
				err, openCalls, waitCalls, sigCalls, closed, cloneCalls)
		}
	})
}

func countOpenFDsLinux(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatalf("ReadDir(/proc/self/fd): %v", err)
	}
	return len(entries)
}

func fillFDsToEMFILELinux(t *testing.T, headroom uint64) (orig syscall.Rlimit, fillers []int) {
	t.Helper()
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
		t.Fatalf("Getrlimit(RLIMIT_NOFILE): %v", err)
	}
	limit := uint64(countOpenFDsLinux(t)) + headroom
	if limit < 64 {
		limit = 64
	}
	if orig.Cur > limit {
		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: limit, Max: orig.Max}); err != nil {
			t.Fatalf("Setrlimit(RLIMIT_NOFILE=%d): %v", limit, err)
		}
	}
	for {
		fd, err := syscall.Open("/dev/null", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if err == syscall.EMFILE {
			return orig, fillers
		}
		if err != nil {
			for _, f := range fillers {
				_ = syscall.Close(f)
			}
			_ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig)
			t.Fatalf("Open(/dev/null): %v", err)
		}
		fillers = append(fillers, fd)
	}
}

func TestStartProcessImplicitPidfdEMFILERetry(t *testing.T) {
	const envVar = "OSTEST_IMPLICIT_PIDFD_EMFILE_RETRY"
	if os.Getenv(envVar) != "" {
		exe := testenv.Executable(t)
		beforeFDs := countOpenFDsLinux(t)

		orig, fillers := fillFDsToEMFILELinux(t, 16)
		restored := false
		restoreAll := func() {
			if restored {
				return
			}
			for _, f := range fillers {
				_ = syscall.Close(f)
			}
			fillers = nil
			if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
				t.Errorf("restore RLIMIT_NOFILE: %v", err)
			}
			restored = true
		}
		defer restoreAll()

		// 1. Trigger initial transient EMFILE in pidfd probe while 0 FDs free.
		if p, err := os.FindProcess(os.Getpid()); err != nil {
			t.Fatalf("FindProcess during EMFILE: %v", err)
		} else {
			_ = p.Release()
		}

		// 2. Free exactly 2 FDs: probe retry succeeds (needs 1 FD at a time),
		// status pipe takes both, implicit CLONE_PIDFD hits EMFILE pre-child,
		// and StartProcess must retry once without optional pidfd and succeed.
		for range 2 {
			last := len(fillers) - 1
			_ = syscall.Close(fillers[last])
			fillers = fillers[:last]
		}
		p, err := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{})
		if err != nil {
			t.Fatalf("implicit StartProcess with 2 free FDs failed: %v", err)
		}
		if err := p.WithHandle(func(uintptr) {}); err != os.ErrNoHandle {
			_, _ = p.Wait()
			t.Fatalf("fallback Process WithHandle: got %v, want %v", err, os.ErrNoHandle)
		}
		if _, err := p.Wait(); err != nil {
			t.Fatalf("fallback Process Wait: %v", err)
		}

		// 3. Caller-requested PidFD with 2 free FDs must NOT retry without PidFD.
		callerFD := -1
		pCaller, err := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{
			Sys: &syscall.SysProcAttr{PidFD: &callerFD},
		})
		if !errors.Is(err, syscall.EMFILE) {
			if pCaller != nil {
				_, _ = pCaller.Wait()
			}
			t.Fatalf("caller-requested PidFD with 2 free FDs: got err=%v, want EMFILE", err)
		}
		if callerFD != -1 {
			t.Fatalf("caller-requested PidFD after EMFILE: got %d, want -1 (slot untouched, no retry stole it)", callerFD)
		}

		// 3b. Explicit CLONE_PIDFD without a PidFD destination must NOT retry:
		// the retry would keep the flag but drop the output pointer, leaking
		// an unowned pidfd. With 2 free FDs the start fails EMFILE either
		// way, so pin the error contract and FD neutrality.
		explicitBefore := countOpenFDsLinux(t)
		_, explicitErr := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{
			Sys: &syscall.SysProcAttr{Cloneflags: syscall.CLONE_PIDFD},
		})
		if !errors.Is(explicitErr, syscall.EMFILE) {
			t.Fatalf("explicit CLONE_PIDFD without PidFD: got err=%v, want EMFILE", explicitErr)
		}
		if after := countOpenFDsLinux(t); after != explicitBefore {
			t.Fatalf("open FD count after explicit-flag EMFILE: got %d, want %d", after, explicitBefore)
		}

		// 4. Pre-child vs post-exec sentinel check on real syscall.StartProcess:
		// With 2 free FDs, clone fails pre-child leaving *PidFD == PidfdNotCreated.
		preFD := os.PidfdNotCreated
		_, _, preErr := syscall.StartProcess(exe, []string{exe, "-test.run=^$"}, &syscall.ProcAttr{
			Sys: &syscall.SysProcAttr{PidFD: &preFD},
		})
		if preErr != syscall.EMFILE || preFD != os.PidfdNotCreated {
			t.Fatalf("pre-child StartProcess: err=%v pidfd=%d, want EMFILE and %d", preErr, preFD, os.PidfdNotCreated)
		}
		if !os.ShouldRetryWithoutPidfd(&syscall.SysProcAttr{PidFD: &preFD}, os.PidfdOwned, preErr) {
			t.Fatal("ShouldRetryWithoutPidfd returned false for real pre-child EMFILE")
		}

		// 5. With 4 free FDs and CLONE_NEWUSER + UidMappings (implicit PidFD),
		// neither mapPipe end may leak on pre-child clone EMFILE.
		for range 2 {
			last := len(fillers) - 1
			_ = syscall.Close(fillers[last])
			fillers = fillers[:last]
		}
		pUser, errUser := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{
			Sys: &syscall.SysProcAttr{
				Cloneflags: syscall.CLONE_NEWUSER,
				UidMappings: []syscall.SysProcIDMap{
					{ContainerID: 0, HostID: os.Getuid(), Size: 1},
				},
			},
		})
		if errUser == nil {
			_, _ = pUser.Wait()
		}

		// 6. Restore FDs: no leaked FDs, post-exec failure changes *PidFD away from
		// PidfdNotCreated so it is never retried, and subsequent StartProcess gets a real pidfd.
		restoreAll()
		if afterFDs := countOpenFDsLinux(t); afterFDs != beforeFDs {
			t.Fatalf("open FD count after retries: got %d, want %d (leaked %d)", afterFDs, beforeFDs, afterFDs-beforeFDs)
		}

		postFD := os.PidfdNotCreated
		_, _, postErr := syscall.StartProcess("/noSuchExecutable", []string{"/noSuchExecutable"}, &syscall.ProcAttr{
			Sys: &syscall.SysProcAttr{PidFD: &postFD},
		})
		if postErr == nil || postFD == os.PidfdNotCreated {
			t.Fatalf("post-exec StartProcess: err=%v pidfd=%d, want error and pidfd != %d", postErr, postFD, os.PidfdNotCreated)
		}
		if os.ShouldRetryWithoutPidfd(&syscall.SysProcAttr{PidFD: &postFD}, os.PidfdOwned, syscall.EMFILE) {
			t.Fatalf("ShouldRetryWithoutPidfd returned true for post-exec cleaned pidfd=%d", postFD)
		}

		pAfter, err := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{})
		if err != nil {
			t.Fatalf("StartProcess after restoring FDs: %v", err)
		}
		called := false
		if err := pAfter.WithHandle(func(pidfd uintptr) {
			called = true
			if sigErr := unix.PidFDSendSignal(pidfd, 0); sigErr != nil && !errors.Is(sigErr, syscall.ESRCH) {
				t.Errorf("PidFDSendSignal(0) on recovered handle: %v", sigErr)
			}
		}); err != nil || !called {
			_, _ = pAfter.Wait()
			t.Fatalf("StartProcess WithHandle after restoring FDs: err=%v called=%v, want nil true", err, called)
		}
		if _, err := pAfter.Wait(); err != nil {
			t.Fatalf("Wait after restoring FDs: %v", err)
		}
		return
	}

	t.Parallel()
	requirePidfd(t)

	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.v", "-test.run=^"+t.Name()+"$")
	cmd = testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, envVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("subprocess did not run %s:\n%s", t.Name(), out)
	}
}

func TestShouldRetryWithoutPidfd(t *testing.T) {
	t.Parallel()

	modes := []struct {
		name  string
		owned bool
		run   func(sys *syscall.SysProcAttr, err error) bool
	}{
		{"none", false, func(sys *syscall.SysProcAttr, err error) bool {
			return os.ShouldRetryWithoutPidfd(sys, os.PidfdNone, err)
		}},
		{"owned", true, func(sys *syscall.SysProcAttr, err error) bool {
			return os.ShouldRetryWithoutPidfd(sys, os.PidfdOwned, err)
		}},
		{"dup", false, func(sys *syscall.SysProcAttr, err error) bool {
			return os.ShouldRetryWithoutPidfd(sys, os.PidfdDup, err)
		}},
	}
	fdNotCreated := os.PidfdNotCreated
	fdCleaned := -1
	fdLive := 7
	sysAttrs := []struct {
		name       string
		sys        *syscall.SysProcAttr
		notCreated bool
	}{
		{"nil_sys", nil, false},
		{"nil_pidfd", &syscall.SysProcAttr{}, false},
		{"not_created", &syscall.SysProcAttr{PidFD: &fdNotCreated}, true},
		{"post_fork_cleaned", &syscall.SysProcAttr{PidFD: &fdCleaned}, false},
		{"live_fd", &syscall.SysProcAttr{PidFD: &fdLive}, false},
	}
	errs := []struct {
		name      string
		err       error
		retryable bool
	}{
		{"EMFILE", syscall.EMFILE, true},
		{"ENFILE", syscall.ENFILE, true},
		{"ENOMEM", syscall.ENOMEM, true},
		{"EAGAIN", syscall.EAGAIN, false},
		{"EPERM", syscall.EPERM, false},
		{"ENOENT", syscall.ENOENT, false},
		{"EINVAL", syscall.EINVAL, false},
		{"ENOSYS", syscall.ENOSYS, false},
		{"nil", nil, false},
	}

	for _, m := range modes {
		for _, s := range sysAttrs {
			for _, e := range errs {
				want := m.owned && s.notCreated && e.retryable
				if got := m.run(s.sys, e.err); got != want {
					t.Errorf("ShouldRetryWithoutPidfd(mode=%s, sys=%s, err=%s) = %v, want %v",
						m.name, s.name, e.name, got, want)
				}
			}
		}
	}
}

func TestExplicitClonePidfd(t *testing.T) {
	t.Parallel()

	fd := -1
	for _, tc := range []struct {
		name string
		sys  *syscall.SysProcAttr
		want bool
	}{
		{"nil", nil, false},
		{"no_flags_no_pidfd", &syscall.SysProcAttr{}, false},
		{"flag_no_pidfd", &syscall.SysProcAttr{Cloneflags: syscall.CLONE_PIDFD}, true},
		{"flag_with_pidfd", &syscall.SysProcAttr{Cloneflags: syscall.CLONE_PIDFD, PidFD: &fd}, false},
		{"other_flags_no_pidfd", &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER}, false},
	} {
		if got := os.ExplicitClonePidfd(tc.sys); got != tc.want {
			t.Errorf("ExplicitClonePidfd(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestShouldRetryStartWithoutPidfd(t *testing.T) {
	t.Parallel()

	fdNotCreated := os.PidfdNotCreated
	fdCleaned := -1
	preparedOwned := &syscall.SysProcAttr{PidFD: &fdNotCreated}
	preparedCleaned := &syscall.SysProcAttr{PidFD: &fdCleaned}
	plainOrig := &syscall.SysProcAttr{}
	explicitOrig := &syscall.SysProcAttr{Cloneflags: syscall.CLONE_PIDFD}

	for _, tc := range []struct {
		name     string
		prepared *syscall.SysProcAttr
		orig     *syscall.SysProcAttr
		mode     os.PidfdMode
		err      error
		want     bool
	}{
		{"owned_prechild_emfile", preparedOwned, plainOrig, os.PidfdOwned, syscall.EMFILE, true},
		{"owned_prechild_enfile", preparedOwned, plainOrig, os.PidfdOwned, syscall.ENFILE, true},
		{"owned_prechild_enomem", preparedOwned, plainOrig, os.PidfdOwned, syscall.ENOMEM, true},
		{"owned_prechild_emfile_explicit_flag", preparedOwned, explicitOrig, os.PidfdOwned, syscall.EMFILE, false},
		{"owned_prechild_eperm", preparedOwned, plainOrig, os.PidfdOwned, syscall.EPERM, false},
		{"owned_postchild_emfile", preparedCleaned, plainOrig, os.PidfdOwned, syscall.EMFILE, false},
		{"dup_prechild_emfile", preparedOwned, plainOrig, os.PidfdDup, syscall.EMFILE, false},
		{"none_prechild_emfile", preparedOwned, plainOrig, os.PidfdNone, syscall.EMFILE, false},
	} {
		if got := os.ShouldRetryStartWithoutPidfd(tc.prepared, tc.orig, tc.mode, tc.err); got != tc.want {
			t.Errorf("ShouldRetryStartWithoutPidfd(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCheckPidfdCloneStageMarked(t *testing.T) {
	t.Parallel()

	goodOpen := func(int, int) (uintptr, error) { return 42, nil }
	goodWait := func(int, int, *unix.SiginfoChild, int, *syscall.Rusage) error { return syscall.ECHILD }
	goodSig := func(uintptr, syscall.Signal) error { return nil }
	goodClose := func(int) error { return nil }

	cloneErr := os.CheckPidfdWith(goodOpen, goodWait, goodSig, goodClose,
		func() error { return syscall.EAGAIN })
	var marked os.CloneProbeError
	if !errors.As(cloneErr, &marked) {
		t.Fatalf("clone-stage error %v is not a CloneProbeError", cloneErr)
	}
	if !errors.Is(cloneErr, syscall.EAGAIN) || os.IsPidfdUnsupported(cloneErr) {
		t.Fatalf("clone-stage error %v: want EAGAIN, transient", cloneErr)
	}

	openErr := os.CheckPidfdWith(
		func(int, int) (uintptr, error) { return 0, syscall.EAGAIN },
		goodWait, goodSig, goodClose,
		func() error { t.Fatal("unexpected checkClone"); return nil })
	if errors.As(openErr, &marked) {
		t.Fatalf("open-stage error %v carries the clone marker", openErr)
	}

	unsupportedClone := os.CheckPidfdWith(goodOpen, goodWait, goodSig, goodClose,
		func() error { return syscall.EINVAL })
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"bare_transient", syscall.EAGAIN, false},
		{"open_stage", openErr, false},
		{"clone_transient", cloneErr, true},
		{"clone_unsupported", unsupportedClone, false},
		{"bare_unsupported", syscall.EINVAL, false},
	} {
		if got := os.IsTransientCloneFailure(tc.err); got != tc.want {
			t.Errorf("IsTransientCloneFailure(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPidfdFindDuringCloneOutage(t *testing.T) {
	const envVar = "OSTEST_PIDFD_FIND_CLONE_OUTAGE"
	if os.Getenv(envVar) != "" {
		// RLIMIT_NPROC was left out of the syscall package (not in
		// POSIX.1); on Linux it is resource 6 (see __RLIMIT_NPROC).
		// On the mips family it is resource 8 instead; rather than carry
		// an arch table, skip there.
		if runtime.GOARCH == "mips" || runtime.GOARCH == "mipsle" || runtime.GOARCH == "mips64" || runtime.GOARCH == "mips64le" {
			t.Skipf("skipping: RLIMIT_NPROC resource number differs on %s", runtime.GOARCH)
		}
		const rlimitNProc = 6
		var origNproc syscall.Rlimit
		if err := syscall.Getrlimit(rlimitNProc, &origNproc); err != nil {
			t.Fatalf("Getrlimit(RLIMIT_NPROC): %v", err)
		}
		restore := func() {
			if err := syscall.Setrlimit(rlimitNProc, &origNproc); err != nil {
				t.Fatalf("restore RLIMIT_NPROC: %v", err)
			}
		}
		// RLIMIT_NPROC counts every thread of the test process, so no new
		// clone can succeed while the limit is 1, but pidfd_open still can.
		if err := syscall.Setrlimit(rlimitNProc, &syscall.Rlimit{Cur: 1, Max: origNproc.Max}); err != nil {
			t.Fatalf("Setrlimit(RLIMIT_NPROC, 1): %v", err)
		}

		// Without an isolated clone-stage outage there is nothing to assert:
		// a privileged process bypasses RLIMIT_NPROC (CAP_SYS_RESOURCE), so
		// the clone succeeds, as do kernels or sandboxes with their own
		// probe outcome. Skip instead of failing.
		probeErr := os.CheckPidfdOnce()
		if !os.IsTransientCloneFailure(probeErr) {
			restore()
			t.Skipf("skipping: no transient clone-stage probe failure (probeErr=%v)", probeErr)
		}

		// FindProcess must still recover a real pidfd instead of falling
		// back to a numeric pid.
		p, err := os.FindProcess(os.Getpid())
		if err != nil {
			restore()
			t.Fatalf("FindProcess during clone outage: %v", err)
		}
		called := false
		if err := p.WithHandle(func(pidfd uintptr) {
			called = true
			if sigErr := unix.PidFDSendSignal(pidfd, 0); sigErr != nil {
				t.Errorf("PidFDSendSignal(0) on fallback handle: %v", sigErr)
			}
		}); err != nil || !called {
			restore()
			p.Release()
			t.Fatalf("WithHandle during clone outage: err=%v called=%v, want nil true", err, called)
		}
		p.Release()

		// Restoring NPROC must recover the probe: nothing latched.
		restore()
		if err := os.CheckPidfdOnce(); err != nil {
			t.Fatalf("CheckPidfdOnce after NPROC restore: got %v, want nil", err)
		}
		return
	}

	t.Parallel()
	requirePidfd(t)

	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.v", "-test.run=^"+t.Name()+"$")
	cmd = testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, envVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: "+t.Name()) && !strings.Contains(string(out), "--- SKIP: "+t.Name()) {
		t.Fatalf("subprocess did not run %s:\n%s", t.Name(), out)
	}
}

func TestStartProcessPipeEMFILEPreserved(t *testing.T) {
	const envVar = "OSTEST_PIPE_EMFILE_PRESERVED"
	if os.Getenv(envVar) != "" {
		exe := testenv.Executable(t)
		beforeFDs := countOpenFDsLinux(t)

		// Warm the cache to Supported with a real pidfd start.
		p0, err := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{})
		if err != nil {
			t.Fatalf("warm StartProcess: %v", err)
		}
		if _, err := p0.Wait(); err != nil {
			t.Fatalf("warm StartProcess Wait: %v", err)
		}
		if err := os.CheckPidfdOnce(); err != nil {
			t.Fatalf("warm CheckPidfdOnce: got %v, want nil", err)
		}

		// Leave exactly 1 free FD: the status pipe (2 FDs) cannot be
		// allocated, so the failure is a pipe failure, not a clone
		// failure, even though the error is the same EMFILE. Filling
		// leaves 0 free; closing one filler frees exactly 1.
		orig, fillers := fillFDsToEMFILELinux(t, 16)
		restoreAll := func() {
			for _, f := range fillers {
				_ = syscall.Close(f)
			}
			fillers = nil
			if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
				t.Errorf("restore RLIMIT_NOFILE: %v", err)
			}
		}
		defer restoreAll()
		last := len(fillers) - 1
		_ = syscall.Close(fillers[last])
		fillers = fillers[:last]

		// The retry must fail identically and preserve EMFILE rather than
		// converting a pipe failure into anything else.
		_, retryErr := os.StartProcess(exe, []string{exe, "-test.run=^$"}, &os.ProcAttr{})
		if !errors.Is(retryErr, syscall.EMFILE) {
			t.Fatalf("pipe-EMFILE StartProcess: got err=%v, want EMFILE", retryErr)
		}

		restoreAll()
		if afterFDs := countOpenFDsLinux(t); afterFDs != beforeFDs {
			t.Fatalf("open FD count after pipe EMFILE: got %d, want %d", afterFDs, beforeFDs)
		}
		return
	}

	t.Parallel()
	requirePidfd(t)

	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.v", "-test.run=^"+t.Name()+"$")
	cmd = testenv.CleanCmdEnv(cmd)
	cmd.Env = append(cmd.Env, envVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: "+t.Name()) {
		t.Fatalf("subprocess did not run %s:\n%s", t.Name(), out)
	}
}
