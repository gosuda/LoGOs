// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package cache

import (
	"internal/testenv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestOptionalWindowsBlockOnStdin(t *testing.T) {
	if os.Getenv("LOGOS_OPTIONAL_WINDOWS_BLOCK_STDIN") != "1" {
		return
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
}

func startStdinBlockingChild(t *testing.T) (*exec.Cmd, io.WriteCloser) {
	t.Helper()
	cmd := exec.Command(testenv.Executable(t), "-test.run", "^TestOptionalWindowsBlockOnStdin$", "-test.count=1")
	cmd.Env = append(os.Environ(), "LOGOS_OPTIONAL_WINDOWS_BLOCK_STDIN=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, stdin
}

func writeStaleOptionalMarker(t *testing.T, pendingDir string, pid int) string {
	t.Helper()
	if err := os.MkdirAll(pendingDir, 0o777); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(pendingDir, optionalMarker{key: admissionKey(93), tag: unknownOutputTag, payload: 31, index: entrySize}.name(strconv.Itoa(pid)+".1"))
	if err := os.WriteFile(path, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * optionalPendingTTL)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return path
}

func optionalMarkerLive(t *testing.T, pendingDir, path string) bool {
	t.Helper()
	entries, err := os.ReadDir(pendingDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(path) {
			continue
		}
		_, live, err := readOptionalMarker(pendingDir, e)
		if err != nil {
			t.Fatal(err)
		}
		return live
	}
	t.Fatalf("marker %s not found", path)
	return false
}

func requireWindowsProcessExited(t *testing.T, pid int) {
	t.Helper()
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatalf("OpenProcess(%d): %v", pid, err)
	}
	event, waitErr := syscall.WaitForSingleObject(h, 10_000)
	syscall.CloseHandle(h)
	if waitErr != nil {
		t.Fatalf("WaitForSingleObject(%d): %v", pid, waitErr)
	}
	if event != syscall.WAIT_OBJECT_0 {
		t.Fatalf("child pid %d did not exit within timeout: event=%d", pid, event)
	}
}

func TestOptionalProcessGoneWindows(t *testing.T) {
	cmd, stdin := startStdinBlockingChild(t)
	pid := cmd.Process.Pid
	waited := false
	defer func() {
		stdin.Close()
		if !waited {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	pendingDir := filepath.Join(t.TempDir(), optionalPendingDirName)
	markerPath := writeStaleOptionalMarker(t, pendingDir, pid)
	if optionalProcessGone(pid) {
		t.Fatalf("alive child pid %d reported gone", pid)
	}
	if !optionalMarkerLive(t, pendingDir, markerPath) {
		t.Fatal("stale marker for alive child reported not live")
	}
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	requireWindowsProcessExited(t, pid)
	if !optionalProcessGone(pid) {
		t.Fatal("exited child with process handle held reported not gone")
	}
	if optionalMarkerLive(t, pendingDir, markerPath) {
		t.Fatal("stale marker for exited child reported live")
	}
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("stale marker stat err=%v, want not exist", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	waited = true
	if !optionalProcessGone(pid) {
		t.Fatal("exited child after Wait reported not gone")
	}
	markerPath = writeStaleOptionalMarker(t, pendingDir, pid)
	if optionalMarkerLive(t, pendingDir, markerPath) {
		t.Fatal("stale marker for released child reported live")
	}
	if _, err := os.Stat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("stale marker stat err=%v, want not exist", err)
	}
}
