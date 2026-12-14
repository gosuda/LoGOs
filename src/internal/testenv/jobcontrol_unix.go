// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && !aix

package testenv

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// JobControlChild has a single owner. Only that goroutine may signal it or
// consume its status, including during cleanup. No timer races a consuming wait.
type JobControlChild struct {
	proc   *os.Process
	input  *os.File
	output *os.File
	reader *bufio.Reader
	scale  time.Duration
}

// StartJobControlChild puts a helper in a separate, non-orphaned process
// group so default job-control signals can stop it. AIX lacks WUNTRACED.
func StartJobControlChild(t *testing.T, argv []string, env string) (*JobControlChild, error) {
	t.Helper()
	in, send, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	recv, out, err := os.Pipe()
	if err != nil {
		send.Close()
		return nil, err
	}
	defer out.Close()
	p, err := os.StartProcess(argv[0], argv, &os.ProcAttr{
		Env:   append(os.Environ(), env),
		Files: []*os.File{in, out, out},
		Sys:   &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		send.Close()
		recv.Close()
		return nil, err
	}
	scale, _ := strconv.Atoi(os.Getenv("GO_TEST_TIMEOUT_SCALE"))
	c := &JobControlChild{p, send, recv, bufio.NewReader(recv), time.Duration(max(1, scale))}
	t.Cleanup(func() {
		if c.proc != nil {
			if err := c.proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill child: %v", err)
			}
			if _, _, err := c.wait(0); err != nil {
				t.Errorf("reap child: %v", err)
			}
		}
		send.Close()
		recv.Close()
	})
	return c, nil
}

func (c *JobControlChild) Signal(sig syscall.Signal) error {
	if c.proc == nil {
		return os.ErrProcessDone
	}
	return c.proc.Signal(sig)
}

func (c *JobControlChild) CloseInput() error {
	return c.input.Close()
}

// WaitText waits for the next line containing want, including diagnostics
// written before it if the helper fails.
func (c *JobControlChild) WaitText(want string) error {
	if err := c.output.SetReadDeadline(time.Now().Add(30 * time.Second * c.scale)); err != nil {
		return err
	}
	var output strings.Builder
	for {
		line, err := c.reader.ReadString('\n')
		if strings.Contains(line, want) {
			return nil
		}
		output.WriteString(line)
		if err != nil {
			return fmt.Errorf("waiting for %q: %w; output: %s", want, err, output.String())
		}
	}
}

// wait reports whether the child changed state. After a consuming
// wait, even an unexpected exit, the handle is released and never used again.
func (c *JobControlChild) wait(options int) (syscall.WaitStatus, bool, error) {
	var ws syscall.WaitStatus
	for {
		pid, err := syscall.Wait4(c.proc.Pid, &ws, options, nil)
		if err == syscall.EINTR {
			continue
		}
		if err == syscall.ECHILD || pid > 0 && (ws.Exited() || ws.Signaled()) {
			c.proc.Release()
			c.proc = nil
		}
		if err != nil || pid == 0 || ws.Continued() {
			return 0, false, err
		}
		return ws, true, nil
	}
}

// WaitStop requires a stop by sig, or, for zero, five seconds without a stop.
func (c *JobControlChild) WaitStop(sig syscall.Signal) error {
	d := 30 * time.Second
	if sig == 0 {
		d = 5 * time.Second
	}
	deadline := time.Now().Add(d * c.scale)
	for time.Now().Before(deadline) {
		ws, changed, err := c.wait(syscall.WNOHANG | syscall.WUNTRACED)
		if err != nil {
			return err
		}
		if !changed {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if !ws.Stopped() {
			return fmt.Errorf("child exited during stop check: %v", ws)
		}
		if ws.StopSignal() != sig {
			return fmt.Errorf("stopped by %v, want %v", ws.StopSignal(), sig)
		}
		return nil
	}
	if sig == 0 {
		return nil
	}
	return fmt.Errorf("child did not stop on %v", sig)
}

func (c *JobControlChild) WaitExit() (syscall.WaitStatus, error) {
	deadline := time.Now().Add(30 * time.Second * c.scale)
	if err := c.output.SetReadDeadline(deadline); err != nil {
		return 0, err
	}
	if _, err := io.Copy(io.Discard, c.reader); err != nil {
		return 0, err
	}
	for time.Now().Before(deadline) {
		ws, changed, err := c.wait(syscall.WNOHANG)
		if err != nil {
			return 0, err
		}
		if changed {
			return ws, nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	return 0, errors.New("timed out waiting for child exit")
}

func (c *JobControlChild) Finish(want string) error {
	if err := c.WaitText(want); err != nil {
		return err
	}
	ws, err := c.WaitExit()
	if err != nil {
		return err
	}
	if !ws.Exited() || ws.ExitStatus() != 0 {
		return fmt.Errorf("child failed: %v", ws)
	}
	return nil
}

func (c *JobControlChild) Continue() error {
	if err := c.Signal(syscall.SIGCONT); err != nil {
		return err
	}
	if err := c.CloseInput(); err != nil {
		return err
	}
	return c.Finish("survived")
}
