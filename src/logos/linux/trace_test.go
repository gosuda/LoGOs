// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A traced helper runs one case of traceCases on its main thread, the only
// thread that the parent traces, and brackets the operation with two getpid
// markers. The parent records each entry of a counted system call between
// the markers, with its arguments and its return value, and detaches at the
// closing marker. A helper runs no tests and starts no process.

const (
	traceMode   = "trace "
	markerOpen  = 0x6c6f676f73000001
	markerClose = 0x6c6f676f73000002
)

// counted lists the system calls that a trace records: the descriptor
// operations of G8 and the creating calls.
var counted = []uint64{
	syscall.SYS_CLOSE, syscall.SYS_DUP, syscall.SYS_DUP3, syscall.SYS_FCNTL,
	syscall.SYS_EVENTFD2, sysMemfdCreate, sysPidfdOpen,
}

func init() {
	if strings.HasPrefix(os.Getenv(helperEnv), traceMode) {
		runtime.LockOSThread()
	}
}

// between runs op between the two markers.
func between(op func()) {
	syscall.RawSyscall(syscall.SYS_GETPID, markerOpen, 0, 0)
	op()
	syscall.RawSyscall(syscall.SYS_GETPID, markerClose, 0, 0)
}

// traceCases are the operations that a traced helper runs. Each returns a
// descriptor that the parent compares with the trace, or -1, and its error.
// Setup before between is not traced.
var traceCases = map[string]func() (int, error){
	"none": func() (n int, err error) {
		var fd FD
		between(func() { err = Close(&fd) })
		return -1, err
	},
	"close": func() (n int, err error) {
		if n, err = pipe(); err != nil {
			return n, err
		}
		between(func() {
			var fd FD
			if fd, err = Own(n); err == nil {
				err = Close(&fd)
			}
		})
		return n, err
	},
	"release": func() (n int, err error) {
		if n, err = pipe(); err != nil {
			return n, err
		}
		between(func() {
			var fd FD
			if fd, err = Own(n); err == nil && fd.Valid() {
				moved := Move(&fd)
				if moved.Int() == n {
					n = Release(&moved)
				}
			}
		})
		return n, err
	},
	"eventfd": func() (int, error) {
		return createBetween(func() (FD, error) { return Eventfd(7, EventfdNonblock|EventfdSemaphore) })
	},
	"eventfd-flags": func() (int, error) {
		return createBetween(func() (FD, error) { return Eventfd(0, 1<<30) })
	},
	"memfd": func() (int, error) {
		return createBetween(func() (FD, error) { return MemfdCreate("logos", MemfdAllowSealing) })
	},
	"memfd-long": func() (int, error) {
		name := strings.Repeat("x", 250)
		return createBetween(func() (FD, error) { return MemfdCreate(name, 0) })
	},
	"memfd-nul": func() (int, error) {
		return createBetween(func() (FD, error) { return MemfdCreate("a\x00b", 0) })
	},
	"pidfd": func() (int, error) {
		pid := os.Getpid()
		return createBetween(func() (FD, error) { return PidfdOpen(pid, PidfdNonblock) })
	},
	"pidfd-none": func() (int, error) {
		return createBetween(func() (FD, error) { return PidfdOpen(noPid, 0) })
	},
	"pidfd-range": func() (int, error) {
		pid := os.Getpid()
		return createBetween(func() (FD, error) { return PidfdOpen(1<<32+pid, 0) })
	},
}

// noPid is PID_MAX_LIMIT on 64-bit Linux, one above the largest pid the
// kernel can assign.
const noPid = 1 << 22

// createBetween runs create between the markers and returns the new
// descriptor, or -1, and the error.
func createBetween(create func() (FD, error)) (int, error) {
	var fd FD
	var err error
	between(func() { fd, err = create() })
	if !fd.Valid() {
		return -1, err
	}
	return fd.Int(), err
}

// runTraceCase runs a case in the helper and prints its descriptor and its
// error.
func runTraceCase(name string) {
	run, ok := traceCases[name]
	if !ok {
		os.Exit(2)
	}
	n, err := run()
	fmt.Println(n, describe(err))
}

func describe(err error) string {
	switch err := err.(type) {
	case nil:
		return "nil"
	case syscall.Errno:
		return fmt.Sprintf("errno %d", int(err))
	case *ArgError:
		return "ArgError " + err.Op + " " + err.Arg
	}
	return fmt.Sprintf("unexpected %T %v", err, err)
}

// A sysCall is one counted entry and its return value.
type sysCall struct {
	nr   uint64
	args [6]uint64
	ret  int64
}

