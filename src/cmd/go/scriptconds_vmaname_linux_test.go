// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"syscall"
	"unsafe"
)

// kernelNamesAnonMappings asks the kernel itself, not the Go runtime,
// whether prctl(PR_SET_VMA, PR_SET_VMA_ANON_NAME) names an anonymous
// mapping. A kernel built without CONFIG_ANON_VMA_NAME, or older than
// Linux 5.17, answers EINVAL; any other failure is an error.
func kernelNamesAnonMappings() (bool, error) {
	const prSetVMA, prSetVMAAnonName = 0x53564d41, 0
	page := syscall.Getpagesize()
	mem, err := syscall.Mmap(-1, 0, page, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		return false, err
	}
	defer syscall.Munmap(mem)
	name := []byte("cmd-go-probe\x00")
	_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetVMA, prSetVMAAnonName, uintptr(unsafe.Pointer(&mem[0])), uintptr(page), uintptr(unsafe.Pointer(&name[0])), 0)
	switch errno {
	case 0:
		return true, nil
	case syscall.EINVAL:
		return false, nil
	}
	return false, errno
}
