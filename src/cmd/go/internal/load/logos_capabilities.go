// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/imports"
	"cmd/go/internal/logos/capabilities"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modload"
)

func checkLogosLoaded(ctx context.Context, ld *modload.Loader, selected []*Package) {
	all := PackageList(selected)
	checkLogosModules(ctx, ld, all)
	checkLogosCapabilities(ld, selected, all)
	if cfg.Logos {
		for _, p := range all {
			if p.Module != nil {
				capabilities.NoteBuildModule(p.Module.Path)
			}
		}
		// These checks run after load propagated its errors. PackageList is
		// in postorder, so each importer sees its dependencies' final state.
		// Keep each diagnostic on the package that owns it.
		for _, p := range all {
			for _, dep := range p.Internal.Imports {
				if dep.Incomplete {
					p.Incomplete = true
					break
				}
			}
		}
	}
}

var logosCapWarnOnce = struct {
	sync.Mutex
	seen map[string]bool
}{
	seen: make(map[string]bool),
}

func logosCapWarnKey(ownerRoot string, v capabilities.Violation) string {
	return strings.Join([]string{ownerRoot, v.Dep, v.Rule}, "\x00")
}

func checkLogosCapabilities(ld *modload.Loader, selected, all []*Package) {
	if !cfg.Logos {
		return
	}
	rootsByOwner := make(map[*settings.Module][]string)
	for _, p := range selected {
		if p.Internal.TestmainGo != nil || !capIsMain(p) {
			continue
		}
		m := settings.ModuleAt(logosLinkPolicyRoot(ld, p))
		if m.Err != nil || m.File == nil || capabilities.Severity(m.File.Capabilities.TransitiveUnsafe) == capabilities.Allow {
			continue
		}
		rootsByOwner[m] = append(rootsByOwner[m], p.ImportPath)
	}
	if len(rootsByOwner) == 0 {
		return
	}
	nodes, byPath := capabilityNodes(all)
	owners := slices.SortedFunc(maps.Keys(rootsByOwner), func(a, b *settings.Module) int {
		return strings.Compare(a.Root, b.Root)
	})
	for _, m := range owners {
		policy := m.File.Capabilities
		sev := capabilities.Severity(policy.TransitiveUnsafe)
		roots := rootsByOwner[m]
		slices.Sort(roots)
		roots = slices.Compact(roots)
		violations := capabilities.Check(sev, policy.TransitiveUnsafeAllowlist, nodes, roots)
		if len(violations) == 0 {
			continue
		}
		if sev == capabilities.Warn {
			reportLogosCapabilities(sev, violations, byPath, m.Root)
			continue
		}
		// A denial is recorded as an error on the root heading
		// the violating chain, so unlike a warning (which is
		// only printed once), check each root separately to
		// record it on every selected root that reaches it.
		for _, root := range roots {
			reportLogosCapabilities(sev, capabilities.Check(sev, policy.TransitiveUnsafeAllowlist, nodes, []string{root}), byPath, m.Root)
		}
	}
}

func capabilityNodes(all []*Package) ([]capabilities.Node, map[string]*Package) {
	nodes := make([]capabilities.Node, 0, len(all))
	byPath := make(map[string]*Package, len(all))
	for _, p := range all {
		if p.Internal.TestmainGo != nil || byPath[p.ImportPath] != nil {
			continue
		}
		nodes = append(nodes, capNode(p))
		byPath[p.ImportPath] = p
	}
	return nodes, byPath
}

