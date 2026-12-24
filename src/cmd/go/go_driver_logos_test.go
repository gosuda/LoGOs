// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"bytes"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogosGoDriver(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	dir := logosJSONFixture(t, map[string]string{
		"nested module/go.mod": "module example.com/nested\n\ngo 1.27\n",
		"nested module/p.go":   "package p\n",
	})
	type result struct {
		status         int
		stdout, stderr string
	}
	run := func(t *testing.T, driver string, args ...string) result {
		t.Helper()
		cmd := exec.Command(driver, args...)
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), "PATH=", "GOTOOLCHAIN=local", "GOPROXY=off", "GOWORK=off", "GOFLAGS=", "GOENV=off")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil && (cmd.ProcessState == nil || !cmd.ProcessState.Exited()) {
			t.Fatalf("%v: %v", cmd.Args, err)
		}
		return result{cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()}
	}

	if direct := run(t, testLogos, "help", "build"); direct.status != 0 || !strings.Contains(direct.stdout, "-pedantic") {
		t.Fatalf("logos help build lost LoGOs flags: %+v", direct)
	}
	t.Run("ExeSuffix", func(t *testing.T) {
		data, err := os.ReadFile(testLogos)
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(t.TempDir(), "logos.exe")
		if err := os.WriteFile(exe, data, 0o777); err != nil {
			t.Fatal(err)
		}
		got := run(t, exe, "go", "help", "build")
		want := run(t, testGo, "help", "build")
		if got != want {
			t.Errorf("logos.exe go help build: %+v; plain go help build: %+v", got, want)
		}
	})
	for _, tc := range []struct {
		name   string
		args   []string
		status int
	}{
		{"NoArgs", nil, 2},
		{"ShortHelp", []string{"-h"}, 2},
		{"Version", []string{"version"}, 0},
		{"Help", []string{"help", "build"}, 0},
		{"Chdir", []string{"-C", "nested module", "list", "-f", "{{.ImportPath}} {{.Name}}", "."}, 0},
		{"CommandChdir", []string{"env", "-C=nested module", "GOMOD"}, 0},
		{"Unknown", []string{"not-a-command"}, 2},
		{"Flag", []string{"-flags"}, 2},
		{"MissingDir", []string{"-C", "missing", "version"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := run(t, testGo, tc.args...)
			if want.status != tc.status || (tc.name == "Help" && strings.Contains(want.stdout, "-pedantic")) {
				t.Fatalf("unexpected plain go behavior: %+v", want)
			}
			if got := run(t, testLogos, append([]string{"go"}, tc.args...)...); got != want {
				t.Errorf("logos go %q: %+v; plain go: %+v", tc.args, got, want)
			}
		})
	}
}
