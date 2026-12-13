// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package testenv

import (
	"os"
	"testing"
)

// RunWithTempGOPATH runs a package's toolchain fixtures with a private
// GOPATH, including commands started by parallel tests and test helpers.
func RunWithTempGOPATH(m *testing.M) {
	dir, err := os.MkdirTemp("", "logos-test-gopath-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	if err := os.Setenv("GOPATH", dir); err != nil {
		panic(err)
	}
	m.Run()
}
