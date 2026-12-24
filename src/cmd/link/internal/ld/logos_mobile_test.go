// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"slices"
	"testing"
)

func TestLogosAndroidExtldflags(t *testing.T) {
	cases := []struct {
		name       string
		goos       string
		ptrSize    int
		extld      []string
		cgoFlags   []string
		extldflags []string
		want       []string
	}{
		{
			name:       "android 64-bit appends 16KB max-page-size",
			goos:       "android",
			ptrSize:    8,
			extld:      []string{"clang"},
			extldflags: []string{"-shared"},
			want:       []string{"-shared", "-Wl,-z,max-page-size=16384"},
		},
		{
			name:       "android 32-bit unchanged",
			goos:       "android",
			ptrSize:    4,
			extld:      []string{"clang"},
			extldflags: []string{"-shared"},
			want:       []string{"-shared"},
		},
		{
			name:       "linux 64-bit unchanged",
			goos:       "linux",
			ptrSize:    8,
			extld:      []string{"clang"},
			extldflags: []string{"-shared"},
			want:       []string{"-shared"},
		},
		{
			name:       "caller -extldflags override preserved",
			goos:       "android",
			ptrSize:    8,
			extld:      []string{"clang"},
			extldflags: []string{"-Wl,-z,max-page-size=65536"},
			want:       []string{"-Wl,-z,max-page-size=65536"},
		},
		{
			name:       "comma-joined -Wl max-page-size override preserved",
			goos:       "android",
			ptrSize:    8,
			extld:      []string{"clang"},
			extldflags: []string{"-Wl,--build-id=none,-z,max-page-size=4096"},
			want:       []string{"-Wl,--build-id=none,-z,max-page-size=4096"},
		},
		{
			name:       "cgo LDFLAGS override preserved",
			goos:       "android",
			ptrSize:    8,
			extld:      []string{"clang"},
			cgoFlags:   []string{"-Wl,-z,max-page-size=32768"},
			extldflags: []string{"-shared"},
			want:       []string{"-shared"},
		},
		{
			name:       "CC/extld wrapper override preserved",
			goos:       "android",
			ptrSize:    8,
			extld:      []string{"clang", "-Wl,-z,max-page-size=32768"},
			extldflags: nil,
			want:       nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := logosAndroidExtldflags(tc.goos, tc.ptrSize, tc.extld, tc.cgoFlags, tc.extldflags)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("logosAndroidExtldflags(%q, %d, %v, %v, %v) = %v, want %v",
					tc.goos, tc.ptrSize, tc.extld, tc.cgoFlags, tc.extldflags, got, tc.want)
			}
		})
	}
}

func TestLogosELFRoundForTarget(t *testing.T) {
	if got := logosELFRoundForTarget("android", 8, 4096); got != 16384 {
		t.Fatalf("logosELFRoundForTarget(android, 8, 4096) = %d, want 16384", got)
	}
	if got := logosELFRoundForTarget("android", 4, 4096); got != 4096 {
		t.Fatalf("logosELFRoundForTarget(android, 4, 4096) = %d, want 4096", got)
	}
	if got := logosELFRoundForTarget("android", 8, 65536); got != 65536 {
		t.Fatalf("logosELFRoundForTarget(android, 8, 65536) = %d, want 65536", got)
	}
	if got := logosELFRoundForTarget("linux", 8, 4096); got != 4096 {
		t.Fatalf("logosELFRoundForTarget(linux, 8, 4096) = %d, want 4096", got)
	}
}
