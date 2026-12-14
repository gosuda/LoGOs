// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

// Package linux provides Linux operations missing from [syscall] on amd64
// and arm64. It does not support Android.
//
// # Waiting for a child
//
// Keep exclusive control of the child from start through the final wait.
// [WaitNoWait] leaves a status available but does not reserve it. Never race
// [Waitid] against another waiter, including [os.Process.Wait] or [os/exec.Cmd.Wait].
// After a reap the same pid can name a different child.
//
// For a child started by [os/exec.Cmd.Start], poll with
// WaitExited | WaitNoHang | WaitNoWait, then call [os/exec.Cmd.Wait] exactly
// once to reap the child and finish I/O. Do not consume its exit with Waitid.
// For a child started by [os.StartProcess], if Waitid consumes the exit,
// call [os.Process.Release] instead of waiting again. Only a call with
// [WaitExited] and without WaitNoWait that returns an exit or a death by
// signal consumes the exit. Without WaitExited, a child that has exited
// but is not reaped yields ECHILD, as a reaped child does, unless another
// process traces it: then the call waits, or with WaitNoHang returns no
// event, until the tracer detaches.
//
// # Owning descriptors
//
// An [FD] owns one descriptor until [Close] or [Release]. Keep each FD in
// one place: do not copy it, because go vet reports only some copies, and
// do not use it from two goroutines without a lock, because Close, Release
// and [Move] change it. Give [Own] only a number that you own, never a loan
// such as the result of [FD.Int] or [os.File.Fd], or a number from
// [syscall.RawConn.Control] or [os.Process.WithHandle]. Hand a descriptor
// to package os once, as os.NewFile(uintptr(linux.Release(&fd)), name);
// the [os.File] then owns it. Keep a file in [os/exec.Cmd.ExtraFiles] open
// until [os/exec.Cmd.Start] returns, then close the parent's copy.
//
// [Eventfd], [MemfdCreate] and [PidfdOpen] return an FD that owns the new
// descriptor, with close-on-exec set, and pass their flags to the kernel
// unchanged except for that bit. On error the FD holds none, and the error
// is the kernel's [syscall.Errno] or an *[ArgError].
//
// # Contract checks
//
// The package admits a new operation only for a named consumer after review
// of its effects and the kernel behavior on which it depends. These checks
// cover child observation and descriptor ownership; the last column names
// the fault each detects. A traced helper reads the system calls that a
// test names, with their arguments and results.
//
//	G1  TestBuildConstraint        an unsupported target included
//	G2  go/build TestDependencies  an extra dependency
//	G3  TestWaitErrors             a changed errno
//	G3  TestClose                  a changed close errno
//	G4  TestWaitErrors             an event returned with an error
//	G4  TestOwnRange               an FD returned with an error
//	G6  siginfo layout assertions  a moved field; the arm64 gate is
//	                               GOARCH=arm64 go vet logos/linux
//	G7  TestBlockedWait            a wait that holds the only processor
//	G8  TestClose, TestRelease     a close, dup, dup3 or fcntl call from Own,
//	                               Move, Int or Release
//	W1  review obligation          a retry, a changed option, a rusage
//	                               pointer, or a call for an ArgError
//	W3  TestDecode                 a lost core flag, stop signal or trap code
//	W4  TestInvalidEvent           an unknown code or a different pid accepted
//	W5  TestWaitErrors             a truncated pid
//	F1  TestZeroFD                 a zero FD that holds a descriptor
//	F2  TestOwnRange               a number from 0 to 2147483647 refused
//	F3  TestOwnRange               a number outside that range owned
//	F4  TestClose                  a second close, or an FD kept after a
//	                               failed close
//	F5  TestRelease                a close in Release
//	F6  TestMove                   a source left holding the number
//	F7  TestNonePanics             a result instead of a panic for none
//	F8  TestCopyDiagnostics        a copy form that go vet does not report
//	FD  TestOwnershipSequences     a lost or second owner in a sequence
//	F9  TestCreateTrace            close-on-exec missing from the creating
//	                               call, or set by a later fcntl
//	F9  TestCreate, TestCreateExec a descriptor that survives exec
//	F10 TestCreateTrace            a changed or masked flag
//	F11 TestCreateTrace            an FD that holds another number
//	F12 TestCreateTrace            a truncated pid
//	G3  TestCreateTrace            a changed errno from a creating call
//	G3  TestPidfdOpenReaped        an ESRCH lost for a reaped child
//	G4  TestCreateTrace            an FD returned with an error
//	G5  TestCreateTrace            a creating call for an ArgError
package linux
