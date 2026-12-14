// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"syscall"
	"unsafe"
)

// An ArgError identifies an argument that cannot be encoded for the kernel.
type ArgError struct {
	Op  string
	Arg string
}

func (e *ArgError) Error() string {
	return "linux." + e.Op + ": " + e.Arg + " out of range"
}

// WaitOptions is a bit set for [Waitid]. Combine one or more event kinds
// with optional modifiers. The kernel validates the bits.
type WaitOptions uint32

const (
	WaitExited    WaitOptions = syscall.WEXITED    // Report termination.
	WaitStopped   WaitOptions = syscall.WSTOPPED   // Report stops.
	WaitContinued WaitOptions = syscall.WCONTINUED // Report resumption.
	WaitNoHang    WaitOptions = syscall.WNOHANG    // Return immediately if no event is ready.
	WaitNoWait    WaitOptions = syscall.WNOWAIT    // Observe without consuming the event.
)

// An Event describes one child state change. Its zero value means no event.
type Event struct {
	code   int32
	pid    int32
	status int32
}

const (
	cldExited    = 1
	cldKilled    = 2
	cldDumped    = 3
	cldTrapped   = 4
	cldStopped   = 5
	cldContinued = 6
)

// None reports whether there was no event.
func (e Event) None() bool { return e.pid == 0 }

// Pid returns the child process ID, or zero for no event.
func (e Event) Pid() int { return int(e.pid) }

// Exited returns the exit code and true for a normal exit, otherwise 0 and false.
func (e Event) Exited() (code int, ok bool) {
	if e.code != cldExited {
		return 0, false
	}
	return int(e.status), true
}

// Signaled returns the terminating signal, the kernel's core dump flag and
// true for death by signal. Otherwise it returns 0, false, false.
func (e Event) Signaled() (sig syscall.Signal, core bool, ok bool) {
	if e.code != cldKilled && e.code != cldDumped {
		return 0, false, false
	}
	return syscall.Signal(e.status), e.code == cldDumped, true
}

// Stopped returns the stop signal and true for a stop, otherwise 0 and false.
// It treats a tracing trap as a stop and does not distinguish the two. For a
// trap, sig is the kernel's ptrace stop code: the signal in bits 0-6, 0x80
// for a system call stop under PTRACE_O_TRACESYSGOOD, and the ptrace event
// in bits 8-15.
func (e Event) Stopped() (sig syscall.Signal, ok bool) {
	if e.code != cldStopped && e.code != cldTrapped {
		return 0, false
	}
	return syscall.Signal(e.status), true
}

// Continued reports whether a stopped child resumed.
func (e Event) Continued() bool { return e.code == cldContinued }

// Waitid waits for an event selected by opts for the child with the given
// positive pid (P_PID). It consumes the event unless opts includes [WaitNoWait].
// With [WaitNoHang], a live child with no selected event yields a zero Event
// and nil error. A caller that traces the child receives each stop of the
// child as a trap, whatever opts holds.
//
// A pid outside the signed 32-bit range yields an *[ArgError]. Waitid makes
// one call without retrying and returns kernel errors as [syscall.Errno].
// A blocking call fails with [syscall.EINTR] only when a signal handler
// installed without SA_RESTART runs. Go installs its handlers with
// SA_RESTART, so only a handler from non-Go code causes EINTR, and then the
// caller must retry.
// On error the Event is zero. Waitid panics if the kernel reports a different
// child or an unknown child event code.
func Waitid(pid int, opts WaitOptions) (Event, error) {
	if int(int32(pid)) != pid {
		return Event{}, &ArgError{Op: "Waitid", Arg: "pid"}
	}
	const pPID = 1
	var info siginfo
	_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pPID, uintptr(pid), uintptr(unsafe.Pointer(&info)), uintptr(opts), 0, 0)
	if errno != 0 {
		return Event{}, errno
	}
	return info.event(int32(pid)), nil
}

// Linux siginfo_t for SIGCHLD, from asm-generic/siginfo.h on LP64.
type siginfo struct {
	_      [0]uint64
	signo  int32
	errno  int32
	code   int32
	_      int32
	pid    int32
	uid    uint32
	status int32
	_      [100]byte
}

var (
	_ [128]byte = [unsafe.Sizeof(siginfo{})]byte{}
	_ [8]byte   = [unsafe.Alignof(siginfo{})]byte{}
	_ [0]byte   = [unsafe.Offsetof(siginfo{}.signo)]byte{}
	_ [4]byte   = [unsafe.Offsetof(siginfo{}.errno)]byte{}
	_ [8]byte   = [unsafe.Offsetof(siginfo{}.code)]byte{}
	_ [16]byte  = [unsafe.Offsetof(siginfo{}.pid)]byte{}
	_ [20]byte  = [unsafe.Offsetof(siginfo{}.uid)]byte{}
	_ [24]byte  = [unsafe.Offsetof(siginfo{}.status)]byte{}
)

func (info *siginfo) event(pid int32) Event {
	if info.pid == 0 {
		return Event{}
	}
	if info.pid != pid {
		panic("linux: waitid returned a different pid")
	}
	if info.code < cldExited || info.code > cldContinued {
		msg := []byte("linux: waitid returned unknown si_code 0x00000000")
		for i, c := len(msg)-1, uint32(info.code); c != 0; i, c = i-1, c>>4 {
			msg[i] = "0123456789abcdef"[c&15]
		}
		panic(string(msg))
	}
	return Event{code: info.code, pid: info.pid, status: info.status}
}
