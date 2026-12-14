// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Support for pidfd was added during the course of a few Linux releases:
//  v5.1: pidfd_send_signal syscall;
//  v5.2: CLONE_PIDFD flag for clone syscall;
//  v5.3: pidfd_open syscall, clone3 syscall;
//  v5.4: P_PIDFD idtype support for waitid syscall;
//  v5.6: pidfd_getfd syscall.
//
// N.B. Alternative Linux implementations may not follow this ordering. e.g.,
// QEMU user mode 7.2 added pidfd_open, but CLONE_PIDFD was not added until
// 8.0.

package os

import (
	"errors"
	"internal/syscall/unix"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	_ "unsafe" // for linkname
)

// pidfdNotCreated marks an os-owned PidFD slot that no child has filled yet, distinguishing a pre-child resource failure from a post-clone one.
const pidfdNotCreated = -2

// ensurePidfd initializes the PidFD field in sysAttr if it is not already set.
// It returns the original or modified SysProcAttr struct and how getPidfd
// should obtain the process handle for this StartProcess call.
func ensurePidfd(sysAttr *syscall.SysProcAttr) (*syscall.SysProcAttr, pidfdMode) {
	if !pidfdWorks() {
		return sysAttr, pidfdNone
	}

	pidfd := pidfdNotCreated

	if sysAttr == nil {
		return &syscall.SysProcAttr{
			PidFD: &pidfd,
		}, pidfdOwned
	}
	if sysAttr.PidFD == nil {
		newSys := *sysAttr
		newSys.PidFD = &pidfd
		return &newSys, pidfdOwned
	}

	return sysAttr, pidfdDup
}

// getPidfd returns the value of sysAttr.PidFD (or its duplicate if mode is
// pidfdDup) and a flag indicating whether the value can be used.
func getPidfd(sysAttr *syscall.SysProcAttr, mode pidfdMode) (uintptr, bool) {
	if mode == pidfdNone {
		return 0, false
	}

	h := *sysAttr.PidFD
	if mode == pidfdDup {
		dupH, e := unix.Fcntl(h, syscall.F_DUPFD_CLOEXEC, 0)
		if e != nil {
			return 0, false
		}
		h = dupH
	}
	return uintptr(h), true
}

// shouldRetryWithoutPidfd reports whether a failed start can be retried
// without a pidfd. It returns true only for an os-owned pidfd (mode is
// pidfdOwned) whose PidFD slot is still present and still holds
// pidfdNotCreated (meaning no child was created and no pidfd was
// filled in), and whose error is a transient resource-exhaustion
// errno: EMFILE, ENFILE, or ENOMEM.
func shouldRetryWithoutPidfd(sysAttr *syscall.SysProcAttr, mode pidfdMode, err error) bool {
	if mode != pidfdOwned || sysAttr == nil || sysAttr.PidFD == nil || *sysAttr.PidFD != pidfdNotCreated {
		return false
	}
	errno, ok := errors.AsType[syscall.Errno](err)
	if !ok {
		return false
	}
	switch errno {
	case syscall.EMFILE,
		syscall.ENFILE,
		syscall.ENOMEM:
		return true
	default:
		return false
	}
}

// explicitClonePidfd reports whether sysAttr explicitly requests a pidfd
// via the CLONE_PIDFD clone flag without providing a PidFD destination.
// This is the shape whose retry would keep the flag but drop the
// destination and leak an unowned pidfd.
func explicitClonePidfd(sysAttr *syscall.SysProcAttr) bool {
	return sysAttr != nil && sysAttr.PidFD == nil && sysAttr.Cloneflags&syscall.CLONE_PIDFD != 0
}

// shouldRetryStartWithoutPidfd reports whether a failed StartProcess call
// can be retried without a pidfd. It is the call-site wiring that combines
// both halves: shouldRetryWithoutPidfd on the prepared attributes and the
// explicitClonePidfd guard on the caller's original attributes.
func shouldRetryStartWithoutPidfd(prepared, orig *syscall.SysProcAttr, mode pidfdMode, err error) bool {
	return shouldRetryWithoutPidfd(prepared, mode, err) && !explicitClonePidfd(orig)
}

// pidfdFind returns the process handle for pid.
//
// When the capability probe failed only in its clone stage for a transient
// reason, pidfd_open, waitid and pidfd_send_signal already passed, so a
// find can still succeed: try pidfd_open instead of giving up with ENOSYS.
// Any other probe outcome keeps the old behavior. A failed fallback open
// keeps findProcess's PID fallback (or its done-process mapping).
func pidfdFind(pid int) (uintptr, error) {
	if err := checkPidfdOnce(); err != nil && !isTransientCloneFailure(err) {
		return 0, syscall.ENOSYS
	}

	h, err := unix.PidFDOpen(pid, 0)
	if err != nil {
		return 0, convertESRCH(err)
	}
	return h, nil
}

