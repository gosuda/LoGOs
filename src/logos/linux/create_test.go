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
)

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
	}{
		{"eventfd", syscall.SYS_EVENTFD2, 7, 0x800 | 1 | syscall.O_CLOEXEC, 0, ""},
		{"eventfd-flags", syscall.SYS_EVENTFD2, 0, 1<<30 | syscall.O_CLOEXEC, syscall.EINVAL, ""},
		{"memfd", sysMemfdCreate, anyArg, 2 | 1, 0, ""},
		{"memfd-long", sysMemfdCreate, anyArg, 1, syscall.EINVAL, ""},
		{"memfd-nul", 0, 0, 0, 0, "ArgError MemfdCreate name"},
		{"pidfd", sysPidfdOpen, anyArg, 0x800, 0, ""},
		{"pidfd-none", sysPidfdOpen, noPid, 0, syscall.ESRCH, ""},
		{"pidfd-range", 0, 0, 0, 0, "ArgError PidfdOpen pid"},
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
			wantRet, wantN, wantErr := int64(n), n, "nil"
			if tc.errno != 0 {
				wantRet, wantN, wantErr = -int64(tc.errno), -1, fmt.Sprintf("errno %d", int(tc.errno))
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
	}{
		{"Eventfd", func() (FD, error) { return Eventfd(0, 0) }, "anon_inode:[eventfd]"},
		{"MemfdCreate", func() (FD, error) { return MemfdCreate("logos-create", 0) }, "/memfd:logos-create (deleted)"},
		{"PidfdOpen", func() (FD, error) { return PidfdOpen(os.Getpid(), 0) }, "anon_inode:[pidfd]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
	fd, err := PidfdOpen(pid, 0)
	if err != syscall.ESRCH || fd.Valid() {
		t.Fatalf("PidfdOpen of a reaped child: valid %t, %v; want none, ESRCH", fd.Valid(), err)
	}
}

const checkMode = "fdcheck "

// TestCreateExec creates one descriptor of each kind in a child, which then
// replaces its image. The new image reports for each number whether the
// descriptor survived, the number is closed, or another object took it.
func TestCreateExec(t *testing.T) {
	c := startChild(t, "exec")
	if err := c.finish(); err != nil || c.output.String() != "closed closed closed\n" {
		t.Fatalf("exec child: %v, output %q; want three closed", err, c.output.String())
	}
}

// execDescriptors creates the descriptors and executes the test binary
// again with their numbers and identities. It runs in a helper child.
func execDescriptors() {
	var fds [3]FD
	var errs [3]error
	fds[0], errs[0] = Eventfd(0, 0)
	fds[1], errs[1] = MemfdCreate("logos-exec", 0)
	fds[2], errs[2] = PidfdOpen(os.Getpid(), 0)
	var spec []string
	for i := range fds {
		var st syscall.Stat_t
		if errs[i] != nil || syscall.Fstat(fds[i].Int(), &st) != nil {
			os.Exit(3)
		}
		spec = append(spec, fmt.Sprintf("%d:%d:%d", fds[i].Int(), st.Dev, st.Ino))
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
