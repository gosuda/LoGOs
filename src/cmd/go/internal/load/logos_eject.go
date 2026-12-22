// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"os"
	"path/filepath"
	"strings"
)

var logosEjectDir string
var logosEjectScratch []string

// logosEjectVerify arms the eject portability verifier alongside
// emission. Only logos eject and logos build --emit-go set it; logos
// list -export -compiled lowers without verification so it lists
// every package logos build accepts.
var logosEjectVerify bool

func ArmLogosEject(dir string, verify bool) {
	logosEjectDir = dir
	logosEjectVerify = verify
	if scratch := os.Getenv("LOGOSEJECT_SCRATCH"); scratch != "" {
		ArmLogosEjectScratch(filepath.SplitList(scratch)...)
	}
}

func DisarmLogosEject() {
	logosEjectDir = ""
	logosEjectVerify = false
	logosEjectScratch = nil
}

func logosEjectGcflags(p *Package) []string {
	if logosEjectDir == "" {
		return nil
	}
	if !p.IsLogos() {
		// Plain Go packages are copied verbatim: the main module tree
		// and every copied dependency module land in the output
		// without lowering, so a fork-only method value would reach
		// upstream Go unrejected. Verify their portability without
		// enabling source emission: the check flag runs only the
		// verifier, and compilation is otherwise native. Listing
		// lowers nothing for these packages, so it arms no check.
		return logosEjectCheckFlags(p)
	}
	if p.Standard && !isEjectableGorootLogos(p.ImportPath) {
		return nil
	}
	p.Internal.LogosEject = true
	flags := logosEmissionFlags(p.ImportPath)
	// An external test keeps its synthetic _test path as the identity of
	// its generated helpers, but it compiles in its owner's directory:
	// ejection requires generated imports visible from the owner, while
	// listing also accepts the synthetic path the native build resolves.
	if owner, ok := strings.CutSuffix(p.ImportPath, "_test"); ok && owner == p.ForTest {
		flags = append(flags, "-logos.eject_visiblefrom="+owner)
	}
	return flags
}

func logosEjectCheckFlags(p *Package) []string {
	if logosEjectVerify && !p.Standard && p.Module != nil {
		return []string{"-logos.eject_check"}
	}
	return nil
}

func logosEmissionFlags(importPath string) []string {
	flags := []string{"-logos.eject=" + filepath.Join(logosEjectDir, filepath.FromSlash(importPath)), "-logos.eject_importpath=" + importPath}
	if logosEjectVerify {
		flags = append(flags, "-logos.eject_verify")
	}
	return flags
}

// isEjectableGorootLogos reports whether a standard import path is a
// GOROOT logos/* package whose lowered output the eject support module
// may need. Only the fork's own tree is ejectable; every other standard
// package is already plain Go.
func isEjectableGorootLogos(path string) bool {
	rest, ok := strings.CutPrefix(path, "logos/")
	return ok && rest != ""
}

func ArmLogosEjectScratch(roots ...string) {
	for _, root := range roots {
		if root == "" {
			continue
		}
		root = logosCanonicalPath(root)
		found := false
		for _, existing := range logosEjectScratch {
			if existing == root {
				found = true
				break
			}
		}
		if !found {
			logosEjectScratch = append(logosEjectScratch, root)
		}
	}
}

func logosCanonicalPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func logosEjectScratchPath(path string) bool {
	if len(logosEjectScratch) == 0 {
		return false
	}
	path = logosCanonicalPath(path)
	for _, root := range logosEjectScratch {
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func logosFilterEjectScratch(match []string) []string {
	if len(logosEjectScratch) == 0 {
		return match
	}
	out := match[:0]
	for _, file := range match {
		if !logosEjectScratchPath(file) {
			out = append(out, file)
		}
	}
	return out
}
