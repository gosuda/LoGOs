// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"go/build"
	"path/filepath"
)

// CheckLogosGOPATH applies the rule of the go default to the logos
// default: when the LoGOs directory in the home directory is the toolchain
// root, under any spelling, the command has no default GOPATH. main calls
// it once, after the -C flag has changed the working directory, so a
// relative GOROOT names the root that the command runs with. The settings
// that derive from GOPATH are then computed again without a default, so an
// explicit GOPATH counts as changed whatever its value.
func CheckLogosGOPATH() {
	if !Logos || logosRelaunchedFromGo {
		return
	}
	def := gopath(build.Context{})
	root, err := filepath.Abs(GOROOT)
	if def == "" || err != nil || !isSameDir(def, root) {
		return
	}
	GoPathError = "cannot set GOROOT as GOPATH"
	BuildContext.GOPATH = Getenv("GOPATH")
	GOPATHChanged = BuildContext.GOPATH != ""
	GOMODCACHE, GOMODCACHEChanged = EnvOrAndChanged("GOMODCACHE", gopathDir("pkg/mod"))
	SumdbDir = gopathDir("pkg/sumdb")
}
