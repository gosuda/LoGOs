// Copyright 2015 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package syscall_test

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"internal/asan"
	"internal/platform"
	"internal/syscall/unix"
	"internal/testenv"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// whoamiNEWUSER returns a command that runs "whoami" with CLONE_NEWUSER,
// mapping uid and gid 0 to the actual uid and gid of the test.
func whoamiNEWUSER(t *testing.T, uid, gid int, setgroups bool) *exec.Cmd {
	t.Helper()
	testenv.MustHaveExecPath(t, "whoami")
	cmd := testenv.Command(t, "whoami")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUSER,
		UidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: uid, Size: 1},
		},
		GidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: gid, Size: 1},
		},
		GidMappingsEnableSetgroups: setgroups,
	}
	return cmd
}

func TestCloneNEWUSERAndRemap(t *testing.T) {
	for _, setgroups := range []bool{false, true} {
		t.Run(fmt.Sprintf("setgroups=%v", setgroups), func(t *testing.T) {
			uid := os.Getuid()
			gid := os.Getgid()

			cmd := whoamiNEWUSER(t, uid, gid, setgroups)
			out, err := cmd.CombinedOutput()
			t.Logf("%v: %v", cmd, err)

			if uid != 0 && setgroups {
				t.Logf("as non-root, expected permission error due to unprivileged gid_map")
				if !os.IsPermission(err) {
					if err == nil {
						t.Skipf("unexpected success: probably old kernel without security fix?")
					}
					if testenv.SyscallIsNotSupported(err) {
						t.Skipf("skipping: CLONE_NEWUSER appears to be unsupported")
					}
					t.Fatalf("got non-permission error") // Already logged above.
				}
				return
			}

			if err != nil {
				if testenv.SyscallIsNotSupported(err) {
					// May be inside a container that disallows CLONE_NEWUSER.
					t.Skipf("skipping: CLONE_NEWUSER appears to be unsupported")
				}
				t.Fatalf("unexpected command failure; output:\n%s", out)
			}

			sout := strings.TrimSpace(string(out))
			want := "root"
			if sout != want {
				t.Fatalf("whoami = %q; want %q", out, want)
			}
		})
	}
}

func TestEmptyCredGroupsDisableSetgroups(t *testing.T) {
	cmd := whoamiNEWUSER(t, os.Getuid(), os.Getgid(), false)
	cmd.SysProcAttr.Credential = &syscall.Credential{}
	if err := cmd.Run(); err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: %v: %v", cmd, err)
		}
		t.Fatal(err)
	}
}

func TestUnshare(t *testing.T) {
	path := "/proc/net/dev"
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			t.Skip("kernel doesn't support proc filesystem")
		}
		if os.IsPermission(err) {
			t.Skip("unable to test proc filesystem due to permissions")
		}
		t.Fatal(err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	orig := strings.TrimSpace(string(b))
	if strings.Contains(orig, "lo:") && strings.Count(orig, ":") == 1 {
		// This test expects there to be at least 1 more network interface
		// in addition to the local network interface, so that it can tell
		// that unshare worked.
		t.Skip("not enough network interfaces to test unshare with")
	}

	cmd := testenv.Command(t, "cat", path)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Unshareflags: syscall.CLONE_NEWNET,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			// CLONE_NEWNET does not appear to be supported.
			t.Skipf("skipping due to permission error: %v", err)
		}
		t.Fatalf("Cmd failed with err %v, output: %s", err, out)
	}

	// Check there is only the local network interface.
	sout := strings.TrimSpace(string(out))
	if !strings.Contains(sout, "lo:") {
		t.Fatalf("Expected lo network interface to exist, got %s", sout)
	}

	origLines := strings.Split(orig, "\n")
	lines := strings.Split(sout, "\n")
	if len(lines) >= len(origLines) {
		t.Logf("%s before unshare:\n%s", path, orig)
		t.Logf("%s after unshare:\n%s", path, sout)
		t.Fatalf("Got %d lines of output, want < %d", len(lines), len(origLines))
	}
}

func TestGroupCleanup(t *testing.T) {
	testenv.MustHaveExecPath(t, "id")
	cmd := testenv.Command(t, "id")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid: 0,
			Gid: 0,
		},
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: %v: %v", cmd, err)
		}
		t.Fatalf("Cmd failed with err %v, output: %s", err, out)
	}
	strOut := strings.TrimSpace(string(out))
	t.Logf("id: %s", strOut)

	expected := "uid=0(root) gid=0(root)"
	// Just check prefix because some distros reportedly output a
	// context parameter; see https://golang.org/issue/16224.
	// Alpine does not output groups; see https://golang.org/issue/19938.
	if !strings.HasPrefix(strOut, expected) {
		t.Errorf("expected prefix: %q", expected)
	}
}

func TestGroupCleanupUserNamespace(t *testing.T) {
	testenv.MustHaveExecPath(t, "id")
	cmd := testenv.Command(t, "id")
	uid, gid := os.Getuid(), os.Getgid()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUSER,
		Credential: &syscall.Credential{
			Uid: uint32(uid),
			Gid: uint32(gid),
		},
		UidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: uid, Size: 1},
		},
		GidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: gid, Size: 1},
		},
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: %v: %v", cmd, err)
		}
		t.Fatalf("Cmd failed with err %v, output: %s", err, out)
	}
	strOut := strings.TrimSpace(string(out))
	t.Logf("id: %s", strOut)

	// As in TestGroupCleanup, just check prefix.
	// The actual groups and contexts seem to vary from one distro to the next.
	expected := "uid=0(root) gid=0(root) groups=0(root)"
	if !strings.HasPrefix(strOut, expected) {
		t.Errorf("expected prefix: %q", expected)
	}
}

