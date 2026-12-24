// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"internal/buildcfg"
	"slices"
	"strings"
)

// android64MaxPageSize is the 16 KiB ELF PT_LOAD alignment required by
// Android 15+ on 64-bit ABIs (arm64-v8a and x86_64).
const android64MaxPageSize = 16384

// LogosDefaultELFRound returns the default ELF segment rounding size for
// internal linking, raising sub-16 KiB defaults to 16 KiB on 64-bit
// GOOS=android targets.
func LogosDefaultELFRound(ptrSize int, def int64) int64 {
	return logosELFRoundForTarget(buildcfg.GOOS, ptrSize, def)
}

func logosELFRoundForTarget(goos string, ptrSize int, def int64) int64 {
	if goos == "android" && ptrSize == 8 && def < android64MaxPageSize {
		return android64MaxPageSize
	}
	return def
}

// logosAndroidExtldflags appends -Wl,-z,max-page-size=16384 to external linker
// flags for 64-bit GOOS=android targets unless the external linker command,
// cgo LDFLAGS, or caller -extldflags already specify an explicit max-page-size.
func logosAndroidExtldflags(goos string, ptrSize int, extld, cgoFlags, extldflags []string) []string {
	if goos != "android" || ptrSize != 8 {
		return extldflags
	}
	if hasMaxPageSizeArg(extld) || hasMaxPageSizeArg(cgoFlags) || hasMaxPageSizeArg(extldflags) {
		return extldflags
	}
	out := slices.Clone(extldflags)
	return append(out, "-Wl,-z,max-page-size=16384")
}

func hasMaxPageSizeArg(args []string) bool {
	for _, arg := range args {
		if strings.Contains(arg, "max-page-size=") {
			return true
		}
	}
	return false
}