func checkLogosTestCapabilities(ld *modload.Loader, p, ptest, pxtest, pmain *Package) {
	if !cfg.Logos || p == nil || ptest == nil {
		return
	}
	m := settings.ModuleAt(logosLinkPolicyRoot(ld, p))
	if m.Err != nil || m.File == nil {
		return
	}
	policy := m.File.Capabilities
	sev := capabilities.Severity(policy.TransitiveUnsafe)
	if sev == capabilities.Allow {
		return
	}
	carrierPkg := ptest
	if ptest == p {
		carrierPkg = pxtest
	}
	if carrierPkg == nil || carrierPkg == p {
		carrierPkg = pmain
	}
	if sev == capabilities.Deny && carrierPkg != nil && carrierPkg.Error != nil {
		return
	}
	// A violation whose target is already reachable through p's
	// ordinary imports is not specific to the test variant, so
	// only report targets that testing newly reaches.
	target := func(v capabilities.Violation) string {
		return v.Dep + "\x00" + v.Rule
	}
	reported := make(map[string]bool)
	ordinaryNodes, _ := capabilityNodes(PackageList([]*Package{p}))
	for _, v := range capabilities.Check(sev, policy.TransitiveUnsafeAllowlist, ordinaryNodes, []string{p.ImportPath}) {
		reported[target(v)] = true
	}
	testRoots := []*Package{ptest}
	if pxtest != nil {
		testRoots = append(testRoots, pxtest)
	}
	nodes, byPath := capabilityNodes(PackageList(testRoots))
	for i := range nodes {
		if nodes[i].ImportPath == p.ImportPath {
			nodes[i].Imports = slices.Concat(ptest.Imports, p.XTestImports)
			break
		}
	}
	if carrierPkg != nil {
		byPath[p.ImportPath] = carrierPkg
	} else {
		byPath[p.ImportPath] = ptest
	}
	var violations []capabilities.Violation
	for _, v := range capabilities.Check(sev, policy.TransitiveUnsafeAllowlist, nodes, []string{p.ImportPath}) {
		if !reported[target(v)] {
			violations = append(violations, v)
		}
	}
	reportLogosCapabilities(sev, violations, byPath, m.Root)
	if pmain != nil && carrierPkg != nil && carrierPkg.Incomplete {
		affected := map[*Package]bool{carrierPkg: true}
		for _, q := range PackageList([]*Package{pmain}) {
			if slices.ContainsFunc(q.Internal.Imports, func(dep *Package) bool { return affected[dep] }) {
				affected[q] = true
				q.Incomplete = true
			}
		}
	}
}

func reportLogosCapabilities(sev capabilities.Severity, violations []capabilities.Violation, byPath map[string]*Package, ownerRoot string) {
	jsonOut := settings.Current().JSON
	if sev == capabilities.Warn {
		logosCapWarnOnce.Lock()
		defer logosCapWarnOnce.Unlock()
		for _, v := range violations {
			key := logosCapWarnKey(ownerRoot, v)
			if logosCapWarnOnce.seen[key] {
				continue
			}
			logosCapWarnOnce.seen[key] = true
			if jsonOut {
				fmt.Fprintln(os.Stderr, capabilities.FormatJSON(v, "warn", capSourceFile(byPath[firstChain(v)])))
			} else {
				fmt.Fprintln(os.Stderr, capabilities.FormatWarning(v))
			}
		}
		return
	}
	msgsByCarrier := make(map[*Package][]string)
	for _, v := range violations {
		// Blame the first chain package that does not already carry a
		// diagnostic, not the first package alphabetically; a package
		// with an existing error keeps it.
		var carrier *Package
		for _, path := range v.Chain {
			cand := byPath[path]
			if cand == nil {
				continue
			}
			if carrier == nil {
				carrier = cand
			}
			if cand.Error == nil {
				carrier = cand
				break
			}
		}
		var record string
		if jsonOut {
			record = capabilities.FormatJSON(v, "deny", capSourceFile(byPath[firstChain(v)]))
		} else {
			record = capabilities.FormatViolation(v)
		}
		if carrier == nil || carrier.Error != nil {
			// A package that already failed load keeps its diagnostic,
			// and a violation with no package to carry it cannot be
			// stored; report it inline so it is not hidden.
			fmt.Fprintln(os.Stderr, record)
			continue
		}
		msgsByCarrier[carrier] = append(msgsByCarrier[carrier], record)
	}
	for carrier, msgs := range msgsByCarrier {
		text := strings.Join(msgs, "\n")
		if jsonOut {
			// Records are already formatted for stderr; the
			// rawStderrError tag keeps the JSON build printer
			// from escaping them into stdout build-output.
			carrier.Error = &PackageError{Err: &rawStderrError{text: text}}
		} else {
			// A command-line package has an empty ImportStack, so
			// PackageError would drop the path prefix; put it in the
			// message instead.
			carrier.Error = &PackageError{Err: fmt.Errorf("%s: %s", carrier.ImportPath, text)}
		}
		carrier.Incomplete = true
	}
}

