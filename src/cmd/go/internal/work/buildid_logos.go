// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"slices"
	"strings"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/str"
)

func logosReportsBuildID(f []string) bool {
	return strings.HasPrefix(f[len(f)-1], "buildID=")
}

func logosEjectNoCache(a *Action) bool {
	if a == nil || a.Package == nil {
		return false
	}
	return a.Package.Internal.LogosEject || slices.ContainsFunc(a.Package.Internal.Gcflags, logosEjectFlag)
}

func logosEjectFlag(f string) bool {
	return strings.HasPrefix(f, "-logos.eject=")
}

func logosNoCacheReason(a *Action) string {
	if logosEjectNoCache(a) {
		return "logos eject in use"
	}
	if a != nil && a.Package != nil && a.Package.Internal.LogosNext {
		return "logos next in use"
	}
	return ""
}

func (b *Builder) cacheLinkExecutable(a *Action, target string, dc *cache.DiskCache) {
	if a == nil || a.Mode != "link" || dc == nil || !(a.CacheExecutable || a.CacheExecutableOptional) {
		return
	}
	a.cachedExecutable = ""
	r, err := os.Open(target)
	if err != nil {
		return
	}
	defer r.Close()
	if a.output == nil {
		panic("internal error: a.output not set")
	}
	name := "executable"
	if a.Package != nil {
		name = a.Package.Internal.ExeName
		if name == "" {
			name = a.Package.DefaultExecName()
		}
	}
	var outputID cache.OutputID
	if a.CacheExecutable {
		outputID, _, err = dc.PutExecutable(a.actionID, name+cfg.ExeSuffix, r)
	} else {
		outputID, _, err = dc.PutExecutableOptional(a.actionID, name+cfg.ExeSuffix, r)
	}
	if err != nil {
		return
	}
	a.cachedExecutable = dc.OutputFile(outputID)
	if cfg.BuildX && b != nil {
		b.Shell(a).ShowCmd("", "%s # internal", joinUnambiguously(str.StringList("cp", target, a.cachedExecutable)))
	}
}
