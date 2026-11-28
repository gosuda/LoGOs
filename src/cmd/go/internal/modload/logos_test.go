// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package modload

import "testing"

// TestLogosCandidatesModuleUnit proves the import trigger counts modules,
// not directories: two LoGOs-only directories of one dependency module are
// one candidate, while directories of two modules are two.
func TestLogosCandidatesModuleUnit(t *testing.T) {
	var one logosCandidates
	one.add("example.com/m", "/m/a")
	one.add("example.com/m", "/m/b")
	if _, ok := one.single(); !ok {
		t.Errorf("single() with two directories of one module = false, want true")
	}

	var two logosCandidates
	two.add("example.com/m", "/m/a")
	two.add("example.com/n", "/n/b")
	if _, ok := two.single(); ok {
		t.Errorf("single() with two modules = true, want false")
	}
}
