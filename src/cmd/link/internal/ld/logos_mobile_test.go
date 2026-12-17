// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"slices"
	"testing"
)

func TestLogosAndroidLinkerArgs(t *testing.T) {
	cases := []struct {
		name    string
		goos    string
		ptrSize int
		argv    []string
		want    []string
	}{
		{
			name:    "android 64-bit appends 16KB max-page-size",
			goos:    "android",
			ptrSize: 8,
			argv:    []string{"clang", "-shared"},
			want:    []string{"clang", "-shared", "-Wl,-z,max-page-size=16384"},
		},
		{
			name:    "android 32-bit unchanged",
			goos:    "android",
			ptrSize: 4,
			argv:    []string{"clang", "-shared"},
			want:    []string{"clang", "-shared"},
		},
		{
			name:    "linux 64-bit unchanged",
			goos:    "linux",
			ptrSize: 8,
			argv:    []string{"clang", "-shared"},
			want:    []string{"clang", "-shared"},
		},
		{
			name:    "caller override preserved",
			goos:    "android",
			ptrSize: 8,
			argv:    []string{"clang", "-Wl,-z,max-page-size=65536"},
			want:    []string{"clang", "-Wl,-z,max-page-size=65536"},
		},
		{
			name:    "comma-joined -Wl max-page-size override preserved",
			goos:    "android",
			ptrSize: 8,
			argv:    []string{"clang", "-Wl,--build-id=none,-z,max-page-size=4096"},
			want:    []string{"clang", "-Wl,--build-id=none,-z,max-page-size=4096"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := logosAndroidLinkerArgs(tc.goos, tc.ptrSize, slices.Clone(tc.argv))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("logosAndroidLinkerArgs(%q, %d, %v) = %v, want %v", tc.goos, tc.ptrSize, tc.argv, got, tc.want)
			}
		})
	}
}

func TestLogosELFRoundForOS(t *testing.T) {
	if got := logosELFRoundForOS("android", 4096); got != 16384 {
		t.Fatalf("logosELFRoundForOS(android, 4096) = %d, want 16384", got)
	}
	if got := logosELFRoundForOS("android", 65536); got != 65536 {
		t.Fatalf("logosELFRoundForOS(android, 65536) = %d, want 65536", got)
	}
	if got := logosELFRoundForOS("linux", 4096); got != 4096 {
		t.Fatalf("logosELFRoundForOS(linux, 4096) = %d, want 4096", got)
	}
}
