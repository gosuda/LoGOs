// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func init() {
	bootstrapDirs = append(bootstrapDirs, "cmd/internal/logosowned")
}

var bootstrapLogosVendorModules = []string{
	"golang.org/x/mod/module",
	"golang.org/x/mod/semver",
	"golang.org/x/mod/internal/lazyregexp",
}

func bootstrapRewriteLogosImport(path string) string {
	for _, mod := range bootstrapLogosVendorModules {
		if path == mod {
			return "bootstrap/" + path
		}
	}
	return path
}

func bootstrapCopyLogosVendor(base string) {
	for _, mod := range bootstrapLogosVendorModules {
		srcRoot := pathf("%s/src/cmd/vendor/%s", goroot, mod)
		dstRoot := pathf("%s/%s", base, mod)
		filepath.Walk(srcRoot, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				fatalf("walking logos vendor dirs failed: %v: %v", path, err)
			}
			rel, err := filepath.Rel(srcRoot, path)
			if err != nil {
				fatalf("rel logos vendor path failed: %v: %v", path, err)
			}
			if info.IsDir() {
				if rel != "." && (info.Name() == "testdata") {
					return filepath.SkipDir
				}
				xmkdirall(pathf("%s/%s", dstRoot, relToDst(rel)))
				return nil
			}
			name := info.Name()
			for _, pre := range ignorePrefixes {
				if strings.HasPrefix(name, pre) {
					return nil
				}
			}
			for _, suf := range ignoreSuffixes {
				if strings.HasSuffix(name, suf) {
					return nil
				}
			}
			text := bootstrapRewriteFile(path)
			writefile(text, pathf("%s/%s", dstRoot, rel), 0)
			return nil
		})
	}
}

func relToDst(rel string) string {
	if rel == "." {
		return ""
	}
	return rel
}

// bootstrapInstallArgs selects the forced installs after toolchain2.
// The toolchain-only pass must install its compiler before the tools
// are built. GOEXPERIMENT is not consulted here; the raw string
// cannot distinguish unset (cmd/go defaults) from explicit "none"
// (toolchain1's forced setting), and the toolchain pass runs under
// the same restored GOEXPERIMENT as toolchain2, absorbing any
// effective-set divergence. The tools passes carry no -a, so the
// compiler is not rebuilt mid-pass.
//
// If the rightmost installgoroot setting in GODEBUG is
// installgoroot=all, the final tools selection also includes "std": it is
// appended to a clone of toolsToInstall for host on a native build
// and for target on a cross build. Stage3, the non-opt-in defaults,
// and the shared toolsToInstall slice are left untouched.
// bootstrapInstallSelection strips "std" from that selection and
// cmdbootstrap installs it separately after the staleness checks,
// using the final go command: installing the std archives during the
// tools pass leaves GOROOT dependency archives on disk that the
// toolchain binaries were not linked against, so the toolchain
// checks then report the toolchain commands stale.
func bootstrapInstallArgs(cross bool) (stage3, host, target []string) {
	stage3 = append([]string{"-a"}, toolchain...)
	host = toolsToInstall
	if cross {
		target = toolsToInstall
	}
	installStd := false
	for _, field := range strings.Split(os.Getenv("GODEBUG"), ",") {
		name, value, ok := strings.Cut(field, "=")
		if ok && name == "installgoroot" {
			installStd = value == "all"
		}
	}
	if installStd {
		if cross {
			target = append(slices.Clone(toolsToInstall), "std")
		} else {
			host = append(slices.Clone(toolsToInstall), "std")
		}
	}
	return
}

// withoutStd removes the std target from a bootstrap install selection,
// reporting whether it was present. cmdbootstrap installs std separately,
// after the staleness checks.
func withoutStd(targets []string) ([]string, bool) {
	if !slices.Contains(targets, "std") {
		return targets, false
	}
	return slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return target == "std" }), true
}

// bootstrapInstallSelection returns the bootstrap install selections
// with "std" stripped from host and target. cmdbootstrap installs
// std separately after the staleness checks using the final go command.
func bootstrapInstallSelection(cross bool) (stage3, host, target []string, installStd bool) {
	stage3, host, target = bootstrapInstallArgs(cross)
	var hostStd, targetStd bool
	host, hostStd = withoutStd(host)
	target, targetStd = withoutStd(target)
	installStd = hostStd || targetStd
	return stage3, host, target, installStd
}

// bootstrapStdEnv returns the environment for installing std
// separately with the final go command.
//
// toolenv forces CGO_ENABLED=0 only so command binaries are static,
// and that forcing must not apply to the final std archive install.
// Dropping the CGO_ENABLED entry lets the final go command inherit
// the user's explicit CGO_ENABLED or, when unset, cmd/go's own
// default for the host/target (including cross). The release
// GOFLAGS (-trimpath etc.) from toolenv are retained for
// reproducible std archives. CC for host/target is already in the
// process environment (set before the target pass), so no compiler
// env is overridden here.
func bootstrapStdEnv() []string {
	return slices.DeleteFunc(toolenv(), func(env string) bool { return strings.HasPrefix(env, "CGO_ENABLED=") })
}

func installLogos() {
	dir := gorootBin
	suffix := exe
	if goos != gohostos || goarch != gohostarch {
		dir = pathf("%s/bin/%s_%s", goroot, goos, goarch)
		suffix = ""
		if goos == "windows" {
			suffix = ".exe"
		}
	}
	copyfile(pathf("%s/logos"+suffix, dir), pathf("%s/go"+suffix, dir), writeExec)
}
