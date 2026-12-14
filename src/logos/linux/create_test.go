// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func rawCreateResult(r uintptr, errno syscall.Errno) (syscall.Errno, error) {
	if errno != 0 {
		return errno, nil
	}
	if err := syscall.Close(int(r)); err != nil {
		return 0, fmt.Errorf("closing raw probe descriptor %d: %w", r, err)
	}
	return 0, nil
}

func rawCreateErrno(nr uint64, arg0, arg1 uintptr) (syscall.Errno, error) {
	r, _, errno := syscall.Syscall6(uintptr(nr), arg0, arg1, 0, 0, 0, 0)
	return rawCreateResult(r, errno)
}

func rawMemfdErrno(name string, flags uint64) (syscall.Errno, error) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return 0, fmt.Errorf("raw memfd probe name %q: %w", name, err)
	}
	r, _, errno := syscall.Syscall6(uintptr(sysMemfdCreate), uintptr(unsafe.Pointer(p)), uintptr(flags), 0, 0, 0, 0)
	return rawCreateResult(r, errno)
}

func probeMemfd(t *testing.T, name string, flags uint64) syscall.Errno {
	t.Helper()
	errno, err := rawMemfdErrno(name, flags)
	if err != nil {
		t.Fatal(err)
	}
	return errno
}

func probePidfd(t *testing.T, pid int, flags uint64) syscall.Errno {
	t.Helper()
	errno, err := rawCreateErrno(sysPidfdOpen, uintptr(pid), uintptr(flags))
	if err != nil {
		t.Fatal(err)
	}
	return errno
}

// TestCreateTrace reads the creating call of each case: one entry with the
// flags and the close-on-exec bit, no fcntl, and a result that equals the
// kernel's return value. A refused argument enters no call.
func TestCreateTrace(t *testing.T) {
	const anyArg = ^uint64(0)
	for _, tc := range []struct {
		name       string
		nr         uint64 // 0 when the case must not enter the kernel
		arg0, arg1 uint64
		errno      syscall.Errno
		argError   string
		raw        func(*testing.T) syscall.Errno
	}{
		{"eventfd", syscall.SYS_EVENTFD2, 7, 0x800 | 1 | syscall.O_CLOEXEC, 0, "", nil},
		{"eventfd-flags", syscall.SYS_EVENTFD2, 0, 1<<30 | syscall.O_CLOEXEC, syscall.EINVAL, "", nil},
		{"memfd", sysMemfdCreate, anyArg, 2 | 1, 0, "", func(t *testing.T) syscall.Errno { return probeMemfd(t, "logos", 2|1) }},
		{"memfd-long", sysMemfdCreate, anyArg, 1, syscall.EINVAL, "", func(t *testing.T) syscall.Errno { return probeMemfd(t, strings.Repeat("x", 250), 1) }},
		{"memfd-nul", 0, 0, 0, 0, "ArgError MemfdCreate name", nil},
		{"pidfd", sysPidfdOpen, anyArg, 0x800, 0, "", func(t *testing.T) syscall.Errno { return probePidfd(t, os.Getpid(), 0x800) }},
		{"pidfd-none", sysPidfdOpen, noPid, 0, syscall.ESRCH, "", func(t *testing.T) syscall.Errno { return probePidfd(t, noPid, 0) }},
		{"pidfd-range", 0, 0, 0, 0, "ArgError PidfdOpen pid", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, n, errText := traceCase(t, tc.name)
			if tc.nr == 0 {
				if len(calls) != 0 || n != -1 || errText != tc.argError {
					t.Fatalf("calls %v, result %d, %s; want no call, none, %s", calls, n, errText, tc.argError)
				}
				return
			}
			if len(calls) != 1 {
				t.Fatalf("calls %v, want one", calls)
			}
			c := calls[0]
			if c.nr != tc.nr || tc.arg0 != anyArg && c.args[0] != tc.arg0 || c.args[1] != tc.arg1 {
				t.Fatalf("call %d%v, want %d with arguments %#x, %#x", c.nr, c.args, tc.nr, tc.arg0, tc.arg1)
			}
			wantErrno := tc.errno
			if tc.raw != nil {
				switch kerr := tc.raw(t); {
				case kerr == syscall.ENOSYS:
					wantErrno = syscall.ENOSYS
				case tc.nr == sysPidfdOpen && tc.arg1 == syscall.O_NONBLOCK && kerr == syscall.EINVAL:
					wantErrno = syscall.EINVAL
				case kerr != tc.errno:
					t.Fatalf("raw %s probe: errno %d; want %d, ENOSYS, or EINVAL before PIDFD_NONBLOCK", tc.name, int(kerr), int(tc.errno))
				}
			}
			wantRet, wantN, wantErr := int64(n), n, "nil"
			if wantErrno != 0 {
				wantRet, wantN, wantErr = -int64(wantErrno), -1, fmt.Sprintf("errno %d", int(wantErrno))
			}
			if c.ret != wantRet || n != wantN || errText != wantErr {
				t.Fatalf("kernel returned %d, result %d, %s; want %d, %s", c.ret, n, errText, wantN, wantErr)
			}
		})
	}
}

