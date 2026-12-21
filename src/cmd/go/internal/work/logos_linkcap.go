// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/logos/capabilities"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modload"
)

func logosSharedLinkOwners(topLevel []*Action) []*load.Package {
	seen := make(map[string]bool)
	var owners []*load.Package
	for _, dep := range topLevel {
		p := dep.Package
		if p == nil || p.Standard || p.Module == nil || !p.Module.Main || seen[p.Module.Path] {
			continue
		}
		seen[p.Module.Path] = true
		owners = append(owners, p)
	}
	if len(owners) == 0 {
		return []*load.Package{nil}
	}
	return owners
}

func logosSnapshotLinkPolicy(ld *modload.Loader, a *Action) error {
	if !cfg.Logos {
		return nil
	}
	owners := []*load.Package{a.Package}
	if a.Mode == "go build -buildmode=shared" {
		owners = logosSharedLinkOwners(a.Deps[0].Deps)
	}
	var snapshot []byte
	for _, owner := range owners {
		cf, mains, err := load.MainModuleLinkPolicy(ld, owner)
		if err != nil {
			return err
		}
		policy := capabilities.PolicyForLink(cf, mains)
		if len(owners) > 1 {
			policy.ReflectAllowlist = logosAllowlistSet(policy.ReflectAllowlist)
			policy.TransitiveExecAllowlist = logosAllowlistSet(policy.TransitiveExecAllowlist)
			policy.TransitiveNetAllowlist = logosAllowlistSet(policy.TransitiveNetAllowlist)
		}
		encoded, err := json.Marshal(policy)
		if err != nil {
			return err
		}
		if snapshot == nil {
			snapshot = encoded
		} else if !bytes.Equal(snapshot, encoded) {
			return errors.New("logos: conflicting workspace capability policies for shared output")
		}
	}
	a.logosLinkPolicy = snapshot
	return nil
}

func logosAllowlistSet(patterns []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(patterns)))
}

func logosHashLinkPolicy(h io.Writer, a *Action) {
	if cfg.Logos && settings.Current().JSON {
		if _, err := io.WriteString(h, "logos.json\n"); err != nil {
			base.Fatalf("linkActionID: %v", err)
		}
	}
	if err := capabilities.HashLinkPolicy(h, a.logosLinkPolicy); err != nil {
		base.Fatalf("linkActionID: %v", err)
	}
	if origin := logosTestPackageOrigin(a.Package); origin != "" {
		if _, err := fmt.Fprintf(h, "logostestpackage %q\n", origin); err != nil {
			base.Fatalf("linkActionID: %v", err)
		}
	}
}

func logosLinkCapFlag(ldflags []string, a *Action) ([]string, error) {
	if cfg.BuildN {
		ldflags = capabilities.LinkCapFlag(ldflags, a.Objdir, a.logosLinkPolicy)
	} else {
		var err error
		ldflags, err = capabilities.AppendLinkCapFlag(ldflags, a.Objdir, a.logosLinkPolicy)
		if err != nil {
			return ldflags, err
		}
	}
	if cfg.Logos && settings.Current().JSON {
		ldflags = append(ldflags, "-logos.json")
	}
	if origin := logosTestPackageOrigin(a.Package); origin != "" {
		ldflags = append(ldflags, "-logos.test-package="+origin)
	}
	return ldflags, nil
}

// logosTestPackageOrigin identifies the synthetic external test import from
// loader metadata, so an ordinary package ending in _test keeps its identity.
func logosTestPackageOrigin(p *load.Package) string {
	if !cfg.Logos || p == nil || p.Internal.TestmainGo == nil {
		return ""
	}
	for _, q := range p.Internal.Imports {
		if q.ForTest != "" && p.ImportPath == q.ForTest+".test" && q.ImportPath == q.ForTest+"_test" {
			return q.ForTest
		}
	}
	return ""
}