func LogosReportJSONError(pkg *Package) bool {
	if !cfg.Logos || !settings.Current().JSON || pkg == nil || pkg.Error == nil {
		return false
	}
	var raw *rawStderrError
	if !errors.As(pkg.Error, &raw) && !errors.As(pkg.Error.Err, &raw) {
		return false
	}
	DefaultPrinter().Errorf(pkg, "%v", pkg.Error)
	return true
}

func LogosFatalTestPackageError(pkg *Package) {
	if LogosReportJSONError(pkg) {
		base.ExitIfErrors()
	}
	base.Fatalf("go: can't load test package: %v", pkg.Error)
}

// firstChain names the main-module package heading a violation's
// import chain, or "" for an empty chain.
func firstChain(v capabilities.Violation) string {
	if len(v.Chain) == 0 {
		return ""
	}
	return v.Chain[0]
}

// capSourceFile resolves p to a real source path for the Sec 14
// diagnostics schema: the first source file in Dir, or Dir itself when
// the package has none.
func capSourceFile(p *Package) string {
	if p == nil {
		return ""
	}
	for _, files := range [][]string{p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles} {
		if len(files) > 0 {
			return filepath.Join(p.Dir, files[0])
		}
	}
	return p.Dir
}

func capNode(p *Package) capabilities.Node {
	n := capabilities.Node{
		ImportPath: p.ImportPath,
		Imports:    p.Imports,
		Goroot:     p.Goroot || p.Standard,
		Main:       capIsMain(p),
	}
	if n.Goroot || n.Main {
		return n
	}
	n.Imports = slices.Concat(p.Imports, capExcludedImports(p))
	n.Asm = capHoldsAssembly(p)
	return n
}

func capExcludedImports(p *Package) []string {
	var out []string
	for _, name := range p.IgnoredGoFiles {
		if !capIsTestFile(name) {
			out = append(out, capFileImports(filepath.Join(p.Dir, name))...)
		}
	}
	return out
}

func capIsTestFile(name string) bool {
	return strings.HasSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
}

func capFileImports(file string) []string {
	fsys.Trace("capRead", file)
	f, err := fsys.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	var quoted []string
	head, err := imports.ReadImports(f, false, &quoted)
	if err != nil || !imports.ShouldBuild(head, imports.AnyTags()) {
		return nil
	}
	var out []string
	for _, q := range quoted {
		if path, err := strconv.Unquote(q); err == nil {
			out = append(out, path)
		}
	}
	return out
}

func capHoldsAssembly(p *Package) bool {
	if len(p.SFiles) > 0 || len(p.SysoFiles) > 0 {
		return true
	}
	return slices.ContainsFunc(p.IgnoredOtherFiles, func(name string) bool {
		return capIsObject(name) || capIsAssembly(name) && capBuildsAnywhere(filepath.Join(p.Dir, name))
	})
}

func capIsObject(name string) bool {
	return filepath.Ext(name) == ".syso"
}

func capIsAssembly(name string) bool {
	return slices.Contains([]string{".s", ".S", ".sx"}, filepath.Ext(name))
}

func capBuildsAnywhere(file string) bool {
	f, err := fsys.Open(file)
	if err != nil {
		return true
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, 1<<16))
	return err != nil || imports.ShouldBuild(head, imports.AnyTags())
}

func capIsMain(p *Package) bool {
	if p.ImportPath == "command-line-arguments" {
		return true
	}
	return p.Module != nil && p.Module.Main
}
