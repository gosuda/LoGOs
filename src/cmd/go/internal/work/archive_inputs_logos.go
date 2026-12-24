// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows

package work

import (
	"fmt"
	"go/build"
	"io/fs"

	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/load"
)

func freshArchiveBuild(p *load.Package) (*build.Package, error) {
	ctxt := cfg.BuildContext
	if p.Internal.CmdlineFiles {
		ctxt.UseAllFiles = true
		namedFiles := make([]fs.FileInfo, len(p.Match))
		for i, file := range p.Match {
			fi, err := fsys.Stat(file)
			if err != nil {
				return nil, err
			}
			if fi.IsDir() {
				return nil, fmt.Errorf("%s is a directory, should be a Go file", file)
			}
			namedFiles[i] = fi
		}
		ctxt.ReadDir = func(string) ([]fs.FileInfo, error) { return namedFiles, nil }
	}
	return ctxt.ImportDir(p.Dir, 0)
}
