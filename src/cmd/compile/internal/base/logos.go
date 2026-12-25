// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package base

import "flag"

var LogosEject string

var LogosEjectImportPath string

// LogosEjectVisibleFrom is the physical owner path of an external test.
var LogosEjectVisibleFrom string

// LogosEjectVerify runs the eject portability verifier on packages
// compiled with -logos.eject. Emission alone (logos list -export
// -compiled) lowers without requiring upstream portability, so only
// logos eject and logos build --emit-go set this flag.
var LogosEjectVerify bool

// LogosEjectCheck runs only the eject portability verifier, without
// emitting ejected sources. Plain Go packages in the ejected module
// get this flag so a fork-only selector fails the export before any
// output is written, while their compilation is otherwise native.
var LogosEjectCheck bool

// LogosEjectCheckPortability runs only the eject portability verifier,
// without the rewrite-ambiguity refusal, for packages the export does
// not copy. Their sources reach upstream Go unchanged, so the text
// rewrite cannot steal a same-named user call there; genuine fork-only
// selectors still fail by type through the ordinary upstream check.
var LogosEjectCheckPortability bool

var LogosCgoEject bool

var Logos bool

var LogosMode string

var LogosHintsOut string

var LogosNextOut string

var LogosCfg string

var LogosJSON bool

// LogosCgoBack names a JSON object written by the go command. Each key is
// a cgo line-directive path and each value is the overlay file cmd/cgo
// read. It is not a -trimpath rewrite.
var LogosCgoBack string

var LogosLint bool

var LogosLintOnly bool

var LogosLintOwned bool

var LogosAllocFacts bool
var LogosGoFacts bool

var LogosComptimeNodes = 4096

func LogosLintEnabled() bool {
	return LogosLint || LogosLintOnly
}

func logosRegisterFlags() {
	flag.StringVar(&LogosCfg, "logos.cfg", "", "read the lint policy from `file`")
	flag.BoolVar(&LogosJSON, "logos.json", false, "print diagnostics as JSON lines")
	flag.StringVar(&LogosCgoBack, "logos.cgoback", "", "read cgo overlay backing paths from `file`")
	flag.BoolVar(&LogosLint, "logos.lint", false, "lint the Go package while compiling")
	flag.BoolVar(&LogosLintOnly, "logos.lintonly", false, "lint the package and stop after escape analysis")
	flag.BoolVar(&LogosLintOwned, "logos.lintowned", false, "leave lint reporting to a separate lint action")
	flag.BoolVar(&LogosAllocFacts, "logos.allocfacts", false, "record per-function heap allocations and write AllocFree facts")
	flag.BoolVar(&LogosGoFacts, "logos.gofacts", false, "record per-parameter mutation facts for Go packages")
	flag.StringVar(&LogosEject, "logos.eject", "", "write ejected Go sources to `directory`")
	flag.StringVar(&LogosEjectImportPath, "logos.eject_importpath", "", "set the import path of the ejected package")
	flag.StringVar(&LogosEjectVisibleFrom, "logos.eject_visiblefrom", "", "check generated test imports from the owner's import path")
	flag.BoolVar(&LogosEjectVerify, "logos.eject_verify", false, "verify ejected portability for -logos.eject output")
	flag.BoolVar(&LogosEjectCheck, "logos.eject_check", false, "verify ejected portability without emitting sources")
	flag.BoolVar(&LogosEjectCheckPortability, "logos.eject_check_portability", false, "verify ejected portability without the rewrite-ambiguity refusal")
	flag.BoolVar(&LogosCgoEject, "logos.cgoeject", false, "check and eject original cgo sources without emitting an object")
	flag.StringVar(&LogosMode, "logos.mode", "", "run a logos helper mode (`next`, `context`, `hints`, or `fmt`)")
	flag.StringVar(&LogosHintsOut, "logos.hintsout", "", "write the logos editor hints of the package to `file`")
	flag.StringVar(&LogosNextOut, "logos.nextout", "", "append logos next scan results to `file`")
	flag.IntVar(&LogosComptimeNodes, "logos.comptime_nodes", 4096, "cap expanded nodes per comptime expansion")
}
