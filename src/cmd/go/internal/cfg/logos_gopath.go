// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// LogosGOPATHInjected distinguishes an exported default or saved value from
// an operating-system override when env -w checks for conflicts.
var LogosGOPATHInjected bool

// SetLogosGOPATH runs after -C, before telemetry or invoke saves OrigEnv.
// As with the go default, a default that is the running toolchain root
// does not apply. The command exports an absolute effective GOPATH.
func SetLogosGOPATH(root fs.FileInfo) {
	if !GOPATHChanged {
		if info, err := os.Stat(BuildContext.GOPATH); err == nil && os.SameFile(info, root) {
			GoPathError = "cannot set GOROOT as GOPATH"
			BuildContext.GOPATH = Getenv("GOPATH")
			GOPATHChanged = BuildContext.GOPATH != ""
			GOMODCACHE, GOMODCACHEChanged = EnvOrAndChanged("GOMODCACHE", gopathDir("pkg/mod"))
			SumdbDir = gopathDir("pkg/sumdb")
		}
	}
	if path, ok := exportableGOPATH(BuildContext.GOPATH); ok && os.Getenv("GOPATH") == "" {
		os.Setenv("GOPATH", path)
		LogosGOPATHInjected = true
	}
}

func exportableGOPATH(list string) (string, bool) {
	var entries []string
	for _, p := range filepath.SplitList(list) {
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "~") || !filepath.IsAbs(p) {
			return "", false
		}
		entries = append(entries, p)
	}
	if len(entries) == 0 {
		return "", false
	}
	return strings.Join(entries, string(filepath.ListSeparator)), true
}