// pidfdWait waits for the process to complete,
// and updates the process status to done.
func (p *Process) pidfdWait() (*ProcessState, error) {
	// When pidfd is used, there is no wait/kill race (described in CL 23967)
	// because the PID recycle issue doesn't exist (IOW, pidfd, unlike PID,
	// is guaranteed to refer to one particular process). Thus, there is no
	// need for the workaround (blockUntilWaitable + sigMu) from pidWait.
	//
	// We _do_ need to be careful about reuse of the pidfd FD number when
	// closing the pidfd. See handle for more details.
	handle, status := p.handleTransientAcquire()
	switch status {
	case statusDone:
		// Process already completed Wait, or was not found by
		// pidfdFind. Return ECHILD for consistency with what the wait
		// syscall would return.
		return nil, NewSyscallError("wait", syscall.ECHILD)
	case statusReleased:
		return nil, syscall.EINVAL
	}
	defer p.handleTransientRelease()

	var (
		info   unix.SiginfoChild
		rusage syscall.Rusage
	)
	err := ignoringEINTR(func() error {
		return unix.Waitid(unix.P_PIDFD, int(handle), &info, syscall.WEXITED, &rusage)
	})
	if err != nil {
		return nil, NewSyscallError("waitid", err)
	}

	// Update the Process status to statusDone.
	// This also releases a reference to the handle.
	p.doRelease(statusDone)

	return &ProcessState{
		pid:    int(info.Pid),
		status: info.WaitStatus(),
		rusage: &rusage,
	}, nil
}

// pidfdSendSignal sends a signal to the process.
func (p *Process) pidfdSendSignal(s syscall.Signal) error {
	handle, status := p.handleTransientAcquire()
	switch status {
	case statusDone:
		return ErrProcessDone
	case statusReleased:
		return errProcessReleased
	}
	defer p.handleTransientRelease()

	return convertESRCH(unix.PidFDSendSignal(handle, s))
}

type pidfdState uint32

const (
	pidfdUnknown pidfdState = iota
	pidfdSupported
	pidfdUnsupported
)

// pidfdCache records the outcome of the pidfd capability probe.
//
// Invariants:
//   - The cached state only moves from pidfdUnknown to a terminal state
//     (pidfdSupported or pidfdUnsupported); the first conclusive result wins.
//     A probe that fails for a transient reason (see isPidfdUnsupported)
//     publishes nothing, so a later call retries the probe.
//   - Cold probes run one at a time under mu; concurrent first calls
//     serialize and share the published result instead of cloning one probe
//     child each.
//   - A terminal cache hit still runs the probe when the syscall prober
//     holds an unreaped probe child (see pendingReap), so that child is
//     never stranded by the cached result; the drain probe's own error is
//     discarded and the first published result is returned.
type pidfdCache struct {
	state atomic.Uint32
	mu    sync.Mutex
	err   error
	// pendingReap reports whether the syscall clone(CLONE_PIDFD)
	// prober holds an unreaped probe child. It defaults to nil,
	// meaning none; the process-wide cache wires it to the real
	// syscall prober. Tests set it to inject that condition.
	pendingReap func() bool
}

func (c *pidfdCache) check(probe func() error) error {
	switch pidfdState(c.state.Load()) {
	case pidfdSupported:
		if !c.hasPendingReap() {
			return nil
		}
	case pidfdUnsupported:
		if !c.hasPendingReap() {
			return c.err
		}
	}
	return c.checkSlow(probe)
}

func (c *pidfdCache) hasPendingReap() bool {
	return c.pendingReap != nil && c.pendingReap()
}

func (c *pidfdCache) checkSlow(probe func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	prev := pidfdState(c.state.Load())
	terminal := prev == pidfdSupported || prev == pidfdUnsupported
	if terminal && !c.hasPendingReap() {
		if prev == pidfdSupported {
			return nil
		}
		return c.err
	}

	err := probe()
	if terminal {
		// The probe ran only to drain a pending syscall probe child;
		// keep the first published result.
		if prev == pidfdSupported {
			return nil
		}
		return c.err
	}
	if err == nil {
		c.state.Store(uint32(pidfdSupported))
		return nil
	}
	if isPidfdUnsupported(err) {
		c.err = err
		c.state.Store(uint32(pidfdUnsupported))
	}
	return err
}

// isPidfdUnsupported reports whether err from checkPidfd proves pidfd is
// permanently unsupported in this kernel or execution environment rather than
// failing due to a transient condition such as EMFILE, ENFILE, ENOMEM, EAGAIN,
// or EINTR.
func isPidfdUnsupported(err error) bool {
	if errors.Is(err, errors.ErrUnsupported) {
		return true
	}
	errno, ok := errors.AsType[syscall.Errno](err)
	if !ok {
		return false
	}
	switch errno {
	case syscall.EINVAL,
		syscall.EPERM,
		syscall.EACCES,
		syscall.EBADF,
		syscall.ENODEV:
		return true
	default:
		return false
	}
}