// Test for https://go.dev/issue/19661: unshare fails because systemd
// has forced / to be shared
func TestUnshareMountNameSpace(t *testing.T) {
	const mountNotSupported = "mount is not supported: " // Output prefix indicating a test skip.
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		dir := flag.Args()[0]
		err := syscall.Mount("none", dir, "proc", 0, "")
		if testenv.SyscallIsNotSupported(err) {
			fmt.Print(mountNotSupported, err)
		} else if err != nil {
			fmt.Fprintf(os.Stderr, "unshare: mount %s: %v\n", dir, err)
			os.Exit(2)
		}
		os.Exit(0)
	}

	exe := testenv.Executable(t)
	d := t.TempDir()
	t.Cleanup(func() {
		// If the subprocess fails to unshare the parent directory, force-unmount it
		// so that the test can clean it up.
		if _, err := os.Stat(d); err == nil {
			syscall.Unmount(d, syscall.MNT_FORCE)
		}
	})
	cmd := testenv.Command(t, exe, "-test.run=^TestUnshareMountNameSpace$", d)
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWNS}

	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: could not start process with CLONE_NEWNS: %v", err)
		}
		t.Fatalf("unshare failed: %v\n%s", err, out)
	} else if len(out) != 0 {
		if bytes.HasPrefix(out, []byte(mountNotSupported)) {
			t.Skipf("skipping: helper process reported %s", out)
		}
		t.Fatalf("unexpected output from helper process: %s", out)
	}

	// How do we tell if the namespace was really unshared? It turns out
	// to be simple: just try to remove the directory. If it's still mounted
	// on the rm will fail with EBUSY.
	if err := os.Remove(d); err != nil {
		t.Errorf("rmdir failed on %v: %v", d, err)
	}
}

// Test for Issue 20103: unshare fails when chroot is used
func TestUnshareMountNameSpaceChroot(t *testing.T) {
	const mountNotSupported = "mount is not supported: " // Output prefix indicating a test skip.
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		dir := flag.Args()[0]
		err := syscall.Mount("none", dir, "proc", 0, "")
		if testenv.SyscallIsNotSupported(err) {
			fmt.Print(mountNotSupported, err)
		} else if err != nil {
			fmt.Fprintf(os.Stderr, "unshare: mount %s: %v\n", dir, err)
			os.Exit(2)
		}
		os.Exit(0)
	}

	d := t.TempDir()

	// Since we are doing a chroot, we need the binary there,
	// and it must be statically linked.
	testenv.MustHaveGoBuild(t)
	if platform.MustLinkExternal(runtime.GOOS, runtime.GOARCH, false) {
		t.Skipf("skipping: can't build static binary because %s/%s requires external linking", runtime.GOOS, runtime.GOARCH)
	}
	x := filepath.Join(d, "syscall.test")
	t.Cleanup(func() {
		// If the subprocess fails to unshare the parent directory, force-unmount it
		// so that the test can clean it up.
		if _, err := os.Stat(d); err == nil {
			syscall.Unmount(d, syscall.MNT_FORCE)
		}
	})

	cmd := testenv.Command(t, testenv.GoToolPath(t), "test", "-c", "-o", x, "syscall")
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0")
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", cmd, err, o)
	}

	cmd = testenv.Command(t, "/syscall.test", "-test.run=^TestUnshareMountNameSpaceChroot$", "/")
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Chroot: d, Unshareflags: syscall.CLONE_NEWNS}

	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: could not start process with CLONE_NEWNS and Chroot %q: %v", d, err)
		}
		t.Fatalf("unshare failed: %v\n%s", err, out)
	} else if len(out) != 0 {
		if bytes.HasPrefix(out, []byte(mountNotSupported)) {
			t.Skipf("skipping: helper process reported %s", out)
		}
		t.Fatalf("unexpected output from helper process: %s", out)
	}

	// How do we tell if the namespace was really unshared? It turns out
	// to be simple: just try to remove the executable. If it's still mounted
	// on, the rm will fail.
	if err := os.Remove(x); err != nil {
		t.Errorf("rm failed on %v: %v", x, err)
	}
	if err := os.Remove(d); err != nil {
		t.Errorf("rmdir failed on %v: %v", d, err)
	}
}

