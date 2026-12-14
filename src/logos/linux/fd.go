// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import "syscall"

// An FD owns one open file descriptor or holds none. The zero FD holds
// none. Close, Release and Move take a pointer and leave it holding none.
//
// Do not copy an FD: a copy owns the same descriptor, and closing both
// closes a number that may already belong to someone else. go vet reports
// assignment from an FD variable, an FD parameter, return of an FD
// variable and a range value of type FD; it does not report every copy.
type FD struct {
	_ noCopy
	n uint32 // 0 for none, otherwise the descriptor plus one
}

// noCopy makes go vet report copies of a struct that contains it.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

// Own returns an FD that owns descriptor n. The caller must own n and must
// not use it after the call, except through the FD. A number lent by
// another owner, such as the result of [os.File.Fd] or of [FD.Int], must
// not be owned. n outside 0 to 2147483647 yields an *[ArgError].
func Own(n int) (FD, error) {
	if n < 0 || n > 1<<31-1 {
		return FD{}, &ArgError{Op: "Own", Arg: "n"}
	}
	return FD{n: uint32(n) + 1}, nil
}

// Close closes the descriptor of fd once and leaves fd holding none, even
// when close fails: the kernel releases the number whatever close returns,
// so never close it again. Close of an FD that holds none returns nil.
func Close(fd *FD) error {
	if fd.n == 0 {
		return nil
	}
	n := int(fd.n - 1)
	fd.n = 0
	return syscall.Close(n)
}

// Release returns the descriptor of fd and leaves fd holding none; the
// descriptor stays open. The caller owns the result, for example as
// os.NewFile(uintptr(linux.Release(&fd)), name). Release panics if fd
// holds none.
func Release(fd *FD) int {
	n := fd.Int()
	fd.n = 0
	return n
}

// Move returns an FD that owns the descriptor of src and leaves src holding
// none. If src holds none, the result holds none.
func Move(src *FD) FD {
	n := src.n
	src.n = 0
	return FD{n: n}
}

// Int returns the descriptor of fd. The result is a loan: it is valid only
// while fd owns the descriptor. Int panics if fd holds none.
func (fd *FD) Int() int {
	if fd.n == 0 {
		panic("linux: FD holds no descriptor")
	}
	return int(fd.n - 1)
}

// Valid reports whether fd owns a descriptor.
func (fd *FD) Valid() bool { return fd.n != 0 }
