// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import "testing"

func TestLogosShouldPruneSymtabName(t *testing.T) {
	prune := []string{
		"main..stmp_0",
		"example.com/pkg..stmp_42",
		"main.run.arginfo0",
		"main.run.arginfo1",
		"main.run.argliveinfo",
		"main.run.wrapnil",
		"main.run.stkobj",
		"main.run.opendefer",
		"example.com/pkg..inittask",
		"example.com/pkg. generic..dict.int",
		"example.com/pkg.map.init.0",
		"$f64.3ff0000000000000",
		"$f32.3f800000",
		"gclocals·1234abcd",
		"gcargs·5678ef01",
	}
	for _, name := range prune {
		if !logosShouldPruneSymtabName(name) {
			t.Errorf("logosShouldPruneSymtabName(%q) = false, want true", name)
		}
	}

	keep := []string{
		"main.GlobalCounter",
		"example.com/pkg.DefaultConfig",
		"runtime.buildVersion",
		"runtime.modinfo",
		"runtime..inittask",
		"go:buildid",
		"go:buildinfo",
		"go:buildinfo.ref",
	}
	for _, name := range keep {
		if logosShouldPruneSymtabName(name) {
			t.Errorf("logosShouldPruneSymtabName(%q) = true, want false", name)
		}
	}
}