// Test for Issue 29789: unshare fails when uid/gid mapping is specified
func TestUnshareUidGidMapping(t *testing.T) {
	if asan.Enabled {
		t.Skip("test fails with ASAN beause the ASAN leak checker fails finding memory regions")
	}

	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		defer os.Exit(0)
		if err := syscall.Chroot(os.TempDir()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}

	if os.Getuid() == 0 {
		t.Skip("test exercises unprivileged user namespace, fails with privileges")
	}

	exe := testenv.Executable(t)
	cmd := testenv.Command(t, exe, "-test.run=^TestUnshareUidGidMapping$")
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Unshareflags:               syscall.CLONE_NEWNS | syscall.CLONE_NEWUSER,
		GidMappingsEnableSetgroups: false,
		UidMappings: []syscall.SysProcIDMap{
			{
				ContainerID: 0,
				HostID:      syscall.Getuid(),
				Size:        1,
			},
		},
		GidMappings: []syscall.SysProcIDMap{
			{
				ContainerID: 0,
				HostID:      syscall.Getgid(),
				Size:        1,
			},
		},
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: could not start process with CLONE_NEWNS and CLONE_NEWUSER: %v", err)
		}
		t.Fatalf("Cmd failed with err %v, output: %s", err, out)
	}
}

func prepareCgroupFD(t *testing.T) (int, string) {
	t.Helper()

	const O_PATH = 0x200000 // Same for all architectures, but for some reason not defined in syscall for 386||amd64.

	// Requires cgroup v2.
	const prefix = "/sys/fs/cgroup"
	selfCg, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		if os.IsNotExist(err) || os.IsPermission(err) {
			t.Skip(err)
		}
		t.Fatal(err)
	}

	// Expect a single line like this:
	// 0::/user.slice/user-1000.slice/user@1000.service/app.slice/vte-spawn-891992a2-efbb-4f28-aedb-b24f9e706770.scope
	// Otherwise it's either cgroup v1 or a hybrid hierarchy.
	if bytes.Count(selfCg, []byte("\n")) > 1 {
		t.Skip("cgroup v2 not available")
	}
	cg := bytes.TrimPrefix(selfCg, []byte("0::"))
	if len(cg) == len(selfCg) { // No prefix found.
		t.Skipf("cgroup v2 not available (/proc/self/cgroup contents: %q)", selfCg)
	}

	// Need an ability to create a sub-cgroup.
	subCgroup, err := os.MkdirTemp(prefix+string(bytes.TrimSpace(cg)), "subcg-")
	if err != nil {
		// ErrPermission or EROFS (#57262) when running in an unprivileged container.
		// ErrNotExist when cgroupfs is not mounted in chroot/schroot.
		if os.IsNotExist(err) || testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Rmdir(subCgroup) })

	cgroupFD, err := syscall.Open(subCgroup, O_PATH, 0)
	if err != nil {
		t.Fatal(&os.PathError{Op: "open", Path: subCgroup, Err: err})
	}
	t.Cleanup(func() { syscall.Close(cgroupFD) })

	return cgroupFD, "/" + path.Base(subCgroup)
}

func TestUseCgroupFD(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		// Read and print own cgroup path.
		selfCg, err := os.ReadFile("/proc/self/cgroup")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Print(string(selfCg))
		os.Exit(0)
	}

	exe := testenv.Executable(t)
	fd, suffix := prepareCgroupFD(t)

	cmd := testenv.Command(t, exe, "-test.run=^TestUseCgroupFD$")
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		UseCgroupFD: true,
		CgroupFD:    fd,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) && !errors.Is(err, syscall.EINVAL) {
			// Can be one of:
			// - clone3 not supported (old kernel);
			// - clone3 not allowed (by e.g. seccomp);
			// - lack of CAP_SYS_ADMIN.
			t.Skipf("clone3 with CLONE_INTO_CGROUP not available: %v", err)
		}
		t.Fatalf("Cmd failed with err %v, output: %s", err, out)
	}
	// NB: this wouldn't work with cgroupns.
	if !bytes.HasSuffix(bytes.TrimSpace(out), []byte(suffix)) {
		t.Fatalf("got: %q, want: a line that ends with %q", out, suffix)
	}
}

func TestCloneTimeNamespace(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		timens, err := os.Readlink("/proc/self/ns/time")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Print(string(timens))
		os.Exit(0)
	}

	exe := testenv.Executable(t)
	cmd := testenv.Command(t, exe, "-test.run=^TestCloneTimeNamespace$")
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWTIME,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if testenv.SyscallIsNotSupported(err) {
			// CLONE_NEWTIME does not appear to be supported.
			t.Skipf("skipping, CLONE_NEWTIME not supported: %v", err)
		}
		t.Fatalf("Cmd failed with err %v, output: %s", err, out)
	}

	// Inode number of the time namespaces should be different.
	// Based on https://man7.org/linux/man-pages/man7/time_namespaces.7.html#EXAMPLES
	timens, err := os.Readlink("/proc/self/ns/time")
	if err != nil {
		t.Fatal(err)
	}

	parentTimeNS := timens
	childTimeNS := string(out)
	if childTimeNS == parentTimeNS {
		t.Fatalf("expected child time namespace to be different from parent time namespace: %s", parentTimeNS)
	}
}

