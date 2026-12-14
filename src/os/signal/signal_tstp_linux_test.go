// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license in the LICENSE file.

package signal

import (
	"fmt"
	"internal/testenv"
	"os"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// Linux MIPS has 128 kernel signals and distinct SIG_BLOCK and SIG_SETMASK.
func kernelSignalABI(arch string) (size, block, setmask uintptr) {
	switch arch {
	case "mips", "mipsle", "mips64", "mips64le":
		return 16, 1, 3
	}
	return 8, 0, 2
}

// The child inherits this mask on every thread. A pending stop must reach
// the second registration, not run between the unmask and the install.
func sigtstpReregBlocked(t *testing.T) {
	t.Helper()
	t.Run("reregblocked", func(t *testing.T) {
		t.Parallel()
		c, err := startBlockedSigtstpChild(t)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.WaitText("ready"); err != nil {
			t.Fatal(err)
		}
		if err := c.Signal(syscall.SIGTSTP); err != nil {
			t.Fatal(err)
		}
		if err := c.CloseInput(); err != nil {
			t.Fatal(err)
		}
		if err := c.Finish(sigtstpReceived); err != nil {
			t.Fatal(err)
		}
	})
}

func startBlockedSigtstpChild(t *testing.T) (*testenv.JobControlChild, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	size, block, setmask := kernelSignalABI(runtime.GOARCH)
	var set, old [16 / unsafe.Sizeof(uintptr(0))]uintptr
	set[0] = 1 << (syscall.SIGTSTP - 1)
	_, _, errno := syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, block,
		uintptr(unsafe.Pointer(&set)), uintptr(unsafe.Pointer(&old)), size, 0, 0)
	if errno != 0 {
		return nil, errno
	}
	c, err := startSigtstpChild(t, "reregblocked")
	_, _, errno = syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, setmask,
		uintptr(unsafe.Pointer(&old)), 0, size, 0, 0)
	if errno != 0 {
		return nil, fmt.Errorf("restore signal mask: %w", errno)
	}
	return c, err
}

// kernelSigaction matches rt_sigaction on the architectures below.
type kernelSigaction struct {
	handler  uintptr
	flags    uint64
	restorer uintptr
	mask     uint64
}

func rtSigaction(sig syscall.Signal, act, old *kernelSigaction) error {
	size, _, _ := kernelSignalABI(runtime.GOARCH)
	_, _, errno := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig),
		uintptr(unsafe.Pointer(act)), uintptr(unsafe.Pointer(old)), size, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func foreignDummyHandler() {}

func sigtstpForeignCases(t *testing.T) {
	t.Helper()
	switch runtime.GOARCH {
	case "amd64", "arm64", "ppc64", "ppc64le", "s390x":
	default:
		return
	}
	for _, mode := range []string{"foreignpreserve", "ttin", "ttou", "cont", "foreignreplace"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c, err := startSigtstpChild(t, mode)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Finish(sigtstpDone); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Check the actual kernel action, not just lack of a stop: SIGCONT and an
// installed handler that swallows a signal would otherwise look the same.
func sigtstpPlatformChild(mode string) bool {
	var sig syscall.Signal
	switch mode {
	case "foreignpreserve", "foreignreplace":
		sig = syscall.SIGTSTP
	case "ttin":
		sig = syscall.SIGTTIN
	case "ttou":
		sig = syscall.SIGTTOU
	case "cont":
		sig = syscall.SIGCONT
	default:
		return false
	}
	const saRestorer = 0x04000000
	const saNodefer = 0x40000000
	const saResethand = 0x80000000
	want := kernelSigaction{
		handler: reflect.ValueOf(foreignDummyHandler).Pointer(),
		flags:   saResethand | saNodefer,
		mask:    1<<(syscall.SIGUSR1-1) | 1<<(syscall.SIGUSR2-1),
	}
	read := func() kernelSigaction {
		var act kernelSigaction
		if err := rtSigaction(sig, nil, &act); err != nil {
			panic(err)
		}
		act.flags &^= saRestorer
		act.restorer = 0
		return act
	}
	check := func(stage string) {
		if got := read(); got != want {
			fmt.Fprintf(os.Stderr, "%s: %v action %#v, want %#v\n", stage, sig, got, want)
			os.Exit(1)
		}
	}
	c := make(chan os.Signal, 1)
	if mode == "foreignreplace" {
		Notify(c, sig)
	}
	if err := rtSigaction(sig, &want, nil); err != nil {
		panic(err)
	}
	check("after installing foreign action")
	if mode == "foreignreplace" {
		Stop(c)
		check("after competing replacement and Stop")
	}
	Notify(c, sig)
	if read().handler == want.handler {
		fmt.Fprintf(os.Stderr, "Notify did not claim %v\n", sig)
		os.Exit(1)
	}
	Stop(c)
	check("after Notify and Stop")
	fmt.Println(sigtstpDone)
	return true
}
