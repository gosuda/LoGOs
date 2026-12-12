// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// logosGOPATH returns the default GOPATH of the logos command: the LoGOs
// directory in the home directory. The go command keeps $HOME/go, so the
// two commands keep separate module caches, installed commands, and
// checksum database state. defaultContext passes the result to
// EnvOrAndChanged, so an explicit GOPATH wins with the usual precedence.
//
// The default is never the toolchain root. When no GOPATH is set and the
// LoGOs directory is the GOROOT directory, reached through a symbolic link
// or a case variant of its name on a case-insensitive file system,
// logosGOPATH sets GoPathError and returns "", so that nothing is written
// into the toolchain tree.
func logosGOPATH() string {
	env := "HOME"
	if runtime.GOOS == "windows" {
		env = "USERPROFILE"
	} else if runtime.GOOS == "plan9" {
		env = "home"
	}
	home := os.Getenv(env)
	if home == "" {
		GoPathError = fmt.Sprintf("%s is not set; logos needs it for the default GOPATH", env)
		return ""
	}
	def := filepath.Join(home, "LoGOs")
	if Getenv("GOPATH") == "" && isSameDir(def, Getenv("GOROOT")) {
		GoPathError = fmt.Sprintf("default GOPATH %s is the logos toolchain root (GOROOT); set GOPATH, or keep the LoGOs checkout in another directory", def)
		return ""
	}
	return def
}

// LogosGoPathReason returns ": " and GoPathError when the logos command
// runs with no GOPATH because its default is unavailable, so that an error
// about a missing GOPATH location says why. It returns "" for the go
// command, whose messages stay unchanged.
func LogosGoPathReason() string {
	if !Logos || GoPathError == "" || BuildContext.GOPATH != "" {
		return ""
	}
	return ": " + GoPathError
}
