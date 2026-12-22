// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package eject

import (
	"fmt"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEjectOutRejectsWorkingDirectory(t *testing.T) {
	const (
		childDir = "LOGOS_TEST_EJECT_CWD_DIR"
		childOut = "LOGOS_TEST_EJECT_CWD_OUT"
	)
	if dir := os.Getenv(childDir); dir != "" {
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		checkEjectOut(os.Getenv(childOut))
		fmt.Println("accepted")
		return
	}
	refuse := func(t *testing.T, dir, out string) {
		t.Helper()
		cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^TestEjectOutRejectsWorkingDirectory$")
		cmd.Env = append(cmd.Environ(), childDir+"="+dir, childOut+"="+out)
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "destination is the working directory") || strings.Contains(string(output), "accepted") {
			t.Errorf("eject = %v, want working directory refusal\n%s", err, output)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("working directory gained entries: %v", entries)
		}
	}
	t.Run("Dot", func(t *testing.T) {
		refuse(t, t.TempDir(), ".")
	})
	t.Run("SymlinkAlias", func(t *testing.T) {
		dir := t.TempDir()
		link := filepath.Join(t.TempDir(), "out")
		if err := os.Symlink(dir, link); err != nil {
			t.Skipf("symlink: %v", err)
		}
		refuse(t, dir, link)
	})
}
