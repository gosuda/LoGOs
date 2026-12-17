// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"internal/buildcfg"
	"strings"
)

// android64MaxPageSize is the 16 KiB ELF PT_LOAD alignment required by
// Android 15+ on 64-bit ABIs (arm64-v8a and x86_64).
const android64MaxPageSize = 16384

// LogosDefaultELFRound returns the default ELF segment rounding size for
// internal linking, raising sub-16 KiB defaults to 16 KiB on GOOS=android.
func LogosDefaultELFRound(def int64) int64 {
	return logosELFRoundForOS(buildcfg.GOOS, def)
}

func logosELFRoundForOS(goos string, def int64) int64 {
	if goos == "android" && def < android64MaxPageSize {
		return android64MaxPageSize
	}
	return def
}

// logosAndroidLinkerArgs appends -Wl,-z,max-page-size=16384 to external
// linker invocations for 64-bit GOOS=android targets unless the caller
// already specified an explicit max-page-size flag.
func logosAndroidLinkerArgs(goos string, ptrSize int, argv []string) []string {
	if goos != "android" || ptrSize != 8 {
		return argv
	}
	for _, arg := range argv {
		if strings.Contains(arg, "max-page-size=") {
			return argv
		}
	}
	return append(argv, "-Wl,-z,max-page-size=16384")
}
