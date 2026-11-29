// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "testing"

// TestModKeepsAPIInventory pins the module-archive omission list: no
// pattern may remove the Go API inventory the fork's eject portability
// verifier reads from GOROOT/api. A module-installed toolchain must
// verify instead of silently skipping the check.
func TestModKeepsAPIInventory(t *testing.T) {
	inventory := []string{
		"api/go1.txt",
		"api/go1.27.txt",
		"api/except.txt",
	}
	for _, pattern := range modOmit {
		for _, name := range inventory {
			match, err := amatch(pattern, name)
			if err != nil {
				t.Fatalf("bad modOmit pattern %q: %v", pattern, err)
			}
			if match {
				t.Fatalf("modOmit pattern %q removes API inventory %q; api/** must ship in the module archive", pattern, name)
			}
		}
	}
}