// ptrace_syscall_info from linux/ptrace.h; the exit return value shares
// the offset of the entry system call number.
type syscallInfo struct {
	op   uint8
	_    [7]uint8
	ip   uint64
	sp   uint64
	nr   uint64
	args [6]uint64
	_    [2]uint32
}

const (
	ptraceGetSyscallInfo = 0x420e
	ptraceOExitKill      = 0x100000
	syscallInfoEntry     = 1
	syscallInfoExit      = 2
)

var errTraceUnavailable = errors.New("tracing unavailable")

// traceCase runs the named case in a traced helper and returns the counted
// calls between the markers and the descriptor and error that the case
// printed.
func traceCase(t *testing.T, name string) (calls []sysCall, n int, errText string) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = []string{helperEnv + "=" + traceMode + name}
	cmd.SysProcAttr = &syscall.SysProcAttr{Ptrace: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		if os.IsPermission(err) {
			t.Skipf("traced case %s: ptrace denied at helper start: %v", name, err)
		}
		t.Fatal(err)
	}
	var err error
	calls, err = follow(cmd.Process.Pid)
	if err != nil {
		cmd.Process.Kill()
	}
	werr := cmd.Wait()
	if errors.Is(err, errTraceUnavailable) {
		// The child was already killed and waited for above, so a
		// werr that is not the expected *exec.ExitError from that
		// kill is a cleanup wait failure.
		var exitErr *exec.ExitError
		if werr != nil && !errors.As(werr, &exitErr) {
			t.Fatalf("traced case %s: cleanup wait: %v", name, werr)
		}
		t.Skipf("traced case %s: %v", name, err)
	}
	if err != nil || werr != nil {
		t.Fatalf("traced case %s: %v, %v\n%s", name, err, werr, out.String())
	}
	field, errText, ok := strings.Cut(strings.TrimSuffix(out.String(), "\n"), " ")
	n, err = strconv.Atoi(field)
	if !ok || err != nil {
		t.Fatalf("traced case %s printed %q", name, out.String())
	}
	return calls, n, errText
}

// follow traces pid from its first stop to the closing marker and detaches.
func follow(pid int) ([]sysCall, error) {
	var ws syscall.WaitStatus
	if _, err := syscall.Wait4(pid, &ws, 0, nil); err != nil {
		return nil, err
	}
	if !ws.Stopped() || ws.StopSignal() != syscall.SIGTRAP {
		return nil, fmt.Errorf("first stop %#x", ws)
	}
	if err := syscall.PtraceSetOptions(pid, syscall.PTRACE_O_TRACESYSGOOD|ptraceOExitKill); err != nil {
		if os.IsPermission(err) {
			return nil, fmt.Errorf("%w: PTRACE_SETOPTIONS: %w", errTraceUnavailable, err)
		}
		return nil, err
	}
	var calls []sysCall
	inside, pending := false, false
	sig := 0
	for {
		if err := syscall.PtraceSyscall(pid, sig); err != nil {
			return nil, err
		}
		if _, err := syscall.Wait4(pid, &ws, 0, nil); err != nil {
			return nil, err
		}
		if !ws.Stopped() {
			return nil, fmt.Errorf("helper ended before the closing marker: %#x", ws)
		}
		sig = 0
		if ws.StopSignal() != syscall.SIGTRAP|0x80 {
			sig = int(ws.StopSignal())
			continue
		}
		var info syscallInfo
		_, _, errno := syscall.Syscall6(syscall.SYS_PTRACE, ptraceGetSyscallInfo, uintptr(pid), unsafe.Sizeof(info), uintptr(unsafe.Pointer(&info)), 0, 0)
		if errno != 0 {
			if errno == syscall.EIO || errno == syscall.ENOSYS || errno == syscall.EINVAL {
				return nil, fmt.Errorf("%w: %w", errTraceUnavailable, errno)
			}
			return nil, errno
		}
		switch {
		case info.op == syscallInfoExit && pending:
			calls[len(calls)-1].ret = int64(info.nr)
			pending = false
		case info.op != syscallInfoEntry:
		case info.nr == syscall.SYS_GETPID && info.args[0] == markerOpen:
			inside = true
		case info.nr == syscall.SYS_GETPID && info.args[0] == markerClose:
			if !inside {
				return nil, fmt.Errorf("closing marker without opening marker")
			}
			return calls, syscall.PtraceDetach(pid)
		case inside && slices.Contains(counted, info.nr):
			calls = append(calls, sysCall{nr: info.nr, args: info.args})
			pending = true
		}
	}
}