// TestCreate checks close-on-exec and the kind of each new descriptor.
func TestCreate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		create func() (FD, error)
		link   string
		raw    func(*testing.T) syscall.Errno
	}{
		{"Eventfd", func() (FD, error) { return Eventfd(0, 0) }, "anon_inode:[eventfd]", nil},
		{"MemfdCreate", func() (FD, error) { return MemfdCreate("logos-create", 0) }, "/memfd:logos-create (deleted)", func(t *testing.T) syscall.Errno { return probeMemfd(t, "logos-create", mfdCloexec) }},
		{"PidfdOpen", func() (FD, error) { return PidfdOpen(os.Getpid(), 0) }, "anon_inode:[pidfd]", func(t *testing.T) syscall.Errno { return probePidfd(t, os.Getpid(), 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.raw != nil {
				kerr := tc.raw(t)
				if kerr == syscall.ENOSYS {
					fd, err := tc.create()
					if err != syscall.ENOSYS || fd.Valid() {
						t.Fatalf("kernel lacks %s (raw probe ENOSYS): valid %t, %v; want none, ENOSYS", tc.name, fd.Valid(), err)
					}
					return
				}
				if kerr != 0 {
					t.Fatalf("raw %s probe: errno %d; want success or ENOSYS", tc.name, int(kerr))
				}
			}
			fd, err := tc.create()
			if err != nil {
				t.Fatal(err)
			}
			defer Close(&fd)
			flags, err := fdFlags(fd.Int())
			link, lerr := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd.Int()))
			if err != nil || flags&syscall.FD_CLOEXEC == 0 || lerr != nil || link != tc.link {
				t.Fatalf("descriptor %d: flags %#x, %v; link %q, %v; want close-on-exec, %q", fd.Int(), flags, err, link, lerr, tc.link)
			}
		})
	}
}

// TestPidfdOpenReaped opens a process descriptor for a reaped child.
func TestPidfdOpenReaped(t *testing.T) {
	c := startChild(t, "0")
	pid := c.Process.Pid
	if code := c.status(t).ExitStatus(); code != 0 {
		t.Fatalf("child exit %d", code)
	}
	want := syscall.ESRCH
	if kerr := probePidfd(t, pid, 0); kerr == syscall.ENOSYS {
		want = syscall.ENOSYS
	} else if kerr != syscall.ESRCH {
		t.Fatalf("raw pidfd_open of reaped child %d: errno %d; want ESRCH or ENOSYS", pid, int(kerr))
	}
	fd, err := PidfdOpen(pid, 0)
	if err != want || fd.Valid() {
		t.Fatalf("PidfdOpen of a reaped child: valid %t, %v; want none, %v", fd.Valid(), err, want)
	}
}

const checkMode = "fdcheck "

// TestCreateExec creates one descriptor of each kind in a child, which then
// replaces its image. The new image reports for each number whether the
// descriptor survived, the number is closed, or another object took it.
func TestCreateExec(t *testing.T) {
	want := []string{"closed"}
	if kerr := probeMemfd(t, "logos-exec", mfdCloexec); kerr == 0 {
		want = append(want, "closed")
	} else if kerr != syscall.ENOSYS {
		t.Fatalf("raw memfd_create probe: errno %d; want success or ENOSYS", int(kerr))
	}
	if kerr := probePidfd(t, os.Getpid(), 0); kerr == 0 {
		want = append(want, "closed")
	} else if kerr != syscall.ENOSYS {
		t.Fatalf("raw pidfd_open probe: errno %d; want success or ENOSYS", int(kerr))
	}
	expected := strings.Join(want, " ") + "\n"
	c := startChild(t, "exec")
	if err := c.finish(); err != nil || c.output.String() != expected {
		t.Fatalf("exec child: %v, output %q; want %q", err, c.output.String(), expected)
	}
}

// execDescriptors creates the descriptors and executes the test binary
// again with their numbers and identities. It runs in a helper child.
func execDescriptors() {
	var spec []string
	add := func(n int) {
		var st syscall.Stat_t
		if syscall.Fstat(n, &st) != nil {
			os.Exit(3)
		}
		spec = append(spec, fmt.Sprintf("%d:%d:%d", n, st.Dev, st.Ino))
	}
	eventFD, err := Eventfd(0, 0)
	if err != nil {
		os.Exit(3)
	}
	add(eventFD.Int())
	memFD, err := MemfdCreate("logos-exec", 0)
	switch err {
	case nil:
		add(memFD.Int())
	case syscall.ENOSYS:
	default:
		os.Exit(3)
	}
	pidFD, err := PidfdOpen(os.Getpid(), 0)
	switch err {
	case nil:
		add(pidFD.Int())
	case syscall.ENOSYS:
	default:
		os.Exit(3)
	}
	syscall.Exec(os.Args[0], []string{os.Args[0], "-test.run=^$"}, []string{helperEnv + "=" + checkMode + strings.Join(spec, " ")})
	os.Exit(4)
}

// checkDescriptors prints closed, survived or reused for each
// number:device:inode in spec.
func checkDescriptors(spec string) {
	var report []string
	for _, item := range strings.Fields(spec) {
		var n int
		var dev, ino uint64
		if _, err := fmt.Sscanf(item, "%d:%d:%d", &n, &dev, &ino); err != nil {
			os.Exit(5)
		}
		var st syscall.Stat_t
		switch err := syscall.Fstat(n, &st); {
		case err == syscall.EBADF:
			report = append(report, "closed")
		case err != nil:
			report = append(report, err.Error())
		case st.Dev == dev && st.Ino == ino:
			report = append(report, "survived")
		default:
			report = append(report, "reused")
		}
	}
	fmt.Println(strings.Join(report, " "))
}
