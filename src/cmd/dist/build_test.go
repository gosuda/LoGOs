// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"internal/platform"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestMustLinkExternal verifies that the mustLinkExternal helper
// function matches internal/platform.MustLinkExternal.
func TestMustLinkExternal(t *testing.T) {
	for _, goos := range okgoos {
		for _, goarch := range okgoarch {
			for _, cgoEnabled := range []bool{true, false} {
				got := mustLinkExternal(goos, goarch, cgoEnabled)
				want := platform.MustLinkExternal(goos, goarch, cgoEnabled)
				if got != want {
					t.Errorf("mustLinkExternal(%q, %q, %v) = %v; want %v", goos, goarch, cgoEnabled, got, want)
				}
			}
		}
	}
}

func TestRequiredBootstrapVersion(t *testing.T) {
	testCases := map[string]string{
		"1.22": "1.20",
		"1.23": "1.20",
		"1.24": "1.22",
		"1.25": "1.22",
		"1.26": "1.24",
		"1.27": "1.24",
	}

	for v, want := range testCases {
		if got := requiredBootstrapVersion(v); got != want {
			t.Errorf("requiredBootstrapVersion(%v): got %v, want %v", v, got, want)
		}
	}
}

func TestNoSourceFileNamedLikeATest(t *testing.T) {
	err := filepath.WalkDir(filepath.Join(runtime.GOROOT(), "src", "cmd"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && name == "testdata" {
			return filepath.SkipDir
		}
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") && strings.Contains(name, "_test") {
			t.Errorf("%s: shouldbuild omits every file whose name contains _test", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestBootstrapCommandSelection verifies that the toolchain-only
// pass precedes the final tools pass. Selection is unconditional
// and takes no experiment input, so unset-default and explicit-"none"
// builds get the same separation by construction.
// The non-release bootstrap checkNotStale run remains the
// integration gate for this selection.
func TestBootstrapCommandSelection(t *testing.T) {
	toolchainSet := slices.Clone(toolchain)
	slices.Sort(toolchainSet)
	toolsSet := slices.Clone(toolsToInstall)
	slices.Sort(toolsSet)

	check := func(t *testing.T, stage string, args, want []string, forced bool) {
		t.Helper()
		if want == nil {
			if args != nil {
				t.Errorf("%s: unnecessary install %v", stage, args)
			}
			return
		}
		if len(args) == 0 {
			t.Errorf("%s: expected install of %v, got none", stage, want)
			return
		}
		got := args
		if forced {
			if args[0] != "-a" {
				t.Errorf("%s: expected forced install (-a), got %v", stage, args)
				return
			}
			got = args[1:]
		} else if slices.Contains(args, "-a") {
			t.Errorf("%s: unexpected forced install (-a), got %v", stage, args)
			return
		}
		gotSet := slices.Clone(got)
		slices.Sort(gotSet)
		if !slices.Equal(gotSet, want) {
			t.Errorf("%s: installing %v, want exactly %v", stage, gotSet, want)
		}
	}

	for _, tt := range []struct {
		name  string
		cross bool
	}{
		{"native", false},
		{"cross", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GODEBUG", "")
			stage3, host, target := bootstrapInstallArgs(tt.cross)
			check(t, "stage3", stage3, toolchainSet, true)
			check(t, "host", host, toolsSet, false)
			wantTarget := toolsSet
			if !tt.cross {
				wantTarget = nil
			}
			check(t, "target", target, wantTarget, false)
		})
	}
}

// Toolchain2 uses PGO, so even cmd/preprofile must be available in toolchain1.
func TestToolchainIsBootstrapped(t *testing.T) {
	for _, tool := range toolchain {
		if !slices.Contains(bootstrapDirs, tool) {
			t.Errorf("%s is in toolchain but not bootstrapDirs", tool)
		}
	}
}

// TestBootstrapInstallGoRootArchives verifies that std archives are
// installed only on explicit installgoroot=all, only in the final install
// (native host or cross target), and that the last GODEBUG value wins.
func TestBootstrapInstallGoRootArchives(t *testing.T) {
	toolchainSet := slices.Clone(toolchain)
	slices.Sort(toolchainSet)
	stage3Want := append([]string{"-a"}, toolchainSet...)
	toolsSet := slices.Clone(toolsToInstall)
	slices.Sort(toolsSet)
	toolsWithStdSet := append(slices.Clone(toolsSet), "std")
	slices.Sort(toolsWithStdSet)

	countOf := func(list []string, want string) int {
		n := 0
		for _, s := range list {
			if s == want {
				n++
			}
		}
		return n
	}

	check := func(t *testing.T, stage string, args, want []string) {
		t.Helper()
		if want == nil {
			if args != nil {
				t.Errorf("%s: unexpected install %v, want none", stage, args)
			}
			return
		}
		gotSet := slices.Clone(args)
		slices.Sort(gotSet)
		wantSet := slices.Clone(want)
		slices.Sort(wantSet)
		if !slices.Equal(gotSet, wantSet) {
			t.Errorf("%s: installing %v, want exactly %v", stage, gotSet, wantSet)
		}
	}

	for _, tt := range []struct {
		name    string
		cross   bool
		godebug string
		wantStd bool
	}{
		{"native/default", false, "", false},
		{"native/installgoroot=all", false, "installgoroot=all", true},
		{"native/installgoroot=all,installgoroot=0", false, "installgoroot=all,installgoroot=0", false},
		{"native/installgoroot=0,installgoroot=all", false, "installgoroot=0,installgoroot=all", true},
		{"cross/default", true, "", false},
		{"cross/installgoroot=all", true, "installgoroot=all", true},
		{"cross/installgoroot=all,installgoroot=0", true, "installgoroot=all,installgoroot=0", false},
		{"cross/installgoroot=0,installgoroot=all", true, "installgoroot=0,installgoroot=all", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GODEBUG", tt.godebug)
			stage3, host, target := bootstrapInstallArgs(tt.cross)

			check(t, "stage3", stage3, stage3Want)
			if got := countOf(stage3, "std"); got != 0 {
				t.Errorf("stage3: contains %d %q entries, want 0: %v", got, "std", stage3)
			}

			wantHost := toolsSet
			if !tt.cross && tt.wantStd {
				wantHost = toolsWithStdSet
			}
			check(t, "host", host, wantHost)

			var wantTarget []string
			if tt.cross {
				wantTarget = toolsSet
				if tt.wantStd {
					wantTarget = toolsWithStdSet
				}
			}
			check(t, "target", target, wantTarget)

			wantHostStd := 0
			if !tt.cross && tt.wantStd {
				wantHostStd = 1
			}
			if got := countOf(host, "std"); got != wantHostStd {
				t.Errorf("host: contains %d %q entries, want %d: %v", got, "std", wantHostStd, host)
			}
			wantTargetStd := 0
			if tt.cross && tt.wantStd {
				wantTargetStd = 1
			}
			if got := countOf(target, "std"); got != wantTargetStd {
				t.Errorf("target: contains %d %q entries, want %d: %v", got, "std", wantTargetStd, target)
			}
		})
	}
}

// TestBootstrapInstallSelection verifies that bootstrapInstallSelection
// reports installStd based on the rightmost installgoroot GODEBUG
// setting, that stage3 installs the toolchain with -a, that host (and
// target when cross-compiling) installs exactly toolsToInstall, and
// that no stage's install contains "std".
func TestBootstrapInstallSelection(t *testing.T) {
	toolchainSet := slices.Clone(toolchain)
	slices.Sort(toolchainSet)
	stage3Want := append([]string{"-a"}, toolchainSet...)
	slices.Sort(stage3Want)
	toolsSet := slices.Clone(toolsToInstall)
	slices.Sort(toolsSet)

	countOf := func(list []string, want string) int {
		n := 0
		for _, s := range list {
			if s == want {
				n++
			}
		}
		return n
	}

	check := func(t *testing.T, stage string, args, want []string) {
		t.Helper()
		gotSet := slices.Clone(args)
		slices.Sort(gotSet)
		wantSet := slices.Clone(want)
		slices.Sort(wantSet)
		if !slices.Equal(gotSet, wantSet) {
			t.Errorf("%s: installing %v, want exactly %v", stage, gotSet, wantSet)
		}
	}

	for _, tt := range []struct {
		name    string
		cross   bool
		godebug string
		wantStd bool
	}{
		{"native/default", false, "", false},
		{"native/installgoroot=all", false, "installgoroot=all", true},
		{"native/installgoroot=all,installgoroot=0", false, "installgoroot=all,installgoroot=0", false},
		{"cross/default", true, "", false},
		{"cross/installgoroot=all", true, "installgoroot=all", true},
		{"cross/installgoroot=all,installgoroot=0", true, "installgoroot=all,installgoroot=0", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GODEBUG", tt.godebug)
			stage3, host, target, installStd := bootstrapInstallSelection(tt.cross)

			if installStd != tt.wantStd {
				t.Errorf("installStd = %v, want %v (GODEBUG=%q)", installStd, tt.wantStd, tt.godebug)
			}

			check(t, "stage3", stage3, stage3Want)
			check(t, "host", host, toolsSet)
			if tt.cross {
				check(t, "target", target, toolsSet)
			} else if target != nil {
				t.Errorf("target: installing %v, want nil", target)
			}

			if got := countOf(stage3, "std"); got != 0 {
				t.Errorf("stage3: contains %d %q entries, want 0: %v", got, "std", stage3)
			}
			if got := countOf(host, "std"); got != 0 {
				t.Errorf("host: contains %d %q entries, want 0: %v", got, "std", host)
			}
			if got := countOf(target, "std"); got != 0 {
				t.Errorf("target: contains %d %q entries, want 0: %v", got, "std", target)
			}
		})
	}
}
