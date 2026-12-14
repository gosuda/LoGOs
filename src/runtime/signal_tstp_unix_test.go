// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license in the LICENSE file.

//go:build unix && !aix

package runtime_test

import (
	"fmt"
	"internal/testenv"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
)

func TestSignalStopInFlight(t *testing.T) {
	testenv.MustHaveExec(t)
	if err := runSignalStopCase(t, "control"); err != nil {
		t.Skipf("cannot observe SIGTSTP on control child: %v", err)
	}
	for _, mode := range []string{"dfl", "afterignore", "owntrampoline"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			if err := runSignalStopCase(t, mode); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func runSignalStopCase(t *testing.T, mode string) error {
	argv := []string{testenv.Executable(t), "-test.run=^TestSignalStopHelper$"}
	c, err := testenv.StartJobControlChild(t, argv, "GO_TEST_SIGTSTP_RUNTIME="+mode)
	if err != nil {
		return err
	}
	if mode == "owntrampoline" {
		if err := c.WaitText("own signal handler saved as foreign handler"); err != nil {
			return err
		}
		ws, err := c.WaitExit()
		if err != nil {
			return err
		}
		if ws.ExitStatus() == 0 {
			return fmt.Errorf("Notify saved its own trampoline")
		}
		return nil
	}
	if err := c.WaitText("ready"); err != nil {
		return err
	}
	if mode != "dfl" {
		if err := c.Signal(syscall.SIGTSTP); err != nil {
			return err
		}
	}
	want := syscall.SIGTSTP
	if mode == "afterignore" {
		want = 0
	}
	if err := c.WaitStop(want); err != nil {
		return err
	}
	return c.Continue()
}

// The subprocess runs only this leaf test, never the spawning test.
func TestSignalStopHelper(t *testing.T) {
	mode := os.Getenv("GO_TEST_SIGTSTP_RUNTIME")
	c := make(chan os.Signal, 1)
	switch mode {
	case "":
		return
	case "control":
	case "dfl":
		signal.Notify(c, syscall.SIGTSTP)
		signal.Stop(c)
	case "afterignore":
		signal.Notify(c, syscall.SIGTSTP)
		signal.Ignore(syscall.SIGTSTP)
		runtime.DeliverJobControlForTest(uint32(syscall.SIGTSTP))
	case "owntrampoline":
		runtime.InstallGoHandlerUnownedForTest(uint32(syscall.SIGTSTP))
		signal.Notify(c, syscall.SIGTSTP)
		t.Fatal("Notify saved its own signal handler")
	default:
		t.Fatalf("unknown mode %q", mode)
	}
	fmt.Println("ready")
	if mode == "dfl" {
		runtime.DeliverJobControlForTest(uint32(syscall.SIGTSTP))
	}
	io.Copy(io.Discard, os.Stdin)
	fmt.Println("survived")
}
