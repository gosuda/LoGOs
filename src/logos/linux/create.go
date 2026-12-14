// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"syscall"
	"unsafe"
)

// EventfdFlags is a bit set for [Eventfd]. The kernel validates the bits.
type EventfdFlags uint32

const (
	EventfdNonblock  EventfdFlags = syscall.O_NONBLOCK // Nonblocking reads and writes.
	EventfdSemaphore EventfdFlags = 1                  // Reads decrement the counter by one.
)

// MemfdFlags is a bit set for [MemfdCreate]. The kernel validates the bits.
type MemfdFlags uint32

// MemfdAllowSealing permits seals on the file.
const MemfdAllowSealing MemfdFlags = 2

// PidfdFlags is a bit set for [PidfdOpen]. The kernel validates the bits.
type PidfdFlags uint32

// PidfdNonblock makes waits on the descriptor nonblocking.
const PidfdNonblock PidfdFlags = syscall.O_NONBLOCK

const (
	mfdCloexec   = 1
	sysPidfdOpen = 434
)

// Eventfd creates an event counter with the given initial value. The
// creating call sets close-on-exec.
func Eventfd(initval uint32, flags EventfdFlags) (FD, error) {
	return created(syscall.Syscall6(syscall.SYS_EVENTFD2, uintptr(initval), uintptr(flags|syscall.O_CLOEXEC), 0, 0, 0, 0))
}

// MemfdCreate creates an anonymous memory file with the given name. The
// creating call sets close-on-exec. A name that holds a NUL byte yields an
// *[ArgError].
func MemfdCreate(name string, flags MemfdFlags) (FD, error) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return FD{}, &ArgError{Op: "MemfdCreate", Arg: "name"}
	}
	return created(syscall.Syscall6(sysMemfdCreate, uintptr(unsafe.Pointer(p)), uintptr(flags|mfdCloexec), 0, 0, 0, 0))
}

// PidfdOpen opens a process descriptor for pid. The kernel sets
// close-on-exec. A pid outside the signed 32-bit range yields an
// *[ArgError].
func PidfdOpen(pid int, flags PidfdFlags) (FD, error) {
	if int(int32(pid)) != pid {
		return FD{}, &ArgError{Op: "PidfdOpen", Arg: "pid"}
	}
	return created(syscall.Syscall6(sysPidfdOpen, uintptr(pid), uintptr(flags), 0, 0, 0, 0))
}

// created returns an FD for the descriptor that a creating call returned,
// or the call's error.
func created(r, _ uintptr, errno syscall.Errno) (FD, error) {
	if errno != 0 {
		return FD{}, errno
	}
	return FD{n: uint32(r) + 1}, nil
}
