// Copyright 2020 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package os

import (
	"internal/syscall/unix"
	"syscall"
)

var (
	PollCopyFileRangeP           = &pollCopyFileRange
	PollSpliceFile               = &pollSplice
	GetPollFDAndNetwork          = getPollFDAndNetwork
	CheckPidfdOnce               = checkPidfdOnce
	IsPidfdUnsupported           = isPidfdUnsupported
	EnsurePidfd                  = ensurePidfd
	GetPidfd                     = getPidfd
	ShouldRetryWithoutPidfd      = shouldRetryWithoutPidfd
	ShouldRetryStartWithoutPidfd = shouldRetryStartWithoutPidfd
	ExplicitClonePidfd           = explicitClonePidfd
	IsTransientCloneFailure      = isTransientCloneFailure
)

const (
	StatusDone           = statusDone
	MaxPidfdEINTRRetries = maxPidfdEINTRRetries
	PidfdNone            = pidfdNone
	PidfdOwned           = pidfdOwned
	PidfdDup             = pidfdDup
	PidfdNotCreated      = pidfdNotCreated
)

func (p *Process) Status() processStatus {
	return processStatus(p.state.Load())
}

type PidfdCache = pidfdCache

type PidfdMode = pidfdMode

type CloneProbeError = cloneProbeError

func (c *PidfdCache) Check(probe func() error) error {
	return c.check(probe)
}

// SetPendingReap installs the test-only reporter for unreaped syscall
// probe children. A nil reporter means none are pending.
func (c *PidfdCache) SetPendingReap(fn func() bool) {
	c.pendingReap = fn
}

func CheckPidfdWith(
	openFn func(pid, flags int) (uintptr, error),
	waitidFn func(idType, id int, info *unix.SiginfoChild, options int, rusage *syscall.Rusage) error,
	sendSigFn func(pidfd uintptr, s syscall.Signal) error,
	closeFn func(fd int) error,
	cloneFn func() error,
) error {
	return checkPidfdWith(pidfdProbeOps{
		open:       openFn,
		waitid:     waitidFn,
		sendSignal: sendSigFn,
		close:      closeFn,
		checkClone: cloneFn,
	})
}