func testPidFD(t *testing.T, userns bool) error {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		// Child: wait for a signal.
		time.Sleep(time.Hour)
	}

	exe := testenv.Executable(t)
	var pidfd int
	cmd := testenv.Command(t, exe, "-test.run=^TestPidFD$")
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		PidFD: &pidfd,
	}
	if userns {
		cmd.SysProcAttr.Cloneflags = syscall.CLONE_NEWUSER
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	t.Log("got pidfd:", pidfd)
	// If pidfd is not supported by the kernel, -1 is returned.
	if pidfd == -1 {
		t.Skip("pidfd not supported")
	}
	defer syscall.Close(pidfd)

	// Use pidfd to send a signal to the child.
	sig := syscall.SIGINT
	if err := unix.PidFDSendSignal(uintptr(pidfd), sig); err != nil {
		if err != syscall.EINVAL && testenv.SyscallIsNotSupported(err) {
			t.Skip("pidfd_send_signal syscall not supported:", err)
		}
		t.Fatal("pidfd_send_signal syscall failed:", err)
	}
	// Check if the child received our signal.
	err := cmd.Wait()
	if cmd.ProcessState == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != sig {
		t.Fatal("unexpected child error:", err)
	}
	return nil
}

func TestPidFD(t *testing.T) {
	if err := testPidFD(t, false); err != nil {
		t.Fatal("can't start a process:", err)
	}
}

func TestPidFDWithUserNS(t *testing.T) {
	if err := testPidFD(t, true); err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skip("userns not supported:", err)
		}
		t.Fatal("can't start a process:", err)
	}
}

func TestPidFDClone3(t *testing.T) {
	*syscall.ForceClone3 = true
	defer func() { *syscall.ForceClone3 = false }()

	if err := testPidFD(t, false); err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skip("clone3 not supported:", err)
		}
		t.Fatal("can't start a process:", err)
	}
}

type capHeader struct {
	version uint32
	pid     int32
}

type capData struct {
	effective   uint32
	permitted   uint32
	inheritable uint32
}

const CAP_SYS_TIME = 25
const CAP_SYSLOG = 34

type caps struct {
	hdr  capHeader
	data [2]capData
}

func getCaps() (caps, error) {
	var c caps

	// Get capability version
	if _, _, errno := syscall.Syscall(syscall.SYS_CAPGET, uintptr(unsafe.Pointer(&c.hdr)), uintptr(unsafe.Pointer(nil)), 0); errno != 0 {
		return c, fmt.Errorf("SYS_CAPGET: %v", errno)
	}

	// Get current capabilities
	if _, _, errno := syscall.Syscall(syscall.SYS_CAPGET, uintptr(unsafe.Pointer(&c.hdr)), uintptr(unsafe.Pointer(&c.data[0])), 0); errno != 0 {
		return c, fmt.Errorf("SYS_CAPGET: %v", errno)
	}

	return c, nil
}

func TestAmbientCaps(t *testing.T) {
	testAmbientCaps(t, false)
}

func TestAmbientCapsUserns(t *testing.T) {
	b, err := os.ReadFile("/proc/sys/kernel/apparmor_restrict_unprivileged_userns")
	if err == nil && strings.TrimSpace(string(b)) == "1" {
		t.Skip("AppArmor restriction for unprivileged user namespaces is enabled")
	}
	testAmbientCaps(t, true)
}

func testAmbientCaps(t *testing.T, userns bool) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		caps, err := getCaps()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if caps.data[0].effective&(1<<uint(CAP_SYS_TIME)) == 0 {
			fmt.Fprintln(os.Stderr, "CAP_SYS_TIME unexpectedly not in the effective capability mask")
			os.Exit(2)
		}
		if caps.data[1].effective&(1<<uint(CAP_SYSLOG&31)) == 0 {
			fmt.Fprintln(os.Stderr, "CAP_SYSLOG unexpectedly not in the effective capability mask")
			os.Exit(2)
		}
		os.Exit(0)
	}

	// skip on android, due to lack of lookup support
	if runtime.GOOS == "android" {
		t.Skip("skipping test on android; see Issue 27327")
	}

	u, err := user.Lookup("nobody")
	if err != nil {
		t.Skip("skipping: the nobody user does not exist; see Issue 71644")
	}
	uid, err := strconv.ParseInt(u.Uid, 0, 32)
	if err != nil {
		t.Fatal(err)
	}
	gid, err := strconv.ParseInt(u.Gid, 0, 32)
	if err != nil {
		t.Fatal(err)
	}

	// Copy the test binary to a temporary location which is readable by nobody.
	f, err := os.CreateTemp("", "gotest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.Close()
		os.Remove(f.Name())
	})

	exe := testenv.Executable(t)
	e, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if _, err := io.Copy(f, e); err != nil {
		t.Fatal(err)
	}
	if err := f.Chmod(0755); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := testenv.Command(t, f.Name(), "-test.run=^"+t.Name()+"$")
	cmd.Env = append(cmd.Environ(), "GO_WANT_HELPER_PROCESS=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid: uint32(uid),
			Gid: uint32(gid),
		},
		AmbientCaps: []uintptr{CAP_SYS_TIME, CAP_SYSLOG},
	}
	if userns {
		cmd.SysProcAttr.Cloneflags = syscall.CLONE_NEWUSER
		const nobody = 65534
		uid := os.Getuid()
		gid := os.Getgid()
		cmd.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{
			ContainerID: int(nobody),
			HostID:      uid,
			Size:        int(1),
		}}
		cmd.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{
			ContainerID: int(nobody),
			HostID:      gid,
			Size:        int(1),
		}}

		// Set credentials to run as user and group nobody.
		cmd.SysProcAttr.Credential = &syscall.Credential{
			Uid: nobody,
			Gid: nobody,
		}
	}
	if err := cmd.Run(); err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: %v: %v", cmd, err)
		}
		t.Fatal(err.Error())
	}
}

func countOpenFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatalf("ReadDir(/proc/self/fd): %v", err)
	}
	return len(entries)
}

// fillFDsToEMFILE lowers RLIMIT_NOFILE and opens descriptors until the table
// is full. The caller must restore orig and close fillers.
func fillFDsToEMFILE(t *testing.T, headroom uint64) (orig syscall.Rlimit, fillers []int) {
	t.Helper()
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
		t.Skipf("skipping: Getrlimit(RLIMIT_NOFILE) failed in restricted environment: %v", err)
	}
	limit := uint64(countOpenFDs(t)) + headroom
	if limit < 64 {
		limit = 64
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: limit, Max: orig.Max}); err != nil {
		t.Skipf("skipping: Setrlimit(RLIMIT_NOFILE=%d): %v", limit, err)
	}
	for {
		fd, err := syscall.Open("/dev/null", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if err == syscall.EMFILE {
			return orig, fillers
		}
		if err != nil {
			for _, f := range fillers {
				_ = syscall.Close(f)
			}
			t.Fatalf("Open(/dev/null): %v", err)
		}
		fillers = append(fillers, fd)
	}
}

// TestForkExecMapPipeCloseOnCloneError verifies that no mapping-pipe
// descriptor leaks when a start with UidMappings fails after the pipe was
// allocated (clone failure) or when the pipe itself cannot be allocated.
func TestForkExecMapPipeCloseOnCloneError(t *testing.T) {
	const envVar = "GO_WANT_MAPPIPE_LEAK_HELPER"
	if os.Getenv(envVar) != "" {
		exe := testenv.Executable(t)
		uid := os.Getuid()
		before := countOpenFDs(t)
		var st0 syscall.Stat_t
		if err := syscall.Fstat(0, &st0); err != nil {
			t.Fatalf("Fstat(0) before: %v", err)
		}

		// User namespaces may be denied by policy; in that case only the
		// descriptor accounting of the error path is observed.
		for range 3 {
			orig, fillers := fillFDsToEMFILE(t, 16)
			for range 4 {
				last := len(fillers) - 1
				_ = syscall.Close(fillers[last])
				fillers = fillers[:last]
			}
			pidfd := -1
			pid, err := syscall.ForkExec(exe, []string{exe, "-test.run=^$"}, &syscall.ProcAttr{
				Sys: &syscall.SysProcAttr{
					Cloneflags: syscall.CLONE_NEWUSER,
					UidMappings: []syscall.SysProcIDMap{
						{ContainerID: 0, HostID: uid, Size: 1},
					},
					PidFD: &pidfd,
				},
			})
			if err == nil {
				if pidfd >= 0 {
					_ = syscall.Close(pidfd)
				}
				var ws syscall.WaitStatus
				_, _ = syscall.Wait4(pid, &ws, 0, nil)
			}
			for _, f := range fillers {
				_ = syscall.Close(f)
			}
			if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
				t.Fatalf("Setrlimit(RLIMIT_NOFILE) restore: %v", err)
			}
			if after := countOpenFDs(t); after != before {
				t.Fatalf("open FD count after clone failure %v: got %d, want %d (leaked %d)", err, after, before, after-before)
			}
		}

		// 2 free FDs: status pipe succeeds, mapPipe allocation fails with
		// EMFILE. fd 0 must remain open and nothing may leak.
		orig, fillers := fillFDsToEMFILE(t, 16)
		for range 2 {
			last := len(fillers) - 1
			_ = syscall.Close(fillers[last])
			fillers = fillers[:last]
		}
		_, err := syscall.ForkExec(exe, []string{exe, "-test.run=^$"}, &syscall.ProcAttr{
			Sys: &syscall.SysProcAttr{
				Cloneflags: syscall.CLONE_NEWUSER,
				UidMappings: []syscall.SysProcIDMap{
					{ContainerID: 0, HostID: uid, Size: 1},
				},
			},
		})
		for _, f := range fillers {
			_ = syscall.Close(f)
		}
		if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig); err != nil {
			t.Fatalf("Setrlimit(RLIMIT_NOFILE) restore: %v", err)
		}
		if err != syscall.EMFILE {
			t.Fatalf("ForkExec with 2 free FDs and UidMappings: got %v, want EMFILE", err)
		}
		var stAfter syscall.Stat_t
		if err := syscall.Fstat(0, &stAfter); err != nil {
			t.Fatalf("Fstat(0) after mapPipe EMFILE failed: %v", err)
		}
		if after := countOpenFDs(t); after != before {
			t.Fatalf("open FD count after mapPipe EMFILE: got %d, want %d", after, before)
		}

		// Deterministic invalid-flags case: CLONE_SIGHAND without CLONE_VM
		// is rejected by the kernel with EINVAL on every kernel. CLONE_NEWUSER
		// travels in Unshareflags (applied with unshare(2) after a successful
		// clone) instead of Cloneflags, so the container default seccomp filter,
		// which refuses clone carrying namespace bits, never matches; it still
		// keeps the implicit CLONE_VFORK|CLONE_VM augmentation off. UidMappings
		// keeps the mapping pipe allocated, so the clone failure exercises the
		// close-on-failure path.
		pid, err := syscall.ForkExec(exe, []string{exe, "-test.run=^$"}, &syscall.ProcAttr{
			Sys: &syscall.SysProcAttr{
				Cloneflags:   syscall.CLONE_SIGHAND,
				Unshareflags: syscall.CLONE_NEWUSER,
				UidMappings: []syscall.SysProcIDMap{
					{ContainerID: 0, HostID: uid, Size: 1},
				},
			},
		})
		if err != syscall.EINVAL {
			if err == nil && pid > 0 {
				var ws syscall.WaitStatus
				_, _ = syscall.Wait4(pid, &ws, 0, nil)
			}
			t.Fatalf("ForkExec with CLONE_SIGHAND|unshare(NEWUSER): got %v, want EINVAL", err)
		}
		if after := countOpenFDs(t); after != before {
			t.Fatalf("open FD count after invalid-flags EINVAL: got %d, want %d", after, before)
		}
		return
	}

	t.Parallel()
	cmd := testenv.CommandContext(t, t.Context(), testenv.Executable(t), "-test.v", "-test.run=^"+t.Name()+"$")
	cmd.Env = append(cmd.Environ(), envVar+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("subprocess failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: "+t.Name()) && !strings.Contains(string(out), "--- SKIP: "+t.Name()) {
		t.Fatalf("subprocess did not run %s:\n%s", t.Name(), out)
	}
}

