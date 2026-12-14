// Copyright 2011 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package syscall

import (
	errpkg "errors"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

const maxClonePidfdEINTRRetries = 16

type unsupportedError string

func (e unsupportedError) Error() string        { return string(e) }
func (e unsupportedError) Is(target error) bool { return target == errpkg.ErrUnsupported }

// errClonePidfdUnsupported is returned when the kernel accepted CLONE_PIDFD
// but did not place a pidfd in the parent.
const errClonePidfdUnsupported = unsupportedError("clone(CLONE_PIDFD) failed to return pidfd")

// clonePidfdProber runs the clone(CLONE_PIDFD) capability probe and owns the
// child it clones. When the wait on the pidfd fails, the child is reaped by
// pid; if that reaping fails, the pid is recorded and no further child is
// cloned until it has been reaped.
type clonePidfdProber struct {
	mu sync.Mutex
	// unresolvedPID is written under mu and read lock-free by pending.
	unresolvedPID atomic.Int64
}

var defaultClonePidfdProber clonePidfdProber

// pending reports whether the prober holds an unreaped probe child.
func (p *clonePidfdProber) pending() bool {
	return p.unresolvedPID.Load() != 0
}

// clonePidfdPending reports whether the prober holds an unreaped probe
// child. The os capability cache consults it so a terminal cache hit
// never strands that child.
//
//go:linkname os_clonePidfdPending os.clonePidfdPending
func os_clonePidfdPending() bool {
	return defaultClonePidfdProber.pending()
}

// drainLocked reaps the pending probe child, if any. The caller must hold
// mu. It allocates no descriptor and clones no child: on a non-ECHILD reap
// error the pid stays pending, and it is cleared only after a successful
// reap (ECHILD, already gone, counts as success via reapWithRetry).
func (p *clonePidfdProber) drainLocked(wait4Fn func(int) error) error {
	pid := p.unresolvedPID.Load()
	if pid == 0 {
		return nil
	}
	if err := reapWithRetry(wait4Fn, int(pid)); err != nil {
		return err
	}
	p.unresolvedPID.Store(0)
	return nil
}

// drain reaps the pending probe child, if any, so a caller that will not
// retry check (for example a terminal capability-cache hit) never strands
// that child.
func (p *clonePidfdProber) drain(wait4Fn func(int) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.drainLocked(wait4Fn)
}

// drainClonePidfd reaps any unreaped clone probe child without allocating
// a descriptor or cloning a new child.
//
//go:linkname os_drainClonePidfd os.drainClonePidfd
func os_drainClonePidfd() error {
	return defaultClonePidfdProber.drain(wait4CloneChild)
}

// checkClonePidfd verifies that clone(CLONE_PIDFD) works by actually doing a
// clone.
//
//go:linkname os_checkClonePidfd os.checkClonePidfd
func os_checkClonePidfd() error {
	return defaultClonePidfdProber.check(doCheckClonePidfd, waitidClonePidfd, wait4CloneChild, Close)
}

func (p *clonePidfdProber) check(
	cloneFn func(pidfd *int32) (uintptr, Errno),
	waitidFn func(pidfd int32) Errno,
	wait4Fn func(pid int) error,
	closeFn func(fd int) error,
) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.drainLocked(wait4Fn); err != nil {
		return err
	}

	pidfd := int32(-1)
	var pid uintptr
	var errno Errno
	for range maxClonePidfdEINTRRetries {
		pid, errno = cloneFn(&pidfd)
		if errno != EINTR {
			break
		}
	}
	if errno != 0 {
		return errno
	}

	if pidfd == -1 {
		// Bad: CLONE_PIDFD failed to provide a pidfd. Reap the process
		// before returning.
		if err := reapWithRetry(wait4Fn, int(pid)); err != nil {
			p.unresolvedPID.Store(int64(pid))
			return err
		}
		return errClonePidfdUnsupported
	}

	defer closeFn(int(pidfd))

	for range maxClonePidfdEINTRRetries {
		errno = waitidFn(pidfd)
		if errno != EINTR {
			break
		}
	}
	if errno != 0 {
		// The wait on the pidfd failed. The child may still be running, so
		// reap it by pid to avoid leaving a zombie behind.
		if reapErr := reapWithRetry(wait4Fn, int(pid)); reapErr != nil {
			p.unresolvedPID.Store(int64(pid))
		}
		return errno
	}

	return nil
}

// reapWithRetry waits for the clone probe child pid, retrying EINTR a
// bounded number of times. ECHILD means the child is already gone.
func reapWithRetry(wait4Fn func(pid int) error, pid int) error {
	var err error
	for range maxClonePidfdEINTRRetries {
		err = wait4Fn(pid)
		if err != EINTR {
			break
		}
	}
	if err == ECHILD {
		return nil
	}
	return err
}

// waitidClonePidfd waits for the clone probe child referred to by pidfd.
func waitidClonePidfd(pidfd int32) Errno {
	// TODO(roland): this is necessary to prevent valgrind from complaining
	// about passing 0x0 to waitid, which is doesn't like. This is clearly not
	// ideal. The structures are copied (mostly) verbatim from syscall/unix,
	// which we obviously cannot import because of an import loop.
	const is64bit = ^uint(0) >> 63 // 0 for 32-bit hosts, 1 for 64-bit ones.
	type sigInfo struct {
		Signo int32
		_     struct {
			Errno int32
			Code  int32
		} // Two int32 fields, swapped on MIPS.
		_ [is64bit]int32 // Extra padding for 64-bit hosts only.

		// End of common part. Beginning of signal-specific part.

		Pid    int32
		Uid    uint32
		Status int32

		// Pad to 128 bytes.
		_ [128 - (6+is64bit)*4]byte
	}
	const _P_PIDFD = 3
	var info sigInfo
	_, _, errno := Syscall6(SYS_WAITID, _P_PIDFD, uintptr(pidfd), uintptr(unsafe.Pointer(&info)), WEXITED|WCLONE, 0, 0)
	return errno
}

// wait4CloneChild reaps the clone probe child pid.
func wait4CloneChild(pid int) error {
	var status WaitStatus
	// WCLONE is an untyped constant that sets bit 31, so it cannot convert
	// directly to int on 32-bit GOARCHes. Convert through uint first.
	flags := uint(WCLONE)
	_, err := Wait4(pid, &status, int(flags), nil)
	return err
}

// doCheckClonePidfd implements the actual clone call of os_checkClonePidfd and
// child execution. This is a separate function so we can separate the child's
// and parent's stack frames if we're using vfork.
//
// This is go:noinline because the point is to keep the stack frames of this
// and os_checkClonePidfd separate.
//
//go:noinline
func doCheckClonePidfd(pidfd *int32) (pid uintptr, errno Errno) {
	flags := uintptr(CLONE_VFORK | CLONE_VM | CLONE_PIDFD)
	if runtime.GOARCH == "s390x" {
		// On Linux/s390, the first two arguments of clone(2) are swapped.
		pid, errno = rawVforkSyscall(SYS_CLONE, 0, flags, uintptr(unsafe.Pointer(pidfd)))
	} else {
		pid, errno = rawVforkSyscall(SYS_CLONE, flags, 0, uintptr(unsafe.Pointer(pidfd)))
	}
	if errno != 0 || pid != 0 {
		// If we're in the parent, we must return immediately
		// so we're not in the same stack frame as the child.
		// This can at most use the return PC, which the child
		// will not modify, and the results of
		// rawVforkSyscall, which must have been written after
		// the child was replaced.
		return
	}

	for {
		RawSyscall(SYS_EXIT_GROUP, 0, 0, 0)
	}
}
