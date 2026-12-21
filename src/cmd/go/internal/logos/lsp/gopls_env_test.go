// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"runtime"
	"slices"
	"strings"
	"testing"
)

func runningPathKeyAndSep() (string, string) {
	switch runtime.GOOS {
	case "windows":
		return "PATH", ";"
	case "plan9":
		return "path", "\x00"
	default:
		return "PATH", ":"
	}
}

func TestGoplsEnvPrependsToolchainBin(t *testing.T) {
	pathKey, sep := runningPathKeyAndSep()
	inherited := "/usr/bin" + sep + "/bin"
	env := []string{pathKey + "=" + inherited, "FOO=bar"}
	got := goplsEnv(env, "/x/bin")
	if !slices.Contains(got, "FOO=bar") {
		t.Fatalf("gopls env drops unrelated vars: %q", got)
	}
	pathCount := 0
	for _, kv := range got {
		if rest, ok := strings.CutPrefix(kv, pathKey+"="); ok {
			pathCount++
			wantPrefix := "/x/bin" + sep
			if !strings.HasPrefix(rest, wantPrefix) {
				t.Fatalf("gopls PATH = %q, want prefix %q", rest, wantPrefix)
			}
		}
	}
	if pathCount != 1 {
		t.Fatalf("gopls env has %d PATH entries, want exactly 1: %q", pathCount, got)
	}
}

func TestGoplsEnvForGOOSWindowsPathKey(t *testing.T) {
	const inherited = `C:\Windows\system32;C:\Windows`
	env := []string{"Path=" + inherited, "FOO=bar"}

	got := goplsEnvForGOOS(env, "/x/bin", "windows")
	if !slices.Contains(got, "FOO=bar") {
		t.Fatalf("gopls env drops unrelated vars: %q", got)
	}
	pathCount := 0
	for _, kv := range got {
		key, value, ok := strings.Cut(kv, "=")
		if !ok || !strings.EqualFold(key, "PATH") {
			continue
		}
		pathCount++
		if key != "PATH" {
			t.Fatalf("gopls env PATH key = %q, want canonical %q: %q", key, "PATH", got)
		}
		want := "/x/bin;" + inherited
		if value != want {
			t.Fatalf("gopls PATH = %q, want %q", value, want)
		}
	}
	if pathCount != 1 {
		t.Fatalf("gopls env has %d PATH entries, want exactly 1: %q", pathCount, got)
	}

	got = goplsEnvForGOOS(env, "/x/bin", "linux")
	if !slices.Contains(got, "Path="+inherited) {
		t.Fatalf("non-windows gopls env rewrites Path entry: %q", got)
	}
	if !slices.Contains(got, "PATH=/x/bin") {
		t.Fatalf("non-windows gopls env missing PATH=/x/bin: %q", got)
	}
}

func TestGoplsEnvForGOOSPlan9PathKey(t *testing.T) {
	got := goplsEnvForGOOS([]string{"path=/bin", "FOO=bar"}, "/x/bin", "plan9")
	if !slices.Contains(got, "FOO=bar") {
		t.Fatalf("gopls env drops unrelated vars: %q", got)
	}
	if !slices.Contains(got, "path=/x/bin\x00/bin") {
		t.Fatalf("plan9 gopls env PATH = %q, want %q present", got, "path=/x/bin\x00/bin")
	}
	pathCount := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "PATH=") {
			t.Fatalf("plan9 gopls env has uppercase PATH entry: %q", got)
		}
		if strings.HasPrefix(kv, "path=") {
			pathCount++
		}
	}
	if pathCount != 1 {
		t.Fatalf("plan9 gopls env has %d path entries, want exactly 1: %q", pathCount, got)
	}
}