// requireClonePidfdReapable skips unless the kernel both honors
// CLONE_PIDFD and supports waiting on the resulting pidfd. It always
// reaps the child it creates.
func requireClonePidfdReapable(t *testing.T) {
	t.Helper()

	pidfd := int32(-1)
	pid, errno := syscall.DoCheckClonePidfd(&pidfd)
	if errno != 0 {
		t.Skipf("skipping: clone(CLONE_PIDFD): %v", errno)
	}
	if pidfd == -1 {
		// The kernel ignored CLONE_PIDFD. Reap the child by pid.
		if err := syscall.Wait4CloneChild(int(pid)); err != nil {
			t.Fatalf("Wait4CloneChild: %v", err)
		}
		t.Skip("skipping: kernel ignores CLONE_PIDFD")
	}
	defer syscall.Close(int(pidfd))

	if errno := syscall.WaitidClonePidfd(pidfd); errno != 0 {
		// The pidfd wait failed; reap by pid so no zombie is left behind.
		if err := syscall.Wait4CloneChild(int(pid)); err != nil {
			t.Fatalf("Wait4CloneChild: %v", err)
		}
		t.Skipf("skipping: waitid(P_PIDFD): %v", errno)
	}
}

func TestCheckClonePidfdProber(t *testing.T) {
	t.Parallel()

	t.Run("persistent_eintr_is_transient", func(t *testing.T) {
		// Pure injected test; runnable on every kernel.
		var prober syscall.ClonePidfdProber
		cloneCalls := 0
		err := prober.CheckWith(
			func(*int32) (uintptr, syscall.Errno) {
				cloneCalls++
				return 0, syscall.EINTR
			},
			func(int32) syscall.Errno { t.Fatal("unexpected waitid"); return 0 },
			func(int) error { t.Fatal("unexpected wait4"); return nil },
			func(int) error { t.Fatal("unexpected close"); return nil },
		)
		if err != syscall.EINTR || cloneCalls != syscall.MaxClonePidfdEINTRRetries {
			t.Fatalf("clone persistent EINTR: err=%v calls=%d, want EINTR calls=%d",
				err, cloneCalls, syscall.MaxClonePidfdEINTRRetries)
		}
		if got := prober.UnresolvedPID(); got != 0 {
			t.Fatalf("unresolvedPID=%d, want 0", got)
		}
	})

	t.Run("missing_pidfd_reaps_and_returns_err_unsupported", func(t *testing.T) {
		requireClonePidfdReapable(t)

		var prober syscall.ClonePidfdProber
		var childPID int
		err := prober.CheckWith(
			func(pidfd *int32) (uintptr, syscall.Errno) {
				var realFD int32 = -1
				pid, errno := syscall.DoCheckClonePidfd(&realFD)
				if realFD >= 0 {
					_ = syscall.Close(int(realFD))
				}
				if errno == 0 {
					childPID = int(pid)
				}
				*pidfd = -1
				return pid, errno
			},
			syscall.WaitidClonePidfd,
			syscall.Wait4CloneChild,
			syscall.Close,
		)
		if !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("missing pidfd err = %v, want errors.ErrUnsupported", err)
		}
		if childPID != 0 {
			assertReapedByKernel(t, childPID)
		}
		if got := prober.UnresolvedPID(); got != 0 {
			t.Fatalf("unresolvedPID=%d, want 0", got)
		}
	})

	t.Run("gates_new_clones_while_cleanup_unresolved", func(t *testing.T) {
		requireClonePidfdReapable(t)

		var prober syscall.ClonePidfdProber
		var pids []int
		cloneCalls := 0
		allowReap := false
		allowWaitid := false

		cloneFn := func(pidfd *int32) (uintptr, syscall.Errno) {
			cloneCalls++
			pid, errno := syscall.DoCheckClonePidfd(pidfd)
			if errno == 0 {
				pids = append(pids, int(pid))
			}
			return pid, errno
		}
		waitidFn := func(pidfd int32) syscall.Errno {
			if !allowWaitid {
				return syscall.EAGAIN
			}
			return syscall.WaitidClonePidfd(pidfd)
		}
		wait4Fn := func(pid int) error {
			if !allowReap {
				return syscall.EAGAIN
			}
			return syscall.Wait4CloneChild(pid)
		}

		// Ensure we never leak the real child if assertions fail.
		defer func() {
			for _, pid := range pids {
				_ = syscall.Wait4CloneChild(pid)
			}
		}()

		if err := prober.CheckWith(cloneFn, waitidFn, wait4Fn, syscall.Close); err != syscall.EAGAIN {
			t.Fatalf("call 1: got %v, want EAGAIN", err)
		}
		if cloneCalls != 1 || len(pids) != 1 {
			t.Fatalf("call 1: cloneCalls=%d len(pids)=%d, want 1", cloneCalls, len(pids))
		}
		if got := prober.UnresolvedPID(); got != pids[0] {
			t.Fatalf("call 1: unresolvedPID=%d, want %d", got, pids[0])
		}

		// Subsequent retry while cleanup still fails must not clone again.
		if err := prober.CheckWith(cloneFn, waitidFn, wait4Fn, syscall.Close); err != syscall.EAGAIN {
			t.Fatalf("call 2: got %v, want EAGAIN", err)
		}
		if cloneCalls != 1 {
			t.Fatalf("call 2 cloned again while unresolvedPID=%d (cloneCalls=%d)", pids[0], cloneCalls)
		}

		// Once reaping and waitid recover, call 3 reaps pids[0] first, then probes cleanly.
		allowReap = true
		allowWaitid = true
		if err := prober.CheckWith(cloneFn, waitidFn, wait4Fn, syscall.Close); err != nil {
			t.Fatalf("call 3 after recovery: got %v, want nil", err)
		}
		if cloneCalls != 2 || len(pids) != 2 {
			t.Fatalf("call 3: cloneCalls=%d len(pids)=%d, want 2", cloneCalls, len(pids))
		}
		if got := prober.UnresolvedPID(); got != 0 {
			t.Fatalf("call 3: unresolvedPID=%d, want 0", got)
		}
		for _, pid := range pids {
			assertReapedByKernel(t, pid)
		}
	})

	t.Run("drain_failed_wait_then_direct_retry_clears_exact_pid", func(t *testing.T) {
		requireClonePidfdReapable(t)

		var prober syscall.ClonePidfdProber
		var pids []int
		cloneCalls := 0
		cloneFn := func(pidfd *int32) (uintptr, syscall.Errno) {
			cloneCalls++
			pid, errno := syscall.DoCheckClonePidfd(pidfd)
			if errno == 0 {
				pids = append(pids, int(pid))
			}
			return pid, errno
		}

		// Ensure we never leak the real child if assertions fail.
		defer func() {
			for _, pid := range pids {
				_ = syscall.Wait4CloneChild(pid)
			}
		}()

		// Set up an unresolved child: waitid and wait4 both fail.
		if err := prober.CheckWith(
			cloneFn,
			func(int32) syscall.Errno { return syscall.EAGAIN },
			func(int) error { return syscall.EAGAIN },
			syscall.Close,
		); err != syscall.EAGAIN {
			t.Fatalf("setup CheckWith: got %v, want EAGAIN", err)
		}
		if cloneCalls != 1 || len(pids) != 1 {
			t.Fatalf("setup: cloneCalls=%d len(pids)=%d, want 1", cloneCalls, len(pids))
		}
		if got := prober.UnresolvedPID(); got != pids[0] {
			t.Fatalf("setup: unresolvedPID=%d, want %d", got, pids[0])
		}

		// DrainWith with a failing wait4 must retry exactly the
		// unresolved pid (single call), leave it unresolved, and
		// not clone again.
		var drainPIDs []int
		err := prober.DrainWith(func(pid int) error {
			drainPIDs = append(drainPIDs, pid)
			return syscall.EAGAIN
		})
		if err != syscall.EAGAIN {
			t.Fatalf("DrainWith failing wait4: got %v, want EAGAIN", err)
		}
		if len(drainPIDs) != 1 || drainPIDs[0] != pids[0] {
			t.Fatalf("DrainWith failing wait4: recorded pids=%v, want [%d]", drainPIDs, pids[0])
		}
		if got := prober.UnresolvedPID(); got != pids[0] {
			t.Fatalf("after failed drain: unresolvedPID=%d, want %d", got, pids[0])
		}
		if cloneCalls != 1 {
			t.Fatalf("failed drain cloned again: cloneCalls=%d, want 1", cloneCalls)
		}

		// DrainWith with a working wait4 must directly retry exactly
		// the unresolved pid, clear it, and not clone again.
		drainPIDs = nil
		err = prober.DrainWith(func(pid int) error {
			drainPIDs = append(drainPIDs, pid)
			return syscall.Wait4CloneChild(pid)
		})
		if err != nil {
			t.Fatalf("DrainWith wait4 recovery: got %v, want nil", err)
		}
		if len(drainPIDs) != 1 || drainPIDs[0] != pids[0] {
			t.Fatalf("DrainWith recovery: recorded pids=%v, want [%d]", drainPIDs, pids[0])
		}
		if got := prober.UnresolvedPID(); got != 0 {
			t.Fatalf("after successful drain: unresolvedPID=%d, want 0", got)
		}
		if cloneCalls != 1 {
			t.Fatalf("successful drain cloned again: cloneCalls=%d, want 1 (direct retry, no clone)", cloneCalls)
		}
		assertReapedByKernel(t, pids[0])

		// DrainWith with nothing pending is a no-op.
		err = prober.DrainWith(func(int) error {
			t.Fatal("unexpected wait4 in DrainWith with nothing pending")
			return nil
		})
		if err != nil {
			t.Fatalf("DrainWith nothing pending: got %v, want nil", err)
		}
		if cloneCalls != 1 {
			t.Fatalf("no-op drain cloned: cloneCalls=%d, want 1", cloneCalls)
		}
	})

	t.Run("reaps_child_on_waitid_failure", func(t *testing.T) {
		requireClonePidfdReapable(t)

		var prober syscall.ClonePidfdProber
		var pids []int
		for i := range 5 {
			err := prober.CheckWith(
				func(pidfd *int32) (uintptr, syscall.Errno) {
					pid, errno := syscall.DoCheckClonePidfd(pidfd)
					if errno == 0 {
						pids = append(pids, int(pid))
					}
					return pid, errno
				},
				func(int32) syscall.Errno { return syscall.EAGAIN },
				syscall.Wait4CloneChild,
				syscall.Close,
			)
			if err != syscall.EAGAIN {
				t.Fatalf("iter %d: got err %v, want EAGAIN", i, err)
			}
			if got := prober.UnresolvedPID(); got != 0 {
				t.Fatalf("iter %d: unresolvedPID=%d, want 0", i, got)
			}
		}
		if len(pids) != 5 {
			t.Fatalf("cloned %d children, want 5", len(pids))
		}
		for _, pid := range pids {
			assertReapedByKernel(t, pid)
		}
	})

	t.Run("bounded_eintr_retries", func(t *testing.T) {
		requireClonePidfdReapable(t)

		// Persistent EINTR on waitid must terminate and reap the real child via Wait4.
		var p2 syscall.ClonePidfdProber
		var childPID int
		waitidCalls := 0
		err := p2.CheckWith(
			func(pidfd *int32) (uintptr, syscall.Errno) {
				pid, errno := syscall.DoCheckClonePidfd(pidfd)
				if errno == 0 {
					childPID = int(pid)
				}
				return pid, errno
			},
			func(int32) syscall.Errno {
				waitidCalls++
				return syscall.EINTR
			},
			syscall.Wait4CloneChild,
			syscall.Close,
		)
		if err != syscall.EINTR || waitidCalls != syscall.MaxClonePidfdEINTRRetries {
			t.Fatalf("waitid persistent EINTR: err=%v calls=%d, want EINTR calls=%d",
				err, waitidCalls, syscall.MaxClonePidfdEINTRRetries)
		}
		if got := p2.UnresolvedPID(); got != 0 {
			t.Fatalf("waitid persistent EINTR left unresolvedPID=%d", got)
		}
		assertReapedByKernel(t, childPID)

		// Persistent EINTR on wait4 must terminate, record unresolvedPID, and reap on recovery.
		var p3 syscall.ClonePidfdProber
		var childPID3 int
		wait4Calls := 0
		err = p3.CheckWith(
			func(pidfd *int32) (uintptr, syscall.Errno) {
				pid, errno := syscall.DoCheckClonePidfd(pidfd)
				if errno == 0 {
					childPID3 = int(pid)
				}
				return pid, errno
			},
			func(int32) syscall.Errno { return syscall.EAGAIN },
			func(int) error {
				wait4Calls++
				return syscall.EINTR
			},
			syscall.Close,
		)
		defer func() {
			if childPID3 != 0 {
				_ = syscall.Wait4CloneChild(childPID3)
			}
		}()
		if err != syscall.EAGAIN || wait4Calls != syscall.MaxClonePidfdEINTRRetries {
			t.Fatalf("wait4 persistent EINTR: err=%v wait4Calls=%d, want EAGAIN wait4Calls=%d",
				err, wait4Calls, syscall.MaxClonePidfdEINTRRetries)
		}
		if got := p3.UnresolvedPID(); got != childPID3 {
			t.Fatalf("wait4 persistent EINTR: unresolvedPID=%d, want %d", got, childPID3)
		}
		// Recover and reap childPID3.
		if err := p3.CheckWith(syscall.DoCheckClonePidfd, syscall.WaitidClonePidfd, syscall.Wait4CloneChild, syscall.Close); err != nil {
			t.Fatalf("wait4 recovery: got %v, want nil", err)
		}
		assertReapedByKernel(t, childPID3)
	})
}

func assertReapedByKernel(t *testing.T, pid int) {
	t.Helper()
	var ws syscall.WaitStatus
	flags := uint(syscall.WNOHANG | syscall.WCLONE)
	wpid, err := syscall.Wait4(pid, &ws, int(flags), nil)
	if err != syscall.ECHILD {
		t.Fatalf("child pid %d still unreaped (Wait4 WNOHANG|WCLONE returned pid=%d err=%v, want ECHILD)", pid, wpid, err)
	}
}
