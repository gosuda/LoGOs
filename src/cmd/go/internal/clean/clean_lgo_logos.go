// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clean

import (
	"cmd/go/internal/cfg"
	"internal/logosfile"
	"strings"
)

// logosMarkCleanTargets marks potential build and test binaries derived from
// standalone LoGOs source files (.lgo and its recognized source aliases) in a
// package directory when running in LoGOs mode, mirroring go clean's handling
// of .go and _test.go files without affecting plain Go packages.
func logosMarkCleanTargets(name string, toRemove map[string]bool) {
	if !cfg.Logos {
		return
	}
	stem, _, ok := logosfile.Split(name)
	if !ok || stem == "" {
		return
	}
	if base, found := strings.CutSuffix(stem, "_test"); found && base != "" {
		toRemove[base+".test"] = true
		toRemove[base+".test.exe"] = true
	}
	toRemove[stem] = true
	toRemove[stem+".exe"] = true
}
