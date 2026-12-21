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
