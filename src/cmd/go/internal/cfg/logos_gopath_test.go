// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const forceHostHelperEnv = "LOGOS_CFG_FORCEHOST_HELPER"

// TestForceHostGOPATH runs TestForceHostHelper in a fresh process. cfg reads
// the environment and the user env file once, at package init, so an in-process
// test cannot isolate them.
func TestForceHostGOPATH(t *testing.T) {
	for _, mode := range []string{"logos", "go"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestForceHostHelper$")
			cmd.Env = forceHostEnv(home, mode)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("helper process: %v\n%s", err, out)
			}
			want := "GOPATH before=\"\" after=\"\""
			if mode == "go" {
				want = fmt.Sprintf("GOPATH before=\"\" after=%q", filepath.Join(home, "go"))
			}
			if !strings.Contains(string(out), want) {
				t.Errorf("helper output does not contain %s:\n%s", want, out)
			}
		})
	}
}

// forceHostEnv is the whole environment of the helper: every home key is set,
// GOENV is off, and no GOPATH or other GO variable is inherited.
func forceHostEnv(home, mode string) []string {
	return []string{
		forceHostHelperEnv + "=" + mode,
		"GOENV=off",
		"GOROOT=" + filepath.Join(home, "LoGOs"),
		"HOME=" + home,
		"USERPROFILE=" + home,
		"home=" + home,
		"PATH=" + os.Getenv("PATH"),
	}
}

func TestForceHostHelper(t *testing.T) {
	mode := os.Getenv(forceHostHelperEnv)
	if mode == "" {
		t.Skip("run by TestForceHostGOPATH")
	}
	if err := os.Mkdir(GOROOT, 0o755); err != nil {
		t.Fatal(err)
	}
	DirectLogos = mode == "logos"
	BuildContext = defaultContext()
	if DirectLogos {
		fi, err := os.Stat(GOROOT)
		if err != nil {
			t.Fatal(err)
		}
		SetLogosGOPATH(fi)
	} else {
		// main clears a relative inferred GOPATH; this is the state it leaves.
		BuildContext.GOPATH, GOPATHChanged = "", false
	}
	before := BuildContext.GOPATH
	ForceHost()
	fmt.Printf("GOPATH before=%q after=%q\n", before, BuildContext.GOPATH)
}

func TestExportableGOPATH(t *testing.T) {
	sep := string(filepath.ListSeparator)
	a := t.TempDir()
	b := t.TempDir()
	tests := []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{name: "empty string", in: "", want: "", ok: false},
		{name: "separators only", in: sep + sep, want: "", ok: false},
		{name: "single absolute dir", in: a, want: a, ok: true},
		{name: "leading/middle/trailing empty elements", in: sep + a + sep + sep + b + sep, want: a + sep + b, ok: true},
		{name: "absolute plus relative", in: a + sep + "rel", want: "", ok: false},
		{name: "empty plus tilde", in: sep + "~/gopath", want: "", ok: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := exportableGOPATH(tc.in)
			if got != tc.want || ok != tc.ok {
				t.Errorf("exportableGOPATH(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}
