// Copyright 2018 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syscall

import (
	"unsafe"
)

var (
	RawSyscallNoError = rawSyscallNoError
	ForceClone3       = &forceClone3
	Prlimit           = prlimit
)

const (
	Sys_GETEUID = sys_GETEUID
)

func Tcgetpgrp(fd int) (pgid int32, err error) {
	_, _, errno := Syscall6(SYS_IOCTL, uintptr(fd), uintptr(TIOCGPGRP), uintptr(unsafe.Pointer(&pgid)), 0, 0, 0)
	if errno != 0 {
		return -1, errno
	}
	return pgid, nil
}

func Tcsetpgrp(fd int, pgid int32) (err error) {
	_, _, errno := Syscall6(SYS_IOCTL, uintptr(fd), uintptr(TIOCSPGRP), uintptr(unsafe.Pointer(&pgid)), 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

const MaxClonePidfdEINTRRetries = maxClonePidfdEINTRRetries

type ClonePidfdProber = clonePidfdProber

func (p *ClonePidfdProber) CheckWith(
	cloneFn func(pidfd *int32) (uintptr, Errno),
	waitidFn func(pidfd int32) Errno,
	wait4Fn func(pid int) error,
	closeFn func(fd int) error,
) error {
	return p.check(cloneFn, waitidFn, wait4Fn, closeFn)
}

// DrainWith runs the prober's drain of its unresolved probe child, if
// any, reaping it through wait4Fn. It clones nothing.
func (p *ClonePidfdProber) DrainWith(wait4Fn func(int) error) error {
	return p.drain(wait4Fn)
}

func (p *ClonePidfdProber) UnresolvedPID() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return int(p.unresolvedPID.Load())
}

var (
	DoCheckClonePidfd = doCheckClonePidfd
	WaitidClonePidfd  = waitidClonePidfd
	Wait4CloneChild   = wait4CloneChild
)