var pidfdSupport = pidfdCache{pendingReap: clonePidfdPending}

// pidfdWorks returns whether we can use pidfd on this system.
func pidfdWorks() bool {
	return checkPidfdOnce() == nil
}

// checkPidfdOnce caches conclusive pidfd capability probe results while
// retrying after transient failures.
func checkPidfdOnce() error {
	return pidfdSupport.check(checkPidfd)
}

const maxPidfdEINTRRetries = 16

type pidfdProbeOps struct {
	open       func(pid, flags int) (uintptr, error)
	waitid     func(idType, id int, info *unix.SiginfoChild, options int, rusage *syscall.Rusage) error
	sendSignal func(pidfd uintptr, s syscall.Signal) error
	close      func(fd int) error
	checkClone func() error
}

// checkPidfd checks whether all required pidfd-related syscalls work. This
// consists of pidfd_open and pidfd_send_signal syscalls, waitid syscall with
// idtype of P_PIDFD, and clone(CLONE_PIDFD).
//
// Reasons for non-working pidfd syscalls include an older kernel and an
// execution environment in which the above system calls are restricted by
// seccomp or a similar technology.
func checkPidfd() error {
	return checkPidfdWith(pidfdProbeOps{
		open:       unix.PidFDOpen,
		waitid:     unix.Waitid,
		sendSignal: unix.PidFDSendSignal,
		close:      syscall.Close,
		checkClone: checkClonePidfd,
	})
}

func checkPidfdWith(ops pidfdProbeOps) error {
	// In Android version < 12, pidfd-related system calls are not allowed
	// by seccomp and trigger the SIGSYS signal. See issue #69065.
	// Cold probes run one at a time under the cache mutex, so a plain
	// ignore/restore pair stays balanced without depth accounting.
	if runtime.GOOS == "android" {
		ignoreSIGSYS()
		defer restoreSIGSYS()
	}

	// Get a pidfd of the current process (opening of "/proc/self" won't
	// work for waitid).
	var fd uintptr
	var err error
	for range maxPidfdEINTRRetries {
		fd, err = ops.open(syscall.Getpid(), 0)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		return NewSyscallError("pidfd_open", err)
	}

	// Check waitid(P_PIDFD) works.
	for range maxPidfdEINTRRetries {
		var info unix.SiginfoChild
		// We don't actually care about the info, but passing a nil pointer
		// makes valgrind complain because 0x0 is unaddressable.
		err = ops.waitid(unix.P_PIDFD, int(fd), &info, syscall.WEXITED, nil)
		if err != syscall.EINTR {
			break
		}
	}
	// Expect ECHILD from waitid since we're not our own parent.
	if err != syscall.ECHILD {
		ops.close(int(fd))
		return NewSyscallError("pidfd_wait", err)
	}

	// Check pidfd_send_signal works (should be able to send 0 to itself).
	for range maxPidfdEINTRRetries {
		err = ops.sendSignal(fd, 0)
		if err != syscall.EINTR {
			break
		}
	}
	ops.close(int(fd))
	if err != nil {
		return NewSyscallError("pidfd_send_signal", err)
	}

	// Verify that clone(CLONE_PIDFD) works.
	//
	// This shouldn't be necessary since pidfd_open was added in Linux 5.3,
	// after CLONE_PIDFD in Linux 5.2, but some alternative Linux
	// implementations may not adhere to this ordering.
	if err := ops.checkClone(); err != nil {
		// Mark the stage: the open, waitid and send-signal stages above
		// wrap their failures in *SyscallError, so a cloneProbeError tells
		// pidfdFind that those stages already passed. It unwraps to the
		// stage error, so classification and matching are unchanged.
		return cloneProbeError{err}
	}

	return nil
}

// Provided by syscall.
//
//go:linkname checkClonePidfd
func checkClonePidfd() error

// clonePidfdPending reports whether the syscall clone(CLONE_PIDFD) prober
// holds an unreaped probe child. Provided by syscall.
//
//go:linkname clonePidfdPending
func clonePidfdPending() bool

// cloneProbeError marks a checkPidfd failure from the clone stage of the
// probe: either the clone itself or the reaping of the probe child.
type cloneProbeError struct{ err error }

func (e cloneProbeError) Error() string { return "clone: " + e.err.Error() }

func (e cloneProbeError) Unwrap() error { return e.err }

// isTransientCloneFailure reports whether err is a transient failure from
// the clone stage of the capability probe: a cloneProbeError whose cause
// is not a permanent lack of support.
func isTransientCloneFailure(err error) bool {
	if err == nil || isPidfdUnsupported(err) {
		return false
	}
	var ce cloneProbeError
	return errors.As(err, &ce)
}

// Provided by runtime.
//
//go:linkname ignoreSIGSYS
func ignoreSIGSYS()

//go:linkname restoreSIGSYS
func restoreSIGSYS()
