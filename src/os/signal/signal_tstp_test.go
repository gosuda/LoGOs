// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && !aix

package signal

import (
	"fmt"
	"internal/testenv"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

const (
	sigtstpDone         = "survived"
	sigtstpReceived     = "received SIGTSTP"
	sigtstpReregistered = "reregistered"
)

// The control proves this session can observe a job-control stop. Each
// subsequent child must stop for the same signal after the last Stop or
// Reset, unless it inherited SIG_IGN or registered a new channel.
func TestStopResetRestoresDefault(t *testing.T) {
	testenv.MustHaveExec(t)
	if err := sigtstpCase(t, "control"); err != nil {
		t.Skipf("cannot observe SIGTSTP on control child: %v", err)
	}
	for _, mode := range []string{"stop", "reset", "restop", "queued", "inheritignore", "notifyignstop", "ignreset", "rereg"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			if err := sigtstpCase(t, mode); err != nil {
				t.Fatal(err)
			}
		})
	}
	sigtstpReregBlocked(t)
	sigtstpForeignCases(t)
}

func startSigtstpChild(t *testing.T, mode string) (*testenv.JobControlChild, error) {
	t.Helper()
	argv := []string{testenv.Executable(t), "-test.run=^TestStopResetHelper$"}
	if mode == "inheritignore" || mode == "notifyignstop" {
		sh, err := exec.LookPath("sh")
		if err != nil {
			return nil, err
		}
		argv = append([]string{sh, "-c", `trap '' TSTP; exec "$@"`, "sh"}, argv...)
	}
	return testenv.StartJobControlChild(t, argv, "GO_TEST_SIGTSTP_DEFAULT="+mode)
}

func sigtstpCase(t *testing.T, mode string) error {
	c, err := startSigtstpChild(t, mode)
	if err != nil {
		return err
	}
	if err := c.WaitText("ready"); err != nil {
		return err
	}
	if mode == "rereg" {
		if err := c.CloseInput(); err != nil {
			return err
		}
		if err := c.WaitText(sigtstpReregistered); err != nil {
			return err
		}
	}
	if mode != "queued" {
		if err := c.Signal(syscall.SIGTSTP); err != nil {
			return err
		}
	}
	if mode == "rereg" {
		return c.Finish(sigtstpReceived)
	}
	want := syscall.SIGTSTP
	if mode == "inheritignore" || mode == "notifyignstop" || mode == "ignreset" {
		want = 0
	}
	if err := c.WaitStop(want); err != nil {
		return err
	}
	return c.Continue()
}

// Only this leaf test runs in children. Even without the environment variable
// it cannot start another process.
func TestStopResetHelper(t *testing.T) {
	mode := os.Getenv("GO_TEST_SIGTSTP_DEFAULT")
	if mode == "" {
		return
	}
	c := make(chan os.Signal, 1)
	switch mode {
	case "control":
	case "stop", "notifyignstop", "restop", "rereg", "reregblocked":
		Notify(c, syscall.SIGTSTP)
		Stop(c)
		if mode == "restop" {
			Notify(c, syscall.SIGTSTP)
			Stop(c)
		}
		if mode == "notifyignstop" {
			// An ignored disposition survives exec, a swallowing trampoline
			// does not. The new image has no parent or re-exec code path.
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			t.Fatal(syscall.Exec(exe, []string{exe, "-test.run=^TestInheritedTSTPHelper$"}, os.Environ()))
		}
	case "reset", "queued":
		Notify(c, syscall.SIGTSTP)
		Reset(syscall.SIGTSTP)
	case "inheritignore":
		Reset(syscall.SIGTSTP)
	case "ignreset":
		Notify(c, syscall.SIGTSTP)
		Ignore(syscall.SIGTSTP)
		Reset(syscall.SIGTSTP)
	default:
		if !sigtstpPlatformChild(mode) {
			t.Fatalf("unknown mode %q", mode)
		}
		return
	}
	fmt.Println("ready")
	if mode == "queued" {
		// Reset ran between signal_recv and dispatch to the last channel.
		process(syscall.SIGTSTP)
	}
	io.Copy(io.Discard, os.Stdin)
	if mode == "rereg" || mode == "reregblocked" {
		Notify(c, syscall.SIGTSTP)
		fmt.Println(sigtstpReregistered)
		if s := <-c; s != syscall.SIGTSTP {
			t.Fatalf("got %v, want SIGTSTP", s)
		}
		fmt.Println(sigtstpReceived)
		return
	}
	fmt.Println(sigtstpDone)
}

func TestInheritedTSTPHelper(t *testing.T) {
	if os.Getenv("GO_TEST_SIGTSTP_DEFAULT") != "notifyignstop" {
		return
	}
	fmt.Println("ready")
	io.Copy(io.Discard, os.Stdin)
	fmt.Println(sigtstpDone)
}
