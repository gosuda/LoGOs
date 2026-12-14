// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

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
//   - A terminal cache hit never re-runs the probe. If the syscall prober
//     holds an unreaped probe child (see pendingReap), checkSlow drains it
//     through drainPending under mu instead, so that child is never stranded
//     by the cached result. A drain failure preserves the terminal result.
//   - A cold cache drains a pending probe child before probing. A drain
//     failure is returned uncached without probing, so a later call retries.
type pidfdCache struct {
	state atomic.Uint32
	mu    sync.Mutex
	err   error
	// pendingReap reports whether the syscall clone(CLONE_PIDFD)
	// prober holds an unreaped probe child. It defaults to nil,
	// meaning none; the process-wide cache wires it to the real
	// syscall prober. Tests set it to inject that condition.
	pendingReap func() bool
	// drainPending reaps an unreaped syscall probe child without
	// probing again. It defaults to nil; the process-wide cache
	// wires it to the real syscall drainer. Tests set it to inject
	// that behavior.
	drainPending func() error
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

	terminal := pidfdState(c.state.Load()) != pidfdUnknown
	if c.hasPendingReap() {
		if err := c.drainPending(); err != nil && !terminal {
			return cloneProbeError{err}
		}
	}
	if terminal {
		return c.err
	}

	err := probe()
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

var pidfdSupport = pidfdCache{pendingReap: clonePidfdPending, drainPending: drainClonePidfd}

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

// clonePidfdPending reports whether the syscall clone(CLONE_PIDFD) prober
// holds an unreaped probe child. Provided by syscall.
//
//go:linkname clonePidfdPending
func clonePidfdPending() bool

// drainClonePidfd reaps a probe child held by the syscall
// clone(CLONE_PIDFD) prober, without probing again. Provided by syscall.
//
//go:linkname drainClonePidfd
func drainClonePidfd() error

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
